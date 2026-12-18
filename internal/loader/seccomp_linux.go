//go:build linux

// Package loader: the system calls an external program is refused, through
// seccomp, for what Landlock does not decide.
package loader

import (
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Landlock decides which files a program opens. Connecting to a Unix socket by
// its path opens nothing, so no file rule covers it, and whoever may connect to
// a container engine's socket, or to a user's own systemd, can have that service
// read or start anything. The filter closes that, and on a kernel whose Landlock
// cannot see a truncation (ABI 1 and 2, Linux 5.13 to 6.1) the ways to empty a
// file without opening it for writing.
//
// It refuses by naming what is refused, so it must name every way to the same
// end:
//
//   - socket(AF_UNIX), and a socketpair(AF_UNIX) of datagrams, which can be
//     aimed at another socket after it is made. A pair of streams or of
//     sequenced packets is connected for good, and stays allowed.
//   - io_uring, which makes and opens things with no system call to look at.
//   - the calls that change another process's limits, priority or scheduling.
//     They ask only for the same user, and Landlock judges none: a limit of no
//     processor time ends the supervisor, or The Pleiades, with no signal sent.
//     A program may make each for the calling thread, named as 0. One naming a
//     thread by its ID is refused even for its own, since a filter cannot tell.
//     sched_setaffinity stays, as ordinary libraries name a thread in it.
//   - memory that RLIMIT_DATA does not count: memfd_create and memfd_secret,
//     System V shared memory and message queues (which also outlive the
//     call), anonymous memory mapped shared, and memory mapped to grow down,
//     which the kernel counts as stack. None is how Go or an ordinary C
//     library gets its memory or its threads' stacks.
//   - the 32-bit system calls a 64-bit kernel also answers, which number the
//     same calls differently.

// Offsets into the kernel's struct seccomp_data. Both architectures here are
// little-endian, so an argument's low 32 bits, all the kernel reads of an int,
// come first.
const (
	offsetNumber = 0
	offsetArch   = 4
	offsetArgs   = 16
)

// truncatingOpen masks the bits of an open's flags that decide whether it
// empties the file: the access mode and O_TRUNC.
const truncatingOpen = unix.O_ACCMODE | unix.O_TRUNC

// filter assembles a classic BPF program.
type filter []unix.SockFilter

// load reads the 32-bit word at offset into the accumulator.
func (f *filter) load(offset uint32) {
	*f = append(*f, unix.SockFilter{Code: unix.BPF_LD | unix.BPF_W | unix.BPF_ABS, K: offset})
}

// and masks the accumulator.
func (f *filter) and(mask uint32) {
	*f = append(*f, unix.SockFilter{Code: unix.BPF_ALU | unix.BPF_AND | unix.BPF_K, K: mask})
}

// ret ends the program with an action.
func (f *filter) ret(action uint32) {
	*f = append(*f, unix.SockFilter{Code: unix.BPF_RET | unix.BPF_K, K: action})
}

// retIf ends the program with an action when the accumulator equals value.
func (f *filter) retIf(value, action uint32) {
	*f = append(*f, unix.SockFilter{Code: unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K, Jf: 1, K: value})
	f.ret(action)
}

// retUnless ends the program with an action unless the accumulator equals value.
func (f *filter) retUnless(value, action uint32) {
	*f = append(*f, unix.SockFilter{Code: unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K, Jt: 1, K: value})
	f.ret(action)
}

// onCall runs body's instructions only for system call number, and leaves the
// number in the accumulator for the next one.
func (f *filter) onCall(number uint32, body func(*filter)) {
	var inner filter
	body(&inner)
	inner.load(offsetNumber)
	// #nosec G115 -- a body is a handful of instructions, far under 255.
	*f = append(*f, unix.SockFilter{Code: unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K, Jf: uint8(len(inner)), K: number})
	*f = append(*f, inner...)
}

// argument is the offset of a system call's nth argument, counted from 0.
func argument(n uint32) uint32 { return offsetArgs + 8*n }

// refuse is the action that fails the call with errno.
func refuse(errno unix.Errno) uint32 {
	return unix.SECCOMP_RET_ERRNO | uint32(errno)&unix.SECCOMP_RET_DATA // #nosec G115 -- an errno is at most 4095.
}

// programFilter is the filter a program runs under on a kernel whose Landlock
// is at abi.
func programFilter(abi int) filter {
	var f filter
	f.load(offsetArch)
	// A call in another architecture's numbering cannot be judged by this
	// one's numbers. No program built for this system makes one.
	f = append(f, unix.SockFilter{Code: unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K, Jt: 1, K: nativeArch})
	f.ret(unix.SECCOMP_RET_KILL_PROCESS)
	f.load(offsetNumber)
	if foreignNumberBit != 0 {
		f = append(f, unix.SockFilter{Code: unix.BPF_JMP | unix.BPF_JGE | unix.BPF_K, Jf: 1, K: foreignNumberBit})
		f.ret(unix.SECCOMP_RET_KILL_PROCESS)
	}
	f.onCall(unix.SYS_SOCKET, func(f *filter) {
		f.load(argument(0))
		f.retIf(unix.AF_UNIX, refuse(unix.EACCES))
	})
	f.onCall(unix.SYS_SOCKETPAIR, func(f *filter) {
		f.load(argument(1))
		f.and(0xf) // the type, without SOCK_CLOEXEC and SOCK_NONBLOCK
		f.retIf(unix.SOCK_DGRAM, refuse(unix.EACCES))
		f.retIf(unix.SOCK_RAW, refuse(unix.EACCES)) // a datagram pair by another name
	})
	f.onCall(unix.SYS_IO_URING_SETUP, func(f *filter) { f.ret(refuse(unix.ENOSYS)) })
	// A library offered memfd_create falls back on a file when told it does
	// not exist; System V memory has no such fallback, and is refused.
	f.onCall(unix.SYS_MEMFD_CREATE, func(f *filter) { f.ret(refuse(unix.ENOSYS)) })
	f.onCall(unix.SYS_MEMFD_SECRET, func(f *filter) { f.ret(refuse(unix.ENOSYS)) })
	f.onCall(unix.SYS_SHMGET, func(f *filter) { f.ret(refuse(unix.EPERM)) })
	f.onCall(unix.SYS_MSGGET, func(f *filter) { f.ret(refuse(unix.EPERM)) })
	f.onCall(unix.SYS_MMAP, func(f *filter) {
		f.load(argument(3))
		f.and(unix.MAP_TYPE | unix.MAP_ANONYMOUS)
		f.retIf(unix.MAP_SHARED|unix.MAP_ANONYMOUS, refuse(unix.EPERM))
		f.retIf(unix.MAP_SHARED_VALIDATE|unix.MAP_ANONYMOUS, refuse(unix.EPERM))
		f.load(argument(3))
		f.and(unix.MAP_GROWSDOWN)
		f.retIf(unix.MAP_GROWSDOWN, refuse(unix.EPERM))
	})
	for _, call := range []uint32{unix.SYS_PRLIMIT64, unix.SYS_SCHED_SETSCHEDULER, unix.SYS_SCHED_SETPARAM, unix.SYS_SCHED_SETATTR} {
		f.onCall(call, func(f *filter) {
			f.load(argument(0))
			f.retUnless(0, refuse(unix.EPERM))
		})
	}
	// One process, not a group or a user, both of which hold the supervisor.
	f.onCall(unix.SYS_SETPRIORITY, func(f *filter) {
		f.load(argument(0))
		f.retUnless(unix.PRIO_PROCESS, refuse(unix.EPERM))
		f.load(argument(1))
		f.retUnless(0, refuse(unix.EPERM))
	})
	if abi < 3 {
		f.refuseTruncation()
	}
	f.ret(unix.SECCOMP_RET_ALLOW)
	return f
}

// refuseTruncation refuses emptying a file that is not open for writing, which
// Landlock before ABI 3 does not see. An open for writing is Landlock's to
// judge, with or without O_TRUNC, so only the two other access modes are
// refused with it: reading, and the mode 3 Linux keeps for drivers, for which
// Landlock asks for no right at all. openat2 passes its flags in memory, where
// a filter cannot read them; a caller told it does not exist uses openat.
func (f *filter) refuseTruncation() {
	judge := func(flags uint32) func(*filter) {
		return func(f *filter) {
			f.load(argument(flags))
			f.and(truncatingOpen)
			f.retIf(unix.O_TRUNC|unix.O_RDONLY, refuse(unix.EACCES))
			f.retIf(unix.O_TRUNC|unix.O_ACCMODE, refuse(unix.EACCES))
		}
	}
	f.onCall(unix.SYS_TRUNCATE, func(f *filter) { f.ret(refuse(unix.EACCES)) })
	if openNumber != noSuchCall {
		f.onCall(openNumber, judge(1))
	}
	f.onCall(unix.SYS_OPENAT, judge(2))
	f.onCall(unix.SYS_OPEN_BY_HANDLE_AT, judge(2))
	f.onCall(unix.SYS_OPENAT2, func(f *filter) { f.ret(refuse(unix.ENOSYS)) })
}

// noSuchCall stands for a system call an architecture does not have.
const noSuchCall = ^uint32(0)

// probeSeccomp asks whether this kernel can run the filter. It is a variable so
// a test can stand in for one that cannot.
var probeSeccomp = func() error {
	if nativeArch == 0 {
		return fmt.Errorf("no filter is written for %s", runtime.GOARCH)
	}
	for _, action := range []uint32{unix.SECCOMP_RET_ERRNO, unix.SECCOMP_RET_KILL_PROCESS} {
		// #nosec G103 -- the kernel reads one local word during the call.
		if _, _, errno := unix.Syscall(unix.SYS_SECCOMP, unix.SECCOMP_GET_ACTION_AVAIL, 0, uintptr(unsafe.Pointer(&action))); errno != 0 {
			return errno
		}
	}
	return nil
}

// restrictCalls puts the calling thread, and everything it starts, under the
// filter. The thread must already have no_new_privs, and must be one that is
// never used again (launch).
func restrictCalls(abi int) error {
	f := programFilter(abi)
	prog := unix.SockFprog{Len: uint16(len(f)), Filter: &f[0]} // #nosec G115 -- well under a hundred instructions.
	// #nosec G103 -- as in enterDomain: a pointer to a local kernel
	// structure for the duration of one system call.
	_, _, errno := unix.Syscall(unix.SYS_SECCOMP, unix.SECCOMP_SET_MODE_FILTER, 0, uintptr(unsafe.Pointer(&prog)))
	runtime.KeepAlive(f)
	if errno != 0 {
		return fmt.Errorf("failed to apply the program's system call filter: %w", errno)
	}
	return nil
}
