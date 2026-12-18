//go:build linux

// Package loader: the supervisor each program runs under, so nothing a program
// starts outlives its call.
package loader

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Subject-Void-LLC/the-pleiades/pkg/external"
)

// A program's own process ends with its call. One it started need not: put in
// a session of its own it is in no group this process could signal, and it
// would keep the device's credential and the network for as long as it liked.
//
// So each program is started by a supervisor: this same executable, run again
// under supervisorName, which init below turns into supervise before main or a
// test's own main begins. It asks the kernel to be handed every orphan beneath
// it (PR_SET_CHILD_SUBREAPER), starts the program confined (launch_linux.go),
// and, when the program has ended, kills and reaps until it has no child left.
//
// No thread of the supervisor is ever in the program's Landlock domain, so from
// ABI 6 the program cannot signal it, and the warden kills all it started at
// once. Below that a program running as the same user can kill its supervisor,
// as it can this process, or start processes faster than they are found; the
// run then fails and says so (wait), but what the program left may keep running.
// At any ABI a program that exhausts the machine's memory can have the kernel
// end its supervisor in its place, with the same result.

// supervisorName is the argument zero that makes this executable a supervisor.
const supervisorName = "pleiades-collection-supervisor"

// The supervisor's own descriptors, after the program's two
// (external.ResponseFD and programFD).
const (
	// lifeFD reaches its end when the process that started the supervisor is
	// gone, however it went.
	lifeFD = programFD + 1
	// reportFD carries the supervisor's one supervisorReport.
	reportFD = programFD + 2
)

// sweepBudget bounds how long a supervisor tries to clear what a program left.
// Only a program starting processes as fast as they are found, on a kernel with
// no warden, needs more than a moment.
const sweepBudget = 5 * time.Second

// supervisorMargin is how much longer than the program's own grace the
// supervisor is given before this process kills it in turn.
const supervisorMargin = sweepBudget + 5*time.Second

// maxReport bounds a supervisor's report.
const maxReport = 64 << 10

// startingMark is the byte a supervisor writes before its report, just before
// it starts the program. Without it nothing ran, whatever ended the supervisor.
const startingMark = '>'

// supervisorSpec is what a supervisor is told, as its one argument. It holds
// paths, never a credential: those reach the program on stdin, which the
// supervisor passes on unread.
type supervisorSpec struct {
	// Path, Name and Command are the program's executable, its argument zero
	// and its one argument.
	Path, Name, Command string
	// Response reports whether the response channel is open.
	Response bool
	// Rules and ABI are the confinement; Off leaves the program unconfined.
	Rules []specRule
	ABI   int
	Off   bool
	// Grace is how long after SIGTERM the program is killed.
	Grace time.Duration
	// Limits is what the program may use. Counted starts it in a user
	// namespace of its own, where its threads can be counted.
	Limits  Limits
	Counted bool
}

// specRule is a confineRule in a form JSON carries.
type specRule struct {
	Path     string
	Access   accessClass
	Required bool
}

// confineRules is Rules as the confinement takes them.
func (s supervisorSpec) confineRules() []confineRule {
	rules := make([]confineRule, 0, len(s.Rules))
	for _, r := range s.Rules {
		rules = append(rules, confineRule{path: r.Path, access: r.Access, required: r.Required})
	}
	return rules
}

// supervisorReport is what a supervisor says when it is done.
type supervisorReport struct {
	// StartError is why the program never ran.
	StartError string
	// Ended is how it ended, empty for a clean exit.
	Ended string
	// Left is how many processes it left, all now killed.
	Left int
	// Remaining reports that some were still there when sweepBudget ran out.
	Remaining bool
	// Peak is the most memory, in bytes, the program held at once, as the
	// kernel counts its resident set.
	Peak uint64 `json:",omitempty"`
}

// init turns a process started as a supervisor into one. It is here, not in a
// command's main, so every executable that can load a program, a test's among
// them, can supervise one, and none can forget to.
func init() {
	if len(os.Args) == 2 && os.Args[0] == supervisorName {
		supervise(os.Args[1])
		// Not os.Exit, in which a build with the race detector sleeps for a
		// second, once for every call a test makes.
		_, _, _ = unix.RawSyscall(unix.SYS_EXIT_GROUP, 0, 0, 0)
	}
}

