// Package loader: what an external program may use while it runs one method,
// by the size the method declares or the person approving its build chose.
package loader

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/Subject-Void-LLC/the-pleiades/pkg/collection"
)

// Limits is what a program may use while it runs one method. Each is set hard
// in the program's process, just before it starts, so it cannot raise them.
// An approval records an S, M or L by its name alone, so a later release's
// numbers for it apply, and an XL with its numbers.
type Limits struct {
	// Size names the size the numbers belong to.
	Size collection.Size `json:"size"`
	// Memory is the most private memory, in bytes, any one of its processes
	// may hold (RLIMIT_DATA).
	Memory uint64 `json:"memory,omitempty"`
	// Threads is how many threads and processes it may run at once, counted
	// together (RLIMIT_NPROC, inside a user namespace of its own).
	Threads uint64 `json:"threads,omitempty"`
	// File is the largest file, in bytes, it may write (RLIMIT_FSIZE).
	File uint64 `json:"file,omitempty"`
}

const (
	kib = 1 << 10
	mib = 1 << 20
	gib = 1 << 30
	tib = 1 << 40
)

// sizeLimits is the numbers each size but XL stands for. They were measured
// against real programs: a program built with pkg/external that does nothing
// holds about 76 MiB of private memory in 5 to 7 threads, and a search over a
// 147 MiB index about 720 MiB in 10 to 25, depending on how many processors
// Go may use.
var sizeLimits = map[collection.Size]Limits{
	collection.SizeSmall:  {Size: collection.SizeSmall, Memory: 256 * mib, Threads: 32, File: 64 * mib},
	collection.SizeMedium: {Size: collection.SizeMedium, Memory: 2 * gib, Threads: 64, File: 512 * mib},
	collection.SizeLarge:  {Size: collection.SizeLarge, Memory: 8 * gib, Threads: 128, File: 4 * gib},
}

// smallest is the least any approved limits may be: a Go program needs about
// this much to start at all.
var smallest = sizeLimits[collection.SizeSmall]

// largest bounds what an approval may give, so a typing slip is refused
// rather than read as no limit.
var largest = Limits{Memory: tib, Threads: 4096, File: tib}

// LimitsOf is the numbers size stands for. XL has none of its own.
func LimitsOf(size collection.Size) (Limits, error) {
	l, ok := sizeLimits[size.OrDefault()]
	if !ok {
		return Limits{}, fmt.Errorf("size %s has no numbers of its own: the person approving the build sets them with --limits", size)
	}
	return l, nil
}

// GOMAXPROCS is how many processors Go may use in a program held to l: one for
// every eight threads it may run, which leaves the rest for system calls and
// the runtime's own.
func (l Limits) GOMAXPROCS() uint64 { return max(1, l.Threads/8) }

// validate refuses an approval's limits that are not a size's name alone, or
// XL with numbers between smallest and largest.
func (l Limits) validate() error {
	if l.Size != collection.SizeExtraLarge {
		if _, ok := sizeLimits[l.Size]; !ok || l != (Limits{Size: l.Size}) {
			return fmt.Errorf("limits %q: an approval records S, M or L by name alone, and XL with its numbers", l.Size)
		}
		return nil
	}
	check := func(what string, v, low, high uint64, show func(uint64) string) error {
		if v < low || v > high {
			return fmt.Errorf("%s %s is outside %s to %s", what, show(v), show(low), show(high))
		}
		return nil
	}
	count := func(v uint64) string { return strconv.FormatUint(v, 10) }
	return errors.Join(
		check("memory", l.Memory, smallest.Memory, largest.Memory, FormatBytes),
		check("threads", l.Threads, smallest.Threads, largest.Threads, count),
		check("largest file", l.File, smallest.File, largest.File, FormatBytes),
	)
}

// String is l as one line a person reads before approving.
func (l Limits) String() string {
	return fmt.Sprintf("%s: memory %s a process, %d threads, files up to %s", l.Size, FormatBytes(l.Memory), l.Threads, FormatBytes(l.File))
}

