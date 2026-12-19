//go:build linux

// Package loader: the launcher, which confines itself and becomes the program,
// and the warden, which stops everything the program started at one stroke.
package loader

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Landlock restricts the thread that asks for it, and judges a signal by the
// domain of the thread it is aimed at. A supervisor that restricted a thread of
// its own to start the program from would have, for a moment, a thread inside
// the program's domain, and a fatal signal to one thread ends the process.
//
// So the supervisor starts a launcher, this executable once more under
// launcherName. The launcher confines itself and then executes the program in
// its own place, and no other process ever has a thread in that domain.

// launcherName is the argument zero that makes this executable a launcher.
const launcherName = "pleiades-collection-launcher"

// launchErrorFD is where a launcher writes why it could not become the program.
// It closes when it does, so an empty read means the program is running, or that
// something ended the launcher first, which its exit then says.
const launchErrorFD = programFD + 1

// init turns a process started as a launcher into one (see the supervisor's).
func init() {
	if len(os.Args) == 2 && os.Args[0] == launcherName {
		_, _ = os.NewFile(launchErrorFD, "launch error").WriteString(launch(os.Args[1]).Error())
		_, _, _ = unix.RawSyscall(unix.SYS_EXIT_GROUP, 1, 0, 0)
	}
}

// launch confines the calling thread as arg says and executes the program from
// it. It returns only to say why it could not.
func launch(arg string) error {
	var spec supervisorSpec
	if err := json.Unmarshal([]byte(arg), &spec); err != nil {
		return err
	}
	runtime.LockOSThread()
	if err := closeOnExecFrom(launchErrorFD); err != nil {
		return err
	}
	if err := prepareProgram(); err != nil {
		return err
	}
	if err := dropRaise(); err != nil {
		return err
	}
	if err := restrictThread(spec.confineRules(), spec.ABI); err != nil {
		return err
	}
	// Last, since this process may already hold more memory than the program
	// is allowed, and must not need any after it.
	if spec.Limits.Memory > 0 {
		if err := applyLimits(spec.Limits, spec.Counted); err != nil {
			return err
		}
	}
	// #nosec G204 -- the path and words the loader built from a program it
	// vetted (newCommand), handed over by the process that started this one.
	return fmt.Errorf("failed to execute it: %w", syscall.Exec(spec.Path, []string{spec.Name, spec.Command}, os.Environ()))
}

// keepFromCoreAndFirstToGo prepares this process, which is about to become the
// program, for two ways it can end badly.
//
// When memory runs out the kernel ends the process it scores highest. Left
// alone that can be the supervisor, which then cannot sweep what the program
// started. A score of 1000 makes the program, or what it starts, the kernel's
// first choice on this machine; a container or a systemd unit may still stop
// as a whole when its own limit is reached.
//
// And a crash can dump the program's memory, which can hold a device's
// credential. Executing the program makes it dumpable again whatever this
// process was. So the dump filter is cleared, which execve keeps and which
// leaves no memory in any dump, and RLIMIT_CORE is set to 1, soft and hard:
// below the size of any core file, and the one value at which the kernel does
// not run a crash handler a core_pattern pipes to, which would otherwise still
// receive the threads' registers. A kernel built without core dumps has no
// filter to clear, and that is not an error.
//
// Each is set before the thread is confined, while /proc is still open to it,
// so a confined program cannot write them back, and the program cannot raise
// the limit again, since it runs without CAP_SYS_RESOURCE (dropRaise).
// A failure stops the call rather than run a program that could dump.
func keepFromCoreAndFirstToGo() error {
	if err := writeProcSelf("oom_score_adj", "1000"); err != nil {
		return fmt.Errorf("failed to make the program the first to end when memory runs out: %w%s", err, procHint(err))
	}
	if err := writeProcSelf("coredump_filter", "0"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("failed to keep the program's memory out of a core dump: %w%s", err, procHint(err))
	}
	if err := setCoreLimit(&unix.Rlimit{Cur: 1, Max: 1}); err != nil {
		return fmt.Errorf("failed to limit the program's core dumps: %w", err)
	}
	return nil
}

