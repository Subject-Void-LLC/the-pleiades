//go:build linux

// Package loader: tests that a real program is held to its size.
package loader

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Subject-Void-LLC/the-pleiades/internal/testsupport"
	"github.com/Subject-Void-LLC/the-pleiades/pkg/collection"
	"golang.org/x/sys/unix"
)

// growWith calls loadertest.goprog.grow with params and returns its stats
// and error.
func growWith(t *testing.T, d collection.Descriptor, params map[string]any) (map[string]any, error) {
	t.Helper()
	rc := newRecordingContext()
	_, err := d.Invoke(t.Context(), rc, newSSHDevice(), params)
	return rc.stats, err
}

// TestLimits_AProgramIsHeldToItsSize runs the real program through the real
// loader, supervisor and launcher, confined, at the size its method declares
// (M) and then at S after its build is approved again at S, and holds it to
// each: the kernel's limits as the program sees them, its GOMAXPROCS, the
// memory its limit does not count refused, and each limit reached.
func TestLimits_AProgramIsHeldToItsSize(t *testing.T) {
	requireConfinement(t)
	dir := installExtprog(t)
	opts := testOptions()
	opts.ReadPaths = []string{"/proc"} // so the program can read its own limits
	d := loadOne(t, dir, "loadertest.goprog.grow", opts)
	counted := userNamespaces() == nil
	// Recorded in the skip ledger, so a machine that cannot count threads
	// says it ran none of what counts them.
	t.Run("threads are counted", func(t *testing.T) {
		testsupport.Require(t, "userns", counted, fmt.Sprint(userNamespaces()))
	})

	want := func(t *testing.T, stats map[string]any, l Limits) {
		t.Helper()
		check := map[string]any{
			"Max data size":                  itoa(l.Memory) + " " + itoa(l.Memory),
			"Max file size":                  itoa(l.File) + " " + itoa(l.File),
			"gomaxprocs_env":                 itoa(l.GOMAXPROCS()),
			"memfd_create":                   "function not implemented",
			"shmget":                         "operation not permitted",
			"mmap_shared_anonymous":          "operation not permitted",
			"mmap_private_anonymous":         "ok",
			"mmap_shared_validate_anonymous": "operation not permitted",
			"mmap_growsdown_512mib":          "operation not permitted",
			"memfd_secret":                   "function not implemented",
			"msgget":                         "operation not permitted",
			"raise_data":                     "operation not permitted",
			"cap_sys_resource":               "none",
		}
		if counted {
			check["Max processes"] = itoa(l.Threads) + " " + itoa(l.Threads)
		}
		for key, value := range check {
			if got := stats[key]; got != value {
				t.Errorf("%s = %v, want %v", key, got, value)
			}
		}
		if got := fmt.Sprint(stats["gomaxprocs"]); got != itoa(l.GOMAXPROCS()) {
			t.Errorf("runtime.GOMAXPROCS = %s, want %d", got, l.GOMAXPROCS())
		}
	}

	medium := sizeLimits[collection.SizeMedium]
	stats, err := growWith(t, d, map[string]any{"memory_mib": 400, "threads": 40, "file_mib": 80})
	if err != nil {
		t.Fatalf("at M, 400 MiB, 40 threads and an 80 MiB file: %v", err)
	}
	want(t, stats, medium)
	if stats["file"] != "ok" {
		t.Errorf("an 80 MiB file at M = %v, want ok", stats["file"])
	}

	approveAt(t, dir, "extprog", map[string]Limits{"loadertest.goprog.grow": {Size: collection.SizeSmall}})
	small := sizeLimits[collection.SizeSmall]
	stats, err = growWith(t, d, nil)
	if err != nil {
		t.Fatalf("at S: %v", err)
	}
	want(t, stats, small)

	stats, err = growWith(t, d, map[string]any{"file_mib": 80})
	if err != nil {
		t.Fatalf("an 80 MiB file at S: %v", err)
	}
	if file, _ := stats["file"].(string); !strings.HasSuffix(file, "file too large") {
		t.Errorf("an 80 MiB file at S = %v, want it refused as too large", stats["file"])
	}
	// Go does not always say it ran out, and its peak varies with where the
	// collector was, so the error names the memory limit either as the likely
	// cause or among the limits it crashed under.
	if _, err := growWith(t, d, map[string]any{"memory_mib": 400}); err == nil || !strings.Contains(err.Error(), "256MiB a process") {
		t.Errorf("400 MiB at S = %v, want the call to fail naming its memory limit", err)
	}
	if counted {
		if _, err := growWith(t, d, map[string]any{"threads": 40}); err == nil || !strings.Contains(err.Error(), "no more threads at its limit of 32 (size S)") {
			t.Errorf("40 threads at S = %v, want the call to fail naming its thread limit", err)
		}
	}
}

