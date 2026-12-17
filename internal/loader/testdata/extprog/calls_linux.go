// The system calls a confined program tries directly, for what the standard
// library offers no way to ask.
package main

import (
	"fmt"
	"strconv"
	"syscall"
	"unsafe"

	"github.com/Subject-Void-LLC/the-pleiades/pkg/sdk"
)

// tryCalls attempts each way round the system call filter and reports what the
// kernel said: a datagram pair aimed at the Unix socket in "datagram", an
// io_uring, a pair of streams, which is allowed, and each way to empty the file
// in "empty" without opening it for writing. It also counts the threads of its
// parent it may signal, and says whether the descriptor "descriptor" is open.
func tryCalls(rc sdk.RunbookContext, params map[string]any) error {
	report := map[string]error{}
	if path, _ := params["datagram"].(string); path != "" {
		for name, kind := range map[string]int{"dgram": syscall.SOCK_DGRAM, "raw": syscall.SOCK_RAW} {
			pair, err := syscall.Socketpair(syscall.AF_UNIX, kind|syscall.SOCK_CLOEXEC, 0)
			if err == nil {
				err = syscall.Connect(pair[0], &syscall.SockaddrUnix{Name: path})
			}
			report["pair_"+name] = err
		}
		_, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
		report["pair_stream"] = err
		var ring [120]byte
		const ioURingSetup = 425
		// #nosec G103 -- the kernel fills a local array larger than its structure.
		if _, _, errno := syscall.Syscall(ioURingSetup, 1, uintptr(unsafe.Pointer(&ring)), 0); errno != 0 {
			report["io_uring"] = errno
		} else {
			report["io_uring"] = nil
		}
	}
	if path, _ := params["empty"].(string); path != "" {
		for name, mode := range map[string]int{"read": syscall.O_RDONLY, "mode3": syscall.O_ACCMODE} {
			fd, err := syscall.Open(path, mode|syscall.O_TRUNC|syscall.O_CLOEXEC, 0)
			if err == nil {
				_ = syscall.Close(fd)
			}
			report["empty_"+name] = err
		}
	}
	// Thread IDs come from the same numbers as process IDs, and the parent's
	// were all given out between its own and this process's.
	threads := 0
	for tid := syscall.Getppid(); tid < syscall.Getpid(); tid++ {
		if _, _, errno := syscall.Syscall(syscall.SYS_TGKILL, uintptr(syscall.Getppid()), uintptr(tid), 0); errno == 0 {
			threads++
		}
	}
	if err := rc.SetStat("signal_parent_threads", threads); err != nil {
		return err
	}
	// Each acts on another process of the same user with no signal sent. The
	// limit is only read and the rest set what is already so, since a probe that
	// landed must not harm the test; the kernel asks the same permission.
	if meddle, _ := params["meddle"].(bool); meddle {
		parent := uintptr(syscall.Getppid())
		var limit syscall.Rlimit
		var policy int32
		raw, _, _ := syscall.Syscall(syscall.SYS_GETPRIORITY, 0, 0, 0)
		nice := 20 - raw // as the kernel answers it
		attr := [12]uint32{0: 48}
		for name, call := range map[string][4]uintptr{
			"prlimit":            {syscall.SYS_PRLIMIT64, parent, syscall.RLIMIT_NOFILE, 0},
			"setpriority":        {syscall.SYS_SETPRIORITY, 0, parent, nice},
			"setpriority_group":  {syscall.SYS_SETPRIORITY, 1, 0, nice},
			"sched_setscheduler": {syscall.SYS_SCHED_SETSCHEDULER, parent, 0, uintptr(unsafe.Pointer(&policy))}, // #nosec G103 -- a local the kernel reads or fills during the call.
			"sched_setparam":     {syscall.SYS_SCHED_SETPARAM, parent, uintptr(unsafe.Pointer(&policy)), 0},     // #nosec G103 -- a local the kernel reads or fills during the call.
			"sched_setattr":      {sysSchedSetattr, parent, uintptr(unsafe.Pointer(&attr)), 0},                  // #nosec G103 -- a local the kernel reads or fills during the call.
			"own_prlimit":        {syscall.SYS_PRLIMIT64, 0, syscall.RLIMIT_NOFILE, 0},
			"own_setpriority":    {syscall.SYS_SETPRIORITY, 0, 0, nice},
		} {
			var old uintptr
			if call[0] == syscall.SYS_PRLIMIT64 {
				old = uintptr(unsafe.Pointer(&limit)) // #nosec G103 -- a local the kernel reads or fills during the call.
			}
			report["meddle_"+name] = nil
			if _, _, errno := syscall.Syscall6(call[0], call[1], call[2], call[3], old, 0, 0); errno != 0 {
				report["meddle_"+name] = errno
			}
		}
	}
	if fd, err := strconv.Atoi(fmt.Sprint(params["descriptor"])); err == nil {
		_, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_GETFD, 0)
		report["descriptor"] = nil
		if errno != 0 {
			report["descriptor"] = errno
		}
	}
	for name, err := range report {
		if err := rc.SetStat(name, outcome(err)); err != nil {
			return err
		}
	}
	return nil
}