// start starts cmd, a program's command, under a supervisor, and returns the
// function that waits for both. left is how many processes the program left
// behind, which the supervisor killed. An error from wait is the program's own
// failure, the context's, or the supervisor's.
func (s *sandbox) start(cmd *exec.Cmd) (wait func() (left int, err error), err error) {
	spec := supervisorSpec{
		Path: cmd.Path, Name: cmd.Args[0], Command: cmd.Args[1], Response: cmd.ExtraFiles[0] != nil,
		ABI: s.abi, Off: s.off, Grace: cmd.WaitDelay,
		Limits: s.limits, Counted: s.limits.Threads > 0 && userNamespaces() == nil,
	}
	for _, r := range s.rules {
		spec.Rules = append(spec.Rules, specRule{Path: r.path, Access: r.access, Required: r.required})
	}
	arg, err := json.Marshal(spec)
	if err != nil {
		return nil, err
	}
	lifeRead, lifeWrite, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	reportRead, reportWrite, err := os.Pipe()
	if err != nil {
		_, _ = lifeRead.Close(), lifeWrite.Close()
		return nil, err
	}
	// The link names the running executable even after an upgrade replaced the
	// file it was started from.
	cmd.Path = "/proc/self/exe"
	cmd.Args = []string{supervisorName, string(arg)}
	cmd.ExtraFiles = append(cmd.ExtraFiles, lifeRead, reportWrite)
	cmd.WaitDelay += supervisorMargin
	err = cmd.Start()
	_, _ = lifeRead.Close(), reportWrite.Close()
	if err != nil {
		_, _ = lifeWrite.Close(), reportRead.Close()
		return nil, fmt.Errorf("failed to start the program's supervisor: %w", err)
	}
	return func() (int, error) {
		waitErr := cmd.Wait()
		// The supervisor alone held the other end, so this ends at once.
		data, _ := io.ReadAll(io.LimitReader(reportRead, maxReport))
		_, _ = lifeWrite.Close(), reportRead.Close()
		var r supervisorReport
		if json.Unmarshal(bytes.TrimPrefix(data, []byte{startingMark}), &r) == nil {
			s.peak = r.Peak
		}
		return judgeReport(data, waitErr)
	}, nil
}

// judgeReport turns a supervisor's report and os/exec's own verdict on the
// supervisor into how the run ended.
func judgeReport(data []byte, waitErr error) (left int, err error) {
	if waitErr == nil && len(data) == 0 {
		waitErr = errors.New("it ended early")
	}
	// A cancel can end the supervisor while it is still starting. Nothing is
	// running then, so the caller reports the cancel and no more.
	if len(data) == 0 {
		return 0, fmt.Errorf("its supervisor ended before it started the program: %w", waitErr)
	}
	var r supervisorReport
	if err := json.Unmarshal(bytes.TrimPrefix(data, []byte{startingMark}), &r); err != nil {
		if waitErr == nil {
			waitErr = errors.New("it ended early")
		}
		return 0, fmt.Errorf("%w: its supervisor was stopped before it could say how the program ended (%v)", errMayStillRun, waitErr)
	}
	switch {
	case r.StartError != "":
		return r.Left, notStarted(r.StartError)
	case r.Remaining:
		return r.Left, fmt.Errorf("%w: what it left kept starting others for the %s allowed to stop them", errMayStillRun, sweepBudget)
	case r.Ended != "":
		return r.Left, programExit(r.Ended)
	}
	return r.Left, waitErr // nil, the context's error, or exec.ErrWaitDelay
}

// supervise is a supervisor's whole life. Whatever happens it writes one report
// and returns.
func supervise(arg string) {
	report := os.NewFile(reportFD, "report")
	if data, err := json.Marshal(superviseTo(report, arg)); err == nil {
		_, _ = report.Write(data)
	}
}

// superviseTo is supervise up to its report, marking in report the moment the
// program is about to start.
func superviseTo(report *os.File, arg string) supervisorReport {
	readyThreads()
	life := os.NewFile(lifeFD, "life")
	// None of these may reach the program: each was inherited without the
	// flag that closes it. The program's own two are passed on by number.
	if err := closeOnExecFrom(external.ResponseFD); err != nil {
		return supervisorReport{StartError: err.Error()}
	}
	return runSupervised(arg, life, os.NewFile(programFD, "program"),
		func() *os.File { return os.NewFile(external.ResponseFD, "response") },
		func() { _, _ = report.Write([]byte{startingMark}) })
}

// spareThreads is more threads than a supervisor ever has blocked at once.
const spareThreads = 16

// readyThreads makes the runtime start its threads now, which it then keeps, and
// holds it to one running at a time, so the garbage collector wants no more. A
// program can use up every process the user may have, and a supervisor that
// needed one more thread then would crash and leave all of them behind.
func readyThreads() {
	runtime.GOMAXPROCS(1)
	var started, ended sync.WaitGroup
	release := make(chan struct{})
	started.Add(spareThreads)
	for range spareThreads {
		ended.Go(func() {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			started.Done()
			<-release
		})
	}
	started.Wait()
	close(release)
	ended.Wait()
}