// dropResourceCapability leaves this thread, and so the program it becomes,
// without CAP_SYS_RESOURCE, the capability that raises a hard limit. Lowering
// a limit needs nothing, and is no way out of one.
//
// The thread gives it up from what it is permitted, may use and hands on,
// and the ambient set. It is dropped from the bounding set too, so executing
// the program cannot grant it to a root user again; that needs CAP_SETPCAP,
// and a thread without it, refused, also cannot gain CAP_SYS_RESOURCE by
// executing anything, since no_new_privs (restrictThread) keeps an exec from
// adding to what the thread is permitted. Inside a user namespace of the
// launcher's own (the counted case) the thread holds every capability, but
// only for that namespace, where none raises a limit; it drops it all the
// same.
func dropResourceCapability() error {
	if err := unix.Prctl(unix.PR_CAPBSET_DROP, unix.CAP_SYS_RESOURCE, 0, 0, 0); err != nil && !errors.Is(err, unix.EPERM) {
		return fmt.Errorf("failed to drop CAP_SYS_RESOURCE from the program's bounding set: %w", err)
	}
	if err := unix.Prctl(unix.PR_CAP_AMBIENT, unix.PR_CAP_AMBIENT_LOWER, unix.CAP_SYS_RESOURCE, 0, 0); err != nil {
		return fmt.Errorf("failed to drop CAP_SYS_RESOURCE from the program's ambient capabilities: %w", err)
	}
	header := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}
	var data [2]unix.CapUserData
	if err := unix.Capget(&header, &data[0]); err != nil {
		return fmt.Errorf("failed to read the program's capabilities: %w", err)
	}
	const bit = uint32(1) << unix.CAP_SYS_RESOURCE // under 32, so in the first word
	if (data[0].Effective|data[0].Permitted|data[0].Inheritable)&bit == 0 {
		return nil
	}
	data[0].Effective &^= bit
	data[0].Permitted &^= bit
	data[0].Inheritable &^= bit
	if err := unix.Capset(&header, &data[0]); err != nil {
		return fmt.Errorf("failed to drop CAP_SYS_RESOURCE from the program: %w", err)
	}
	return nil
}

// dropRaise is dropResourceCapability, a variable so a test that runs launch
// inside the test binary keeps the test process as it was.
var dropRaise = dropResourceCapability

// prepareProgram is keepFromCoreAndFirstToGo, a variable so a test that runs
// launch inside the test binary keeps the test process as it was.
var prepareProgram = keepFromCoreAndFirstToGo

// procSelf is where a process's own /proc entries are, a variable so a test
// points it at files of its own.
var procSelf = "/proc/self/"

// setCoreLimit sets this process's core size limit, a variable so a test
// leaves its own alone.
var setCoreLimit = func(l *unix.Rlimit) error { return unix.Setrlimit(unix.RLIMIT_CORE, l) }

// procHint names the likely causes of a /proc entry this process cannot write.
func procHint(err error) string {
	if errors.Is(err, os.ErrPermission) || errors.Is(err, unix.EROFS) {
		return " (this process's /proc entries are not writable: the pleiades executable must be readable by the user running it, and /proc mounted read-write)"
	}
	return ""
}

