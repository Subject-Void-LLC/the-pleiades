//go:build linux

// Package loader: confinement on Linux, through Landlock and, for what it does
// not decide, seccomp (seccomp_linux.go).
package loader

import (
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Landlock's filesystem access rights, grouped by the first ABI version
// that has them. The kernel refuses a right it does not know, so the set
// a ruleset handles is built from the running kernel's version.
const (
	// fsRightsV1 is every right ABI 1 has: execute, write, read, list,
	// remove a directory or file, and make each kind of file.
	fsRightsV1 = unix.LANDLOCK_ACCESS_FS_EXECUTE | unix.LANDLOCK_ACCESS_FS_WRITE_FILE |
		unix.LANDLOCK_ACCESS_FS_READ_FILE | unix.LANDLOCK_ACCESS_FS_READ_DIR |
		unix.LANDLOCK_ACCESS_FS_REMOVE_DIR | unix.LANDLOCK_ACCESS_FS_REMOVE_FILE |
		unix.LANDLOCK_ACCESS_FS_MAKE_CHAR | unix.LANDLOCK_ACCESS_FS_MAKE_DIR |
		unix.LANDLOCK_ACCESS_FS_MAKE_REG | unix.LANDLOCK_ACCESS_FS_MAKE_SOCK |
		unix.LANDLOCK_ACCESS_FS_MAKE_FIFO | unix.LANDLOCK_ACCESS_FS_MAKE_BLOCK |
		unix.LANDLOCK_ACCESS_FS_MAKE_SYM

	// fileRights are the rights that make sense on a single file rather
	// than a directory. A rule on a file may grant only these.
	fileRights = unix.LANDLOCK_ACCESS_FS_EXECUTE | unix.LANDLOCK_ACCESS_FS_WRITE_FILE |
		unix.LANDLOCK_ACCESS_FS_READ_FILE | unix.LANDLOCK_ACCESS_FS_TRUNCATE |
		unix.LANDLOCK_ACCESS_FS_IOCTL_DEV
)

// probeLandlock asks the kernel which Landlock ABI version it offers. It
// is a variable so a test can stand in for a kernel without Landlock.
var probeLandlock = func() (int, error) {
	abi, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0, unix.LANDLOCK_CREATE_RULESET_VERSION)
	if errno != 0 {
		return 0, errno
	}
	return int(abi), nil
}

// confinementAvailable returns the Landlock ABI version the kernel
// offers, or an error saying why programs cannot be confined here.
func confinementAvailable() (int, error) {
	abi, err := probeLandlock()
	if err != nil || abi < 1 {
		reason := "it reports no version"
		if err != nil {
			reason = err.Error()
		}
		return 0, fmt.Errorf("this kernel does not offer Landlock (%s), which confines each program to what it was handed; "+
			"external Collections are refused rather than run unconfined (Landlock needs Linux 5.13 or later, enabled in the kernel's lsm= list)", reason)
	}
	if err := probeSeccomp(); err != nil {
		return 0, fmt.Errorf("this system cannot filter a program's system calls (%w), without which it could reach a container engine "+
			"or another local service through its socket; external Collections are refused rather than run that way "+
			"(the filter needs Linux 4.14 or later with seccomp, on amd64 or arm64)", err)
	}
	return abi, nil
}

// protectProcess marks this process as not dumpable. Its memory and its
// starting environment under /proc then belong to root, so a program it
// starts, which runs as the same user, cannot read the master key or the
// broker's credentials out of them (FAILURE_PATTERNS 251). The one cost
// is that this process leaves no core file and a debugger cannot attach
// to it, which is why Load does this only when it is about to start a
// program.
func protectProcess() error {
	if err := unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0); err != nil {
		return fmt.Errorf("failed to mark this process not dumpable: %w", err)
	}
	return nil
}

