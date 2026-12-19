//go:build unix && !linux

// Package main: no parent-death signal on Unix systems other than Linux.
package main

import "syscall"

// childAttr is nothing here: only Linux has a parent-death signal. The child
// shares this process's group, which testgate's stop signals as a whole.
func childAttr() *syscall.SysProcAttr { return nil }