// writeProcSelf writes value to name under procSelf.
func writeProcSelf(name, value string) error {
	f, err := os.OpenFile(procSelf+name, os.O_WRONLY, 0) // #nosec G304 -- one of two fixed /proc/self entry names
	if err != nil {
		return err
	}
	_, err = f.WriteString(value)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// closeOnExecFrom marks every descriptor from first on to close when this
// process executes another. One this process was itself handed by accident, a
// service's socket say, would otherwise reach the program, whose filter judges
// only the making of a socket.
func closeOnExecFrom(first uint) error {
	if err := unix.CloseRange(first, math.MaxUint32, unix.CLOSE_RANGE_CLOEXEC); err != nil {
		return fmt.Errorf("failed to keep this process's descriptors from the program: %w", err)
	}
	return nil
}

// startLauncher starts a launcher for the program spec describes through w,
// handing it extra (the response channel, or nil, and the program's file), and
// waits until it has become the program. A launcher that could not is reaped
// and its reason returned.
func startLauncher(w *warden, arg string, extra []*os.File, counted bool) (*exec.Cmd, error) {
	read, write, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer func() { _ = read.Close() }()
	cmd := exec.Command("/proc/self/exe") // replaced wholly by arg's program
	cmd.Args = []string{launcherName, arg}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.ExtraFiles = append(extra[:len(extra):len(extra)], write)
	start := cmd.Start
	if counted {
		start = func() error { return startCounted(cmd) }
	}
	err = w.do(start)
	_ = write.Close()
	if err != nil {
		return nil, err
	}
	reason, _ := io.ReadAll(io.LimitReader(read, maxReport))
	if len(reason) > 0 {
		_ = cmd.Wait()
		return nil, errors.New(string(reason))
	}
	return cmd, nil
}

// warden is one thread of a supervisor in a Landlock domain that does nothing
// but scope signals. The launcher is started from it, so the program's own
// domain is nested inside it, and that decides who may signal whom: the warden
// may signal the program and all it starts, the program may not signal the
// warden, and the warden may signal nobody else. So kill(-1) from this thread
// reaches exactly what the program started. The kernel does it under the lock
// that a fork needs, and refuses the fork of a process already killed, so
// nothing can be started fast enough to be missed.
type warden struct {
	work chan func() error
	done chan error
}

// newWarden starts the warden's thread. Below Landlock ABI 6 there is no scope
// to hold it to, and it returns nil: do then runs on the caller's own thread.
func newWarden(abi int) (*warden, error) {
	if scopes(abi)&unix.LANDLOCK_SCOPE_SIGNAL == 0 {
		return nil, nil
	}
	w := &warden{work: make(chan func() error), done: make(chan error)}
	go func() {
		// Never unlocked, so the thread ends with this goroutine and no other
		// ever runs on it.
		runtime.LockOSThread()
		for f := range w.work {
			w.done <- f()
		}
	}()
	if err := w.do(scopeSignals); err != nil {
		w.close()
		return nil, err
	}
	return w, nil
}

// do runs f on the warden's thread and returns its error.
func (w *warden) do(f func() error) error {
	if w == nil {
		return f()
	}
	w.work <- f
	return <-w.done
}

// close ends the warden's thread.
func (w *warden) close() {
	if w != nil {
		close(w.work)
	}
}

// killAll kills everything the program started, the program included. It does
// nothing without a warden.
func (w *warden) killAll() {
	if w != nil {
		_ = w.do(func() error { return unix.Kill(-1, unix.SIGKILL) })
	}
}

// scopeSignals puts the calling thread in a domain of its own that may signal
// only what is inside it, and checks it against the process that started this
// one: killAll on a thread the scope did not hold would end every process this
// user has.
func scopeSignals() error {
	parent := os.Getppid()
	if err := unix.Kill(parent, 0); err != nil {
		return fmt.Errorf("the process that asked for this call is gone: %w", err)
	}
	attr := unix.LandlockRulesetAttr{Scoped: unix.LANDLOCK_SCOPE_SIGNAL}
	if err := enterDomain(&attr, nil); err != nil {
		return err
	}
	if err := unix.Kill(parent, 0); !errors.Is(err, unix.EPERM) {
		return fmt.Errorf("the kernel did not hold a thread's signals to its own Landlock domain (%v)", err)
	}
	return nil
}

// enterDomain creates the Landlock ruleset attr describes, fills it through
// fill, and restricts the calling thread to it. The thread must be locked and
// never unlocked.
func enterDomain(attr *unix.LandlockRulesetAttr, fill func(ruleset int) error) error {
	// #nosec G103 -- the Landlock system calls take a pointer to a kernel
	// structure; attr outlives the call, and x/sys defines its layout from the
	// kernel's own header.
	fd, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, uintptr(unsafe.Pointer(attr)), unsafe.Sizeof(*attr), 0)
	if errno != 0 {
		return fmt.Errorf("failed to create the program's Landlock ruleset: %w", errno)
	}
	ruleset := int(fd)
	defer func() { _ = unix.Close(ruleset) }()
	if fill != nil {
		if err := fill(ruleset); err != nil {
			return err
		}
	}
	// Landlock refuses to restrict a thread that could still gain privileges by
	// executing a setuid program. This applies to this thread and what it
	// starts, never to the rest of the process.
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return fmt.Errorf("failed to set no_new_privs for the program: %w", err)
	}
	if _, _, errno := unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, uintptr(ruleset), 0, 0); errno != 0 {
		return fmt.Errorf("failed to apply the program's Landlock ruleset: %w", errno)
	}
	return nil
}