// runSupervised starts the program arg describes, waits for it, passing on a
// SIGTERM, or sending one when its parent is gone, and killing it once its grace
// is over, and clears what it left. response is called only when the call has a
// channel: without one its number may be a descriptor of the Go runtime's own,
// which a file made from it would close. starting is called just before the
// program starts.
func runSupervised(arg string, life, program *os.File, response func() *os.File, starting func()) supervisorReport {
	// A Ctrl-C reaches the program by itself, being sent to the whole terminal
	// group. It must not end the supervisor, so each is received and dropped;
	// ignoring them instead would be inherited by the program.
	signals := make(chan os.Signal, 8)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP, syscall.SIGQUIT)
	defer signal.Stop(signals)

	var spec supervisorSpec
	if err := json.NewDecoder(bytes.NewReader([]byte(arg))).Decode(&spec); err != nil {
		return supervisorReport{StartError: err.Error()}
	}
	if err := protectProcess(); err != nil {
		return supervisorReport{StartError: err.Error()}
	}
	if err := unix.Prctl(unix.PR_SET_CHILD_SUBREAPER, 1, 0, 0, 0); err != nil {
		return supervisorReport{StartError: fmt.Sprintf("failed to become the one its orphans are handed to: %v", err)}
	}

	extra := []*os.File{nil, program}
	if spec.Response {
		extra[0] = response()
	}
	var (
		cmd  *exec.Cmd
		keep *warden
		err  error
	)
	if spec.Off {
		// #nosec G204 -- the path and words the loader built from a program it
		// vetted (newCommand), handed over by the process that started this one.
		cmd = exec.Command(spec.Path, spec.Command)
		cmd.Args[0] = spec.Name
		cmd.Stdin, cmd.Stdout, cmd.Stderr, cmd.ExtraFiles = os.Stdin, os.Stdout, os.Stderr, extra
		starting()
		err = cmd.Start()
	} else {
		if keep, err = newWarden(spec.ABI); err != nil {
			return supervisorReport{StartError: err.Error()}
		}
		defer keep.close()
		starting()
		cmd, err = startLauncher(keep, arg, extra, spec.Counted)
	}
	if err != nil {
		return supervisorReport{StartError: err.Error()}
	}
	// This copy of the channel would otherwise keep it open past the program.
	for _, f := range extra {
		if f != nil {
			_ = f.Close()
		}
	}

	orphaned := make(chan struct{})
	go func() {
		_, _ = life.Read(make([]byte, 1))
		close(orphaned)
	}()
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	var kill <-chan time.Time
	// A program stops a command it left running on a device when it is asked to
	// end, so it is asked, and given its grace, however the call ended.
	stop := func() {
		if kill == nil {
			_ = cmd.Process.Signal(syscall.SIGTERM)
			kill = time.After(spec.Grace)
		}
	}
	for {
		select {
		case s := <-signals:
			if s == syscall.SIGTERM {
				stop()
			}
		case <-kill:
			_ = cmd.Process.Kill()
		case <-orphaned:
			stop()
			orphaned = nil
		case err := <-ended:
			var r supervisorReport
			if err != nil {
				r.Ended = err.Error()
			}
			if u, ok := cmd.ProcessState.SysUsage().(*syscall.Rusage); ok && u.Maxrss > 0 {
				r.Peak = uint64(u.Maxrss) * 1024 // #nosec G115 -- checked positive; the kernel counts it in KiB.
			}
			r.Left, r.Remaining = sweep(sweepBudget, func() { keep.killAll(); killChildren() })
			return r
		}
	}
}

// sweep kills and reaps every process this one has been handed until none is
// left, for at most budget. kill kills all it can find, and is called again for
// as long as a child remains.
func sweep(budget time.Duration, kill func()) (left int, remaining bool) {
	seen := map[int]bool{}
	for deadline := time.Now().Add(budget); ; time.Sleep(time.Millisecond) {
		kill()
		for {
			pid, err := unix.Wait4(-1, nil, unix.WNOHANG, nil)
			if errors.Is(err, unix.EINTR) {
				continue
			}
			if errors.Is(err, unix.ECHILD) {
				return len(seen), false
			}
			if pid <= 0 {
				break
			}
			seen[pid] = true
		}
		if time.Now().After(deadline) {
			return len(seen), true
		}
	}
}

// killChildren kills every child of this process. Its children only: one stays
// in the process table until sweep reaps it, so its ID is still its own, while
// a grandchild's may have passed to a stranger since it was listed.
func killChildren() {
	for _, pid := range children() {
		_ = unix.Kill(pid, unix.SIGKILL)
	}
}

// children lists the processes whose parent this one is.
func children() []int {
	self := strconv.Itoa(os.Getpid())
	stats, _ := filepath.Glob("/proc/[0-9]*/stat")
	var pids []int
	for _, path := range stats {
		data, err := os.ReadFile(path) // #nosec G304 -- a process's status file, from the listing above.
		if err != nil {
			continue // it ended between the listing and the read
		}
		// The name is in parentheses and may hold anything, so fields are
		// counted from the last one: the state, then the parent.
		fields := strings.Fields(string(data[bytes.LastIndexByte(data, ')')+1:]))
		if len(fields) < 2 || fields[1] != self {
			continue
		}
		if pid, err := strconv.Atoi(filepath.Base(filepath.Dir(path))); err == nil {
			pids = append(pids, pid)
		}
	}
	return pids
}
