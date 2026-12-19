// Package main: the -exec testgate gives go test, so each test package has a
// testcontainers session and reaper of its own.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
)

// execChild is the first argument that makes testgate the program go test
// runs each test binary through (-exec): it starts the binary as its own
// child and passes on its exit status and the signals go test sends.
//
// testcontainers names its session after the test binary's parent process,
// so every binary one go test starts shares one session and one reaper, and a
// package looks up the reaper the packages before it left. A reaper exits ten
// seconds after its last connection closes; one found on its way out is used,
// not replaced, and fails the package's container start (internal/testsupport's
// TestReaper_OneFoundStoppedFailsTheStartNotReplaced, for a stopped one). The
// nightly runs of 2026-12-08, 12-14 and 12-18 failed
// internal/storage/rowlocktest with "wait for reaper" so. Started through
// testgate, each binary has a parent of its own, so a package never finds
// another's reaper.
const execChild = "-testgate-exec-child"

// sessionExec is the -exec value that runs each test binary through this
// executable, or "" where it is not used: on Windows, which runs no container
// tests, and where this executable's path cannot be quoted for go test.
func sessionExec() (string, error) {
	if runtime.GOOS == "windows" {
		return "", nil
	}
	self, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("finding this executable for go test -exec: %w", err)
	}
	if strings.ContainsAny(self, "'\"\\") {
		return "", fmt.Errorf("this executable's path %q cannot be quoted for go test -exec", self)
	}
	return "'" + self + "' " + execChild, nil
}

// runTestBinary runs argv, a test binary and its arguments, as this
// process's child, and returns the exit status go test should see: the
// binary's own, or on Unix 128 plus the signal that ended it. The signals go
// test and a terminal send are passed on (forwardedSignals; SIGQUIT is go
// test's for a stack dump at its timeout). The child shares this process's
// group, which is what testgate's own stop signals, and on Linux is ended if
// this process dies first (childAttr).
func runTestBinary(argv []string) int {
	if len(argv) == 0 {
		fmt.Fprintln(os.Stderr, "testgate: "+execChild+" was given no test binary to run")
		return 2
	}
	// #nosec G204 -- the test binary go test built and handed to -exec.
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.SysProcAttr = childAttr()
	signals := make(chan os.Signal, 8)
	signal.Notify(signals, forwardedSignals...)
	defer signal.Stop(signals)
	// A parent-death signal follows the thread that started the child, so the
	// start stays on one thread for the life of this process.
	runtime.LockOSThread()
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "testgate: starting the test binary: %v\n", err)
		return 2
	}
	go func() {
		for s := range signals {
			_ = cmd.Process.Signal(s)
		}
	}()
	err := cmd.Wait()
	if err == nil {
		return 0
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		fmt.Fprintf(os.Stderr, "testgate: waiting for the test binary: %v\n", err)
		return 2
	}
	return exitStatus(exit)
}
