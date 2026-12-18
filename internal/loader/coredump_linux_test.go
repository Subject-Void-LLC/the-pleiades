//go:build linux

// Package loader: a program cannot dump its memory, and is the first process
// the kernel ends when memory runs out.
package loader

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// selfReport is a program body that reads its own core dump filter, core size
// limits and OOM score from /proc and returns them as facts. It reads through
// the shell's own process, so what it reports is what the program itself was
// given, not the launcher before it executed the program.
const selfReport = `read -r filter < /proc/$$/coredump_filter
read -r oom < /proc/$$/oom_score_adj
core=missing
while read -r a b c d soft hard rest; do
	if [ "$a $b $c $d" = "Max core file size" ]; then core="$soft $hard"; fi
done < /proc/$$/limits
raise=refused; (ulimit -c 2) 2>/dev/null && raise=raised
lower=refused; (echo 0 > /proc/$$/oom_score_adj) 2>/dev/null && lower=lowered
dump=refused; (echo 33 > /proc/$$/coredump_filter) 2>/dev/null && dump=changed
printf '{"facts":{"filter":"%s","oom":"%s","core":"%s","raise":"%s","lower":"%s","dump":"%s"}}' "$filter" "$oom" "$core" "$raise" "$lower" "$dump" >&3`

// TestLaunch_TheProgramCannotDumpAndGoesFirst runs a program through the real
// loader, supervisor and launcher, confined, and holds it to an empty core dump
// filter, a hard core size limit of 1 and an OOM score of 1000, none of which it
// can change back. Before this, a
// crash could hand the program's memory, a device's credential with it, to the
// system's crash handler, and running out of memory could end its supervisor.
func TestLaunch_TheProgramCannotDumpAndGoesFirst(t *testing.T) {
	makeDumpable(t)
	dir := programDir(t)
	oneMethodProgram(t, dir, "loadertest.self.report", false, selfReport)
	opts := testOptions()
	// Granted so the program can read its own /proc entries and report them;
	// a real call has no such grant.
	opts.ReadPaths = []string{"/proc"}
	d := loadOne(t, dir, "loadertest.self.report", opts)

	rc := newRecordingContext()
	if _, err := d.Invoke(t.Context(), rc, newSSHDevice(), map[string]any{}); err != nil {
		t.Fatalf("invoke: %v", err)
	}
	want := map[string]string{
		// coredump_filter is printed in hexadecimal.
		"filter": "00000000",
		"core":   "1 1",
		"oom":    "1000",
		"raise":  "refused",
		"lower":  "refused",
		"dump":   "refused",
	}
	for key, value := range want {
		if got := rc.stats[key]; got != value {
			t.Errorf("%s = %v, want %q", key, got, value)
		}
	}
}

// TestKeepFromCoreAndFirstToGo_RefusesWhatItCannotSet holds the launcher to
// stopping the call when one of its /proc entries cannot be written, naming the
// likely cause, and to going on when the kernel has no core dumps at all. It
// points the launcher at files of its own and leaves this process's limits be.
func TestKeepFromCoreAndFirstToGo_RefusesWhatItCannotSet(t *testing.T) {
	var limits []unix.Rlimit
	setCoreLimit = func(l *unix.Rlimit) error { limits = append(limits, *l); return nil }
	t.Cleanup(func() {
		setCoreLimit = func(l *unix.Rlimit) error { return unix.Setrlimit(unix.RLIMIT_CORE, l) }
		procSelf = "/proc/self/"
	})
	fake := func(t *testing.T, readOnly ...string) {
		dir := t.TempDir()
		for _, name := range []string{"oom_score_adj", "coredump_filter"} {
			mode := os.FileMode(0o600)
			if slices.Contains(readOnly, name) {
				mode = 0o400
			}
			if err := os.WriteFile(filepath.Join(dir, name), nil, mode); err != nil {
				t.Fatal(err)
			}
		}
		procSelf = dir + "/"
	}
	if os.Geteuid() == 0 {
		t.Skip("root writes a read-only file")
	}

	fake(t, "oom_score_adj")
	if err := keepFromCoreAndFirstToGo(); err == nil || !strings.Contains(err.Error(), "first to end") || !strings.Contains(err.Error(), "readable by the user") {
		t.Errorf("an OOM score it could not set: %v", err)
	}
	fake(t, "coredump_filter")
	if err := keepFromCoreAndFirstToGo(); err == nil || !strings.Contains(err.Error(), "core dump") {
		t.Errorf("a dump filter it could not set: %v", err)
	}
	if len(limits) != 0 {
		t.Errorf("the core limit was set after a refusal: %v", limits)
	}

	// No coredump_filter at all: a kernel without core dumps.
	fake(t)
	if err := os.Remove(procSelf + "coredump_filter"); err != nil {
		t.Fatal(err)
	}
	if err := keepFromCoreAndFirstToGo(); err != nil {
		t.Errorf("a kernel without core dumps was refused: %v", err)
	}
	if len(limits) != 1 || limits[0] != (unix.Rlimit{Cur: 1, Max: 1}) {
		t.Errorf("core limit set to %v, want one call with 1 and 1", limits)
	}
	if got, _ := os.ReadFile(procSelf + "oom_score_adj"); string(got) != "1000" {
		t.Errorf("oom_score_adj = %q, want 1000", got)
	}

	setCoreLimit = func(*unix.Rlimit) error { return unix.EPERM }
	fake(t)
	if err := keepFromCoreAndFirstToGo(); err == nil || !strings.Contains(err.Error(), "core dumps") {
		t.Errorf("a core limit it could not set: %v", err)
	}
}
