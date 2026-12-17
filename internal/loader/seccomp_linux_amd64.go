//go:build linux && amd64

// Package loader: the x86-64 numbers the system call filter is built from.
package loader

import "golang.org/x/sys/unix"

const (
	// nativeArch is how the kernel names this architecture to a filter.
	nativeArch = unix.AUDIT_ARCH_X86_64
	// foreignNumberBit marks an x32 call, which shares this architecture's
	// name and numbers some calls differently.
	foreignNumberBit = 0x40000000
	// openNumber is open(2).
	openNumber = uint32(unix.SYS_OPEN)
)