// ParseLimits reads the XL numbers a person gives at approval, as
// memory=16GiB,threads=256,file=8GiB. Each must be given.
func ParseLimits(s string) (Limits, error) {
	l := Limits{Size: collection.SizeExtraLarge}
	seen := map[string]bool{}
	for part := range strings.SplitSeq(s, ",") {
		key, value, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok || seen[key] {
			return Limits{}, fmt.Errorf("limits %q: each of memory, threads and file is given once, as key=value", s)
		}
		seen[key] = true
		var err error
		switch key {
		case "memory":
			l.Memory, err = ParseBytes(value)
		case "file":
			l.File, err = ParseBytes(value)
		case "threads":
			l.Threads, err = strconv.ParseUint(value, 10, 32)
		default:
			return Limits{}, fmt.Errorf("limits %q: unknown limit %q; the limits are memory, threads and file", s, key)
		}
		if err != nil {
			return Limits{}, fmt.Errorf("limits %q: %s: %w", s, key, err)
		}
	}
	if len(seen) != 3 {
		return Limits{}, fmt.Errorf("limits %q: give all of memory, threads and file", s)
	}
	return l, l.validate()
}

// units are the suffixes ParseBytes reads, largest first.
var units = []struct {
	suffix string
	size   uint64
}{{"TiB", tib}, {"GiB", gib}, {"MiB", mib}, {"KiB", kib}}

// ParseBytes reads a whole number of bytes with an optional binary suffix:
// 512MiB, 16GiB, 1TiB.
func ParseBytes(s string) (uint64, error) {
	mult := uint64(1)
	for _, u := range units {
		if n, ok := strings.CutSuffix(s, u.suffix); ok {
			s, mult = n, u.size
			break
		}
	}
	n, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%q is not a whole number of bytes, KiB, MiB, GiB or TiB", s)
	}
	if n > ^uint64(0)/mult {
		return 0, fmt.Errorf("%q is too large", s)
	}
	return n * mult, nil
}

// FormatBytes is n in the largest binary unit that holds it whole.
func FormatBytes(n uint64) string {
	for _, u := range units {
		if n >= u.size && n%u.size == 0 {
			return strconv.FormatUint(n/u.size, 10) + u.suffix
		}
	}
	return strconv.FormatUint(n, 10) + " bytes"
}

// limitsFor is what a call of method fqcn, declared at size, may use under
// the approval of digest: the numbers that approval recorded for the method,
// or else its size's own.
func limitsFor(approvals []Approval, program, digest, fqcn string, size collection.Size) (Limits, error) {
	for _, a := range approvals {
		if a.Program == program && a.Digest == digest {
			if l, ok := a.Limits[fqcn]; ok {
				if l.Size != collection.SizeExtraLarge {
					return LimitsOf(l.Size)
				}
				return l, nil
			}
		}
	}
	l, err := LimitsOf(size)
	if err != nil {
		return Limits{}, fmt.Errorf("method %q is declared XL and its approval sets no limits: approve it again with --limits %s=memory=<bytes>,threads=<count>,file=<bytes>", fqcn, fqcn)
	}
	return l, nil
}

// reachedLimit names the limit a failed program most likely ran into, from how
// it ended, its own last words and peak (the most memory it held), or is
// empty. A program ran past its largest file when a SIGXFSZ ended it (Go
// ignores the signal, and its write fails instead). The thread and memory
// cases read the Go runtime's and the C library's words; since a program out
// of memory does not always say so, one that crashed holding three quarters
// of its limit or more is taken to have reached it, and any other crash is
// named with the limits it ran under, since it may be either. A program's
// words are its own, so this is only ever a hint beside its error.
func reachedLimit(stderr, ended string, l Limits, peak uint64) string {
	said := strings.ToLower(stderr)
	crashed := strings.Contains(ended, "signal:") || strings.Contains(said, "fatal error") || strings.Contains(said, "sigsegv") || strings.Contains(said, "sigabrt")
	switch {
	case l.Memory == 0:
		return ""
	case strings.Contains(ended, "file size limit exceeded"):
		return fmt.Sprintf("; it wrote a file past its limit of %s (size %s)", FormatBytes(l.File), l.Size)
	case strings.Contains(said, "failed to create new os thread"), strings.Contains(said, "pthread_create failed"):
		return fmt.Sprintf("; it could start no more threads at its limit of %d (size %s)", l.Threads, l.Size)
	case strings.Contains(said, "runtime: out of memory"), crashed && peak >= l.Memory/4*3:
		return fmt.Sprintf("; it most likely ran out of memory at its limit of %s a process (size %s)", FormatBytes(l.Memory), l.Size)
	case crashed:
		return fmt.Sprintf("; it crashed while held to %s, and a program can crash this way at one of those limits", l)
	}
	return ""
}