// handledRights is every filesystem right the kernel at abi knows. A
// ruleset handling all of them denies each one everywhere no rule grants
// it.
func handledRights(abi int) uint64 {
	rights := uint64(fsRightsV1)
	if abi >= 2 {
		rights |= unix.LANDLOCK_ACCESS_FS_REFER
	}
	if abi >= 3 {
		rights |= unix.LANDLOCK_ACCESS_FS_TRUNCATE
	}
	if abi >= 5 {
		rights |= unix.LANDLOCK_ACCESS_FS_IOCTL_DEV
	}
	return rights
}

// scopes is the IPC scoping the kernel at abi offers: from ABI 6 a
// program can neither signal a process outside its domain, such as
// The Pleiades itself, nor connect to an abstract Unix socket created outside
// it.
func scopes(abi int) uint64 {
	if abi >= 6 {
		return unix.LANDLOCK_SCOPE_SIGNAL | unix.LANDLOCK_SCOPE_ABSTRACT_UNIX_SOCKET
	}
	return 0
}

// rights turns an access class into Landlock rights.
func (a accessClass) rights() uint64 {
	read := uint64(unix.LANDLOCK_ACCESS_FS_READ_FILE | unix.LANDLOCK_ACCESS_FS_READ_DIR)
	switch a {
	case readExec:
		return read | unix.LANDLOCK_ACCESS_FS_EXECUTE
	case readOnly:
		return read
	case device:
		return unix.LANDLOCK_ACCESS_FS_READ_FILE | unix.LANDLOCK_ACCESS_FS_WRITE_FILE |
			unix.LANDLOCK_ACCESS_FS_TRUNCATE | unix.LANDLOCK_ACCESS_FS_IOCTL_DEV
	default:
		return ^uint64(0)
	}
}

// restrictThread confines the calling thread to rules and puts it under the
// system call filter. It must run on a thread that is locked and will never be
// unlocked (launch).
func restrictThread(rules []confineRule, abi int) error {
	handled := handledRights(abi)
	// x/sys v0.49 names the fields as the kernel's header does
	// (handled_access_fs) and adds the quiet ones, left zero: the kernel
	// copies the struct with copy_struct_from_user, which takes a larger
	// one than it knows when the extra bytes are zero, so an older kernel
	// reads the same ruleset as before.
	attr := unix.LandlockRulesetAttr{Handled_access_fs: handled, Scoped: scopes(abi)}
	err := enterDomain(&attr, func(ruleset int) error {
		for _, r := range rules {
			if err := addRule(ruleset, r, handled); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return restrictCalls(abi)
}

// addRule grants r's access beneath r.path in ruleset. An optional path
// that does not exist is skipped; any other failure refuses the run.
func addRule(ruleset int, r confineRule, handled uint64) error {
	pathFD, err := unix.Open(r.path, unix.O_PATH|unix.O_CLOEXEC, 0)
	if err != nil {
		if !r.required && errors.Is(err, unix.ENOENT) {
			return nil
		}
		return fmt.Errorf("failed to open %s for the program's confinement: %w", r.path, err)
	}
	defer func() { _ = unix.Close(pathFD) }()

	var st unix.Stat_t
	if err := unix.Fstat(pathFD, &st); err != nil {
		return fmt.Errorf("failed to stat %s for the program's confinement: %w", r.path, err)
	}
	access := r.access.rights() & handled
	if st.Mode&unix.S_IFMT != unix.S_IFDIR {
		access &= fileRights
	}

	attr := unix.LandlockPathBeneathAttr{Allowed_access: access, Parent_fd: int32(pathFD)} // #nosec G115 -- a file descriptor always fits in 32 bits.
	// #nosec G103 -- as in enterDomain: a pointer to a local
	// kernel structure for the duration of one system call.
	if _, _, errno := unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, uintptr(ruleset), unix.LANDLOCK_RULE_PATH_BENEATH,
		uintptr(unsafe.Pointer(&attr)), 0, 0, 0); errno != 0 {
		return fmt.Errorf("failed to allow %s to the program: %w", r.path, errno)
	}
	return nil
}
