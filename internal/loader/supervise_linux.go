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
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// A program's own process ends with its call. One it started need not: put in
// a session of its own it is in no group this process could signal, and it
// would keep the device's credential and the network for as long as it liked.
//
// So each program is started by a supervisor: this same executable, run again
// under supervisorName, which init below turns into supervise before main or a
// test's own main begins. It asks the kernel to be handed every orphan beneath
// it (PR_SET_CHILD_SUBREAPER), starts the program confined, and, when the
// program has ended, kills and reaps until it has no child left.
//
// The supervisor is outside the program's Landlock domain, so from ABI 6 the
// program cannot signal it. Below that a program running as the same user can
// kill it, as it can this process; the run then fails and says so (wait), but
// what the program left may keep running.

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
// Only a program starting processes as fast as they are killed needs more than
// a moment.
const sweepBudget = 5 * time.Second

// supervisorMargin is how much longer than the program's own grace the
// supervisor is given before this process kills it in turn.
const supervisorMargin = sweepBudget + 5*time.Second

// maxReport bounds a supervisor's report.
const maxReport = 64 << 10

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
}

// specRule is a confineRule in a form JSON carries.
type specRule struct {
	Path     string
	Access   accessClass
	Required bool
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
		return judgeReport(data, waitErr)
	}, nil
}

// judgeReport turns a supervisor's report and os/exec's own verdict on the
// supervisor into how the run ended.
func judgeReport(data []byte, waitErr error) (left int, err error) {
	var r supervisorReport
	if err := json.Unmarshal(data, &r); err != nil {
		if waitErr == nil {
			waitErr = errors.New("it ended early")
		}
		return 0, fmt.Errorf("%w: its supervisor was stopped before it could say how the program ended (%v)", errMayStillRun, waitErr)
	}
	switch {
	case r.StartError != "":
		return r.Left, fmt.Errorf("it could not be started: %s", r.StartError)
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
	life := os.NewFile(lifeFD, "life")
	// None of these may reach the program: each was inherited without the
	// flag that closes it. The program's own two are passed on by number.
	for fd := 3; fd <= reportFD; fd++ {
		unix.CloseOnExec(fd)
	}
	r := runSupervised(arg, life, os.NewFile(programFD-1, "response"), os.NewFile(programFD, "program"))
	if data, err := json.Marshal(r); err == nil {
		_, _ = report.Write(data)
	}
}

// runSupervised starts the program arg describes, waits for it, passing on a
// SIGTERM and killing it when its grace or its parent is gone, and clears what
// it left. response is used only when the call has a channel: without one its
// number may be a descriptor of the Go runtime's own.
func runSupervised(arg string, life, response, program *os.File) supervisorReport {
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

	// #nosec G204 -- the path and words the loader built from a program it
	// vetted (newCommand), handed over by the process that started this one.
	cmd := exec.Command(spec.Path, spec.Command)
	cmd.Args[0] = spec.Name
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.ExtraFiles = []*os.File{nil, program}
	if spec.Response {
		cmd.ExtraFiles[0] = response
	}
	var err error
	if spec.Off {
		err = cmd.Start()
	} else {
		rules := make([]confineRule, 0, len(spec.Rules))
		for _, r := range spec.Rules {
			rules = append(rules, confineRule{path: r.Path, access: r.Access, required: r.Required})
		}
		err = startConfined(cmd, rules, spec.ABI)
	}
	if err != nil {
		return supervisorReport{StartError: err.Error()}
	}
	// This copy of the channel would otherwise keep it open past the program.
	for _, f := range cmd.ExtraFiles {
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
	for {
		select {
		case s := <-signals:
			if s == syscall.SIGTERM && kill == nil {
				_ = cmd.Process.Signal(syscall.SIGTERM)
				kill = time.After(spec.Grace)
			}
		case <-kill:
			_ = cmd.Process.Kill()
		case <-orphaned:
			_ = cmd.Process.Kill()
			orphaned = nil
		case err := <-ended:
			var r supervisorReport
			if err != nil {
				r.Ended = err.Error()
			}
			r.Left, r.Remaining = sweep(sweepBudget)
			return r
		}
	}
}

// sweep kills and reaps every process this one has been handed until none is
// left, for at most budget. Killing one hands over the processes it had
// started, so a tree goes a level at a time.
func sweep(budget time.Duration) (left int, remaining bool) {
	seen := map[int]bool{}
	for deadline := time.Now().Add(budget); ; time.Sleep(time.Millisecond) {
		for _, pid := range children() {
			seen[pid] = true
			_ = unix.Kill(pid, unix.SIGKILL)
		}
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
		_, after, _ := strings.Cut(string(data[bytes.LastIndexByte(data, ')')+1:]), " ")
		fields := strings.Fields(after)
		if len(fields) < 2 || fields[1] != self {
			continue
		}
		if pid, err := strconv.Atoi(filepath.Base(filepath.Dir(path))); err == nil {
			pids = append(pids, pid)
		}
	}
	return pids
}
