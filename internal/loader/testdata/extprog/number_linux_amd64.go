//go:build linux && amd64

// The number of a system call package syscall does not name.
package main

// sysSchedSetattr is sched_setattr.
const sysSchedSetattr = 314

// sysMemfdCreate is memfd_create.
const sysMemfdCreate = 319
