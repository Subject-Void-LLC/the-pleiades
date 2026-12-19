//go:build linux

// Package main: the test binary's parent-death signal, on Linux.
package main

import "syscall"

// childAttr ends the test binary when the process running it dies, so a
// SIGKILL to that process leaves no test running unwatched.
func childAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
}
