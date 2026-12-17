//go:build linux && !amd64 && !arm64

// Package loader: an architecture no system call filter is written for, where
// external Collections are refused (probeSeccomp).
package loader

const (
	nativeArch       = 0
	foreignNumberBit = 0
	openNumber       = noSuchCall
)
