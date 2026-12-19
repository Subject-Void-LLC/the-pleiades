//go:build windows

// Package main: the -exec child mode's details on Windows, where sessionExec
// gives go test no -exec; they exist so runTestBinary builds everywhere.
package main

import (
	"os"
	"os/exec"
	"syscall"
)

// forwardedSignals are the signals runTestBinary passes on to the test binary.
var forwardedSignals = []os.Signal{os.Interrupt}

// exitStatus is the binary's own status.
func exitStatus(exit *exec.ExitError) int { return exit.ExitCode() }

// childAttr is nothing on Windows.
func childAttr() *syscall.SysProcAttr { return nil }
