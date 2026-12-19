// What a program held to a size can see of its limits, and what happens when
// it goes past one.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/Subject-Void-LLC/the-pleiades/pkg/collection"
	"github.com/Subject-Void-LLC/the-pleiades/pkg/inventory"
	"github.com/Subject-Void-LLC/the-pleiades/pkg/sdk"
)

// grow reports its limits as the kernel shows them, its GOMAXPROCS, and what
// each way to memory its limit does not count answered. Then it does what
// params ask: holds "memory_mib" of memory it has written to, runs
// "threads" threads at once, and writes a file of "file_mib" to its scratch
// directory. A memory or thread count over its limit ends it; a file over
// its limit is refused, and reported.
func grow(_ context.Context, rc sdk.RunbookContext, _ inventory.InventoryItem, params map[string]any) (collection.Result, error) {
	stats := map[string]any{
		"gomaxprocs_env": os.Getenv("GOMAXPROCS"),
		"gomaxprocs":     runtime.GOMAXPROCS(0),
	}
	if data, err := os.ReadFile("/proc/self/limits"); err == nil {
		for line := range strings.SplitSeq(string(data), "\n") {
			for _, name := range []string{"Max data size", "Max file size", "Max processes"} {
				if rest, ok := strings.CutPrefix(line, name); ok {
					stats[name] = strings.Join(strings.Fields(rest)[:2], " ")
				}
			}
		}
	} else {
		stats["limits"] = outcome(err)
	}
	for name, err := range tryMemory() {
		stats[name] = outcome(err)
	}
	stats["cap_sys_resource"] = holdsSysResource()
	if n := number(params["memory_mib"]); n > 0 {
		// A MiB at a time, written to, as a program that grows does.
		held := make([][]byte, n)
		for i := range held {
			held[i] = make([]byte, 1<<20)
			for j := 0; j < len(held[i]); j += 4096 {
				held[i][j] = 1
			}
		}
		stats["memory"] = len(held)
		runtime.KeepAlive(held)
	}
	if n := number(params["threads"]); n > 0 {
		started := make(chan struct{})
		for range n {
			go func() {
				runtime.LockOSThread()
				started <- struct{}{}
				time.Sleep(time.Second)
			}()
		}
		for range n {
			<-started
		}
		stats["threads"] = n
	}
	if n := number(params["file_mib"]); n > 0 {
		stats["file"] = outcome(writeFile(filepath.Join(os.TempDir(), "grown"), n))
	}
	for key, value := range stats {
		if err := rc.SetStat(key, value); err != nil {
			return collection.Result{}, err
		}
	}
	return collection.Result{}, nil
}

// writeFile writes mib MiB to path a MiB at a time.
func writeFile(path string, mib int) error {
	f, err := os.Create(path) // #nosec G304 -- a file in the program's own scratch directory.
	if err != nil {
		return err
	}
	chunk := make([]byte, 1<<20)
	for range mib {
		if _, err := f.Write(chunk); err != nil {
			_ = f.Close()
			return err
		}
	}
	return f.Close()
}

// tryMemory asks for memory each way RLIMIT_DATA does not count, and private
// anonymous memory, which it does, as the control.
func tryMemory() map[string]error {
	report := map[string]error{}
	mmap := func(flags int) error {
		b, err := syscall.Mmap(-1, 0, 4096, syscall.PROT_READ|syscall.PROT_WRITE, flags)
		if err == nil {
			_ = syscall.Munmap(b)
		}
		return err
	}
	report["mmap_shared_anonymous"] = mmap(syscall.MAP_SHARED | syscall.MAP_ANON)
	report["mmap_shared_validate_anonymous"] = mmap(0x03 /* MAP_SHARED_VALIDATE */ | syscall.MAP_ANON)
	report["mmap_private_anonymous"] = mmap(syscall.MAP_PRIVATE | syscall.MAP_ANON)
	// Memory the kernel counts as stack, not data: 512 MiB, past every
	// limit S sets, written to so it is held.
	if b, err := syscall.Mmap(-1, 0, 512<<20, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_PRIVATE|syscall.MAP_ANON|syscall.MAP_GROWSDOWN); err == nil {
		for i := 0; i < len(b); i += 4096 {
			b[i] = 1
		}
		_ = syscall.Munmap(b)
		report["mmap_growsdown_512mib"] = nil
	} else {
		report["mmap_growsdown_512mib"] = err
	}
	// Raising its own limit, which needs CAP_SYS_RESOURCE.
	var data syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_DATA, &data); err == nil {
		raised := syscall.Rlimit{Cur: data.Max * 2, Max: data.Max * 2}
		report["raise_data"] = syscall.Setrlimit(syscall.RLIMIT_DATA, &raised)
	}
	mq, _, errno := syscall.Syscall(syscall.SYS_MSGGET, 0 /* IPC_PRIVATE */, 0o1600, 0)
	report["msgget"] = errnoOf(0, 0, errno)
	if errno == 0 {
		_, _, _ = syscall.Syscall(syscall.SYS_MSGCTL, mq, 0 /* IPC_RMID */, 0)
	}
	name := []byte("m\x00")
	// #nosec G103 -- the kernel reads a local name during the call.
	report["memfd_create"] = errnoOf(syscall.Syscall(sysMemfdCreate, uintptr(unsafe.Pointer(&name[0])), 0, 0))
	report["memfd_secret"] = errnoOf(syscall.Syscall(447 /* memfd_secret, the same number on both */, 0, 0, 0))
	id, _, errno := syscall.Syscall(syscall.SYS_SHMGET, 0 /* IPC_PRIVATE */, 4096, 0o1600 /* IPC_CREAT|0600 */)
	report["shmget"] = errnoOf(0, 0, errno)
	if errno == 0 {
		// It outlives the process that made it unless removed.
		_, _, _ = syscall.Syscall(syscall.SYS_SHMCTL, id, 0 /* IPC_RMID */, 0)
	}
	return report
}

// errnoOf is a raw system call's error, or nil.
func errnoOf(_, _ uintptr, errno syscall.Errno) error {
	if errno != 0 {
		return errno
	}
	return nil
}

// number is a param as a whole number, or 0.
func number(v any) int {
	n, _ := strconv.Atoi(fmt.Sprint(v))
	return n
}

// holdsSysResource names the capability sets in /proc/self/status that let
// this process use CAP_SYS_RESOURCE (24), the one that raises a hard limit,
// or "none". The bounding set is left out: it limits what a root user's exec
// grants, and every unprivileged process keeps it full.
func holdsSysResource() string {
	data, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return outcome(err)
	}
	var holding []string
	for line := range strings.SplitSeq(string(data), "\n") {
		name, value, ok := strings.Cut(line, ":")
		if !ok || !strings.HasPrefix(name, "Cap") || name == "CapBnd" {
			continue
		}
		bits, err := strconv.ParseUint(strings.TrimSpace(value), 16, 64)
		if err == nil && bits&(1<<24) != 0 {
			holding = append(holding, name)
		}
	}
	if len(holding) == 0 {
		return "none"
	}
	return strings.Join(holding, " ")
}
