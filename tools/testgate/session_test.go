// Tests of the -exec testgate gives go test, which starts each test binary as
// a child of its own so that each package has a testcontainers session, and
// so a reaper, of its own.
package main

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

// TestMain is this test binary acting as testgate does when go test runs a
// test binary through it, for TestEachPackageHasASessionOfItsOwn.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == execChild {
		os.Exit(runTestBinary(os.Args[2:]))
	}
	os.Exit(m.Run())
}

// TestEachPackageHasASessionOfItsOwn runs two packages under one go test,
// with this binary as -exec the way testgate passes itself, and requires each
// to be in a testcontainers session of its own. Run without -exec, as before,
// they share one: the control that makes the first answer mean something.
func TestEachPackageHasASessionOfItsOwn(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("testgate gives go test no -exec on Windows, which runs no container tests")
	}
	if testing.Short() {
		t.Skip("builds and runs two test packages")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	sessions := func(extra ...string) []string {
		args := append([]string{"test", "-count=1", "-p", "1", "-v"}, extra...)
		args = append(args, "./testdata/session/a", "./testdata/session/b")
		out, err := exec.Command("go", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		var ids []string
		for line := range strings.SplitSeq(string(out), "\n") {
			if id, ok := strings.CutPrefix(line, "SESSION "); ok {
				ids = append(ids, id)
			}
		}
		if len(ids) != 2 {
			t.Fatalf("go %s printed %d sessions, want 2:\n%s", strings.Join(args, " "), len(ids), out)
		}
		return ids
	}
	if ids := sessions(); ids[0] != ids[1] {
		t.Fatalf("without -exec the two packages are in sessions %s and %s; the test assumes go test gives them one", ids[0], ids[1])
	}
	if ids := sessions("-exec", "'"+self+"' "+execChild); ids[0] == ids[1] {
		t.Errorf("through -exec both packages are in session %s, want one each", ids[0])
	}
}

// TestRunTestBinary_PassesOnTheExitStatus holds the wrapper to the status go
// test must see: the binary's own, 128 plus a signal that ended it, and 2 for
// a binary it could not start or was not given.
func TestRunTestBinary_PassesOnTheExitStatus(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("not used on Windows")
	}
	for _, tc := range []struct {
		name string
		argv []string
		want int
	}{
		{"success", []string{"/bin/sh", "-c", "exit 0"}, 0},
		{"failure", []string{"/bin/sh", "-c", "exit 3"}, 3},
		{"killed", []string{"/bin/sh", "-c", "kill -TERM $$"}, 128 + 15},
		{"missing", []string{t.TempDir() + "/none"}, 2},
		{"nothing", nil, 2},
	} {
		if got := runTestBinary(tc.argv); got != tc.want {
			t.Errorf("%s: runTestBinary = %d, want %d", tc.name, got, tc.want)
		}
	}
}
