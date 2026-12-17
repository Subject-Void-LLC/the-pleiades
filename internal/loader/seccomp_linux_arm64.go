//go:build linux && arm64

// Package loader: the arm64 numbers the system call filter is built from.
package loader

import "golang.org/x/sys/unix"

const (
	// nativeArch is how the kernel names this architecture to a filter. Its
	// 32-bit calls carry another name.
	nativeArch = unix.AUDIT_ARCH_AARCH64
	// foreignNumberBit is unused here.
	foreignNumberBit = 0
	// openNumber is unused: arm64 has openat alone.
	openNumber = noSuchCall
)
