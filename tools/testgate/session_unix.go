//go:build unix

// Package main: the signals the -exec child passes on, and the exit status of
// a test binary a signal ended, on Unix.
package main

import (
	"os"
	"os/exec"
	"syscall"
)

// forwardedSignals are the signals runTestBinary passes on to the test binary.
var forwardedSignals = []os.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGQUIT, syscall.SIGHUP}

// exitStatus is the binary's own status, or 128 plus the signal that ended it,
// as a shell reports one.
func exitStatus(exit *exec.ExitError) int {
	if status, ok := exit.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return 128 + int(status.Signal())
	}
	return exit.ExitCode()
}
