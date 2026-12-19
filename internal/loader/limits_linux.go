//go:build linux

// Package loader: holding a program to its Limits, and the user namespace that
// lets its thread count be held at all.
package loader

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// The kernel counts RLIMIT_NPROC over every thread the user runs, The
// Pleiades and a desktop session included, so a limit of 32 set in an ordinary
// process stops a program at its first thread when the user already runs
// hundreds. Inside a user namespace of its own the count starts at the
// launcher, and the limit holds the program alone. The launcher is started in
// one with the user's own IDs mapped to themselves, so the program's files and
// signals are as they were; a program that makes a namespace of its own is still
// held by this one's count.

// A process that is not dumpable has /proc entries owned by root, and so has a
// child until that child executes, so neither can write the child's ID maps.
// The loader and the supervisor are not dumpable. So the probe is asked by a
// fresh execution of this file, which is, and the supervisor is dumpable only
// while it starts the launcher (startCounted).

// userNSProbeName and userNSAskName are the argument zero that make this
// executable, respectively, exit at once, and start one that does in a user
// namespace and report how that went.
const (
	userNSProbeName = "pleiades-collection-userns-probe"
	userNSAskName   = "pleiades-collection-userns-ask"
)

// init ends a probe as soon as it has started, and runs an ask.
func init() {
	if len(os.Args) != 1 {
		return
	}
	switch os.Args[0] {
	case userNSProbeName:
		_, _, _ = unix.RawSyscall(unix.SYS_EXIT_GROUP, 0, 0, 0)
	case userNSAskName:
		cmd := exec.Command("/proc/self/exe")
		cmd.Args = []string{userNSProbeName}
		cmd.SysProcAttr = inUserNamespace()
		code := uintptr(0)
		if err := cmd.Run(); err != nil {
			_, _ = os.Stderr.WriteString(err.Error())
			code = 1
		}
		_, _, _ = unix.RawSyscall(unix.SYS_EXIT_GROUP, code, 0, 0)
	}
}

// inUserNamespace is how the launcher is started when its program's threads
// are to be counted: in a new user namespace, the user's IDs mapped to
// themselves, setgroups refused.
func inUserNamespace() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{
		Cloneflags:  syscall.CLONE_NEWUSER,
		UidMappings: []syscall.SysProcIDMap{{ContainerID: os.Getuid(), HostID: os.Getuid(), Size: 1}},
		GidMappings: []syscall.SysProcIDMap{{ContainerID: os.Getgid(), HostID: os.Getgid(), Size: 1}},
	}
}

// userNamespaces reports why a program's threads cannot be counted on this
// machine, or nil when they can. A yes is kept for the life of the process; a
// no is asked again after noRetry, since one cause is a passing shortage.
var userNamespaces = func() error {
	nsProbe.Lock()
	defer nsProbe.Unlock()
	if nsProbe.asked.IsZero() || (nsProbe.err != nil && time.Since(nsProbe.asked) > noRetry) {
		nsProbe.err, nsProbe.asked = askUserNamespaces(), time.Now()
	}
	return nsProbe.err
}

// nsProbe is userNamespaces' last answer and when it was asked.
var nsProbe struct {
	sync.Mutex
	asked time.Time
	err   error
}

// noRetry is how long a no from the probe stands.
const noRetry = time.Minute

// askUserNamespaces asks a fresh execution of this file to start one in a
// user namespace, within probeTimeout. A kernel before 5.14 counts a user's
// threads across every namespace, so one there is no use either, and the
// kernel holds root (the user mapped to itself, so root inside too) to no
// thread limit at all.
func askUserNamespaces() error {
	if os.Getuid() == 0 {
		return errors.New("the kernel holds no process of root's to a thread limit, and The Pleiades runs as root")
	}
	var u unix.Utsname
	if err := unix.Uname(&u); err == nil {
		var major, minor int
		if _, err := fmt.Sscanf(unix.ByteSliceToString(u.Release[:]), "%d.%d", &major, &minor); err == nil && (major < 5 || major == 5 && minor < 14) {
			return fmt.Errorf("this kernel, Linux %d.%d, counts a user's threads across every user namespace; 5.14 counts them in each", major, minor)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/proc/self/exe")
	cmd.Args = []string{userNSAskName}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("this machine cannot start a process in a user namespace of its own (%s); user.max_user_namespaces or a security module may forbid it", strings.TrimSpace(string(out)+" "+err.Error()))
	}
	return nil
}

// probeTimeout bounds the probe, which takes milliseconds.
const probeTimeout = 10 * time.Second

// startCounted starts cmd, a launcher, in a user namespace of its own, with
// this process dumpable for as long as that takes, so its ID maps can be
// written. Nothing the program could reach runs in that time: it is not yet
// started, and every other program is confined to its own domain, which
// Landlock keeps from tracing this one. If this process cannot be made not
// dumpable again, the launcher is killed and the call fails.
func startCounted(cmd *exec.Cmd) error {
	cmd.SysProcAttr = inUserNamespace()
	if err := unix.Prctl(unix.PR_SET_DUMPABLE, 1, 0, 0, 0); err != nil {
		return fmt.Errorf("failed to start the program where its threads can be counted: %w", err)
	}
	err := cmd.Start()
	if perr := protectProcess(); perr != nil {
		if err == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
		return perr
	}
	return err
}

// applyLimits sets l on this process, hard, as the last thing before it
// becomes the program, which runs without the capability to raise them
// (dropResourceCapability). Threads are limited only in a user namespace of its own
// (counted is true): outside one the count is the whole user's. It is a
// variable so a test that runs launch inside the test binary keeps its own.
var applyLimits = func(l Limits, counted bool) error {
	set := func(what string, resource int, n uint64) error {
		if err := unix.Setrlimit(resource, &unix.Rlimit{Cur: n, Max: n}); err != nil {
			return fmt.Errorf("failed to limit the program's %s to %d: %w", what, n, err)
		}
		return nil
	}
	if err := set("private memory", unix.RLIMIT_DATA, l.Memory); err != nil {
		return err
	}
	if err := set("largest file", unix.RLIMIT_FSIZE, l.File); err != nil {
		return err
	}
	if counted {
		return set("threads", unix.RLIMIT_NPROC, l.Threads)
	}
	return nil
}