// approveAt approves the build of program in dir again with limits.
func approveAt(t *testing.T, dir, program string, limits map[string]Limits) {
	t.Helper()
	digest, err := ProgramDigest(dir, program)
	if err != nil {
		t.Fatal(err)
	}
	if err := Approve(dir, Approval{Program: program, Digest: digest, ApprovedBy: "loader-test", ApprovedAt: time.Now().UTC().Format(time.RFC3339), Limits: limits}); err != nil {
		t.Fatal(err)
	}
}

// itoa is n in decimal.
func itoa(n uint64) string { return strconv.FormatUint(n, 10) }

// TestStartCounted_LeavesTheSupervisorNotDumpable starts a process the way the
// supervisor starts a launcher whose threads are counted, from a process that
// is not dumpable, and holds it to being not dumpable again afterwards, whether
// the start worked or failed.
func TestStartCounted_LeavesTheSupervisorNotDumpable(t *testing.T) {
	testsupport.Require(t, "userns", userNamespaces() == nil, fmt.Sprint(userNamespaces()))
	makeDumpable(t) // restores this process when the test ends
	for _, path := range []string{"/proc/self/exe", "/nonexistent"} {
		if err := protectProcess(); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(path)
		cmd.Args = []string{userNSProbeName}
		err := startCounted(cmd)
		if err == nil {
			_ = cmd.Wait()
		}
		if (err == nil) != (path == "/proc/self/exe") {
			t.Errorf("startCounted(%s) = %v", path, err)
		}
		if d, _ := unix.PrctlRetInt(unix.PR_GET_DUMPABLE, 0, 0, 0, 0); d != 0 {
			t.Errorf("after starting %s this process is dumpable (%d)", path, d)
		}
	}
}

// TestLoad_WarnsWhenThreadsCannotBeCounted holds Load to saying, once, that a
// program's threads are not limited on a machine that cannot count them.
func TestLoad_WarnsWhenThreadsCannotBeCounted(t *testing.T) {
	requireConfinement(t)
	saved := userNamespaces
	userNamespaces = func() error { return errors.New("no user namespaces here") }
	t.Cleanup(func() { userNamespaces = saved })
	dir := installExtprog(t)
	t.Cleanup(collection.SnapshotForTest())
	set, err := Load(t.Context(), dir, testOptions())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(set.Warnings(), func(w string) bool {
		return strings.Contains(w, "threads and processes are not limited") && strings.Contains(w, "no user namespaces here")
	}) {
		t.Errorf("warnings %q do not say threads are not limited", set.Warnings())
	}
}

// dropAsRoot is the variable that makes this test binary, re-run, the root of
// a user namespace that drops CAP_SYS_RESOURCE and executes cat on its status.
const dropAsRoot = "PLEIADES_TEST_DROP_AS_ROOT"

// TestDropResourceCapability_AsRootTheProgramCannotRaiseALimit runs
// dropResourceCapability as root, in a user namespace of its own where root
// holds every capability, and then executes a program the way the launcher
// does, which for root grants what the bounding set allows: the program must
// hold CAP_SYS_RESOURCE in no set, the bounding set included.
func TestDropResourceCapability_AsRootTheProgramCannotRaiseALimit(t *testing.T) {
	if mode := os.Getenv(dropAsRoot); mode != "" {
		if mode == "drop" {
			if err := dropResourceCapability(); err != nil {
				fmt.Println("drop:", err)
				os.Exit(2)
			}
		}
		err := syscall.Exec("/bin/cat", []string{"cat", "/proc/self/status"}, nil)
		fmt.Println("exec:", err)
		os.Exit(2)
	}
	testsupport.Require(t, "userns", userNamespaces() == nil, fmt.Sprint(userNamespaces()))
	makeDumpable(t)
	run := func(env string) string {
		cmd := exec.Command(os.Args[0], "-test.run=^TestDropResourceCapability_AsRootTheProgramCannotRaiseALimit$")
		cmd.Env = append(os.Environ(), env)
		cmd.SysProcAttr = &syscall.SysProcAttr{
			Cloneflags:  syscall.CLONE_NEWUSER,
			UidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getuid(), Size: 1}},
			GidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getgid(), Size: 1}},
		}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return string(out)
	}
	holding := func(status string) []string {
		var sets []string
		for line := range strings.SplitSeq(status, "\n") {
			name, value, ok := strings.Cut(line, ":")
			if !ok || !strings.HasPrefix(name, "Cap") {
				continue
			}
			if bits, err := strconv.ParseUint(strings.TrimSpace(value), 16, 64); err == nil && bits&(1<<unix.CAP_SYS_RESOURCE) != 0 {
				sets = append(sets, name)
			}
		}
		return sets
	}
	// Without the drop, root's program holds it: what makes the test mean
	// something on this kernel.
	if got := holding(run(dropAsRoot + "=keep")); len(got) == 0 {
		t.Skip("cat run as root here holds no CAP_SYS_RESOURCE even without the drop")
	}
	if got := holding(run(dropAsRoot + "=drop")); len(got) != 0 {
		t.Errorf("after the drop, the program holds CAP_SYS_RESOURCE in %v", got)
	}
}
