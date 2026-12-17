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
	if err := restrictThread(spec.confineRules(), spec.ABI); err != nil {
		return err
	}
	// #nosec G204 -- the path and words the loader built from a program it
	// vetted (newCommand), handed over by the process that started this one.
	return fmt.Errorf("failed to execute it: %w", syscall.Exec(spec.Path, []string{spec.Name, spec.Command}, os.Environ()))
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
func startLauncher(w *warden, arg string, extra []*os.File) (*exec.Cmd, error) {
	read, write, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer func() { _ = read.Close() }()
	cmd := exec.Command("/proc/self/exe") // replaced wholly by arg's program
	cmd.Args = []string{launcherName, arg}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.ExtraFiles = append(extra[:len(extra):len(extra)], write)
	err = w.do(cmd.Start)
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
