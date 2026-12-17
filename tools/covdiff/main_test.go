// Tests for covdiff against a real git repository holding a real module,
// whose tests really run to write the profile covdiff reads.
package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// scratchModule is a module in a fresh git repository on branch topic, cut
// from main, with package p whose one function its test runs.
func scratchModule(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, "go.mod", "module example.com/cov\n\ngo 1.22\n")
	write(t, dir, "p/p.go", "// Package p is a fixture.\npackage p\n\n// Tested is run by the test.\nfunc Tested() int {\n\treturn 1\n}\n")
	write(t, dir, "p/p_test.go", "package p\n\nimport \"testing\"\n\nfunc TestTested(t *testing.T) {\n\tif Tested() != 1 {\n\t\tt.Fatal(\"no\")\n\t}\n}\n")
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"add", "."},
		{"-c", "user.name=cov", "-c", "user.email=cov@example.com", "commit", "-q", "-m", "base"},
		{"checkout", "-q", "-b", "topic"},
	} {
		git(t, dir, args...)
	}
	return dir
}

// write creates name under dir holding body.
func write(t *testing.T, dir, name, body string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// profile runs the scratch module's tests as testgate -full -coverprofile
// does (the integration tag, the race detector's atomic counts) and returns the
// profile's path.
func profile(t *testing.T, dir string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "cover.out")
	cmd := exec.Command("go", "test", "-tags", "integration", "-count=1", "-covermode=atomic", "-coverprofile="+out, "./...")
	cmd.Dir = dir
	got, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go test: %v\n%s", err, got)
	}
	return out
}

// git runs git in dir, failing t on an error.
func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

// TestCovdiff_NamesTheAddedLinesNoTestRuns adds an untested function to a
// tracked file and an untracked file with another, and requires both named,
// and the tested function's lines not.
func TestCovdiff_NamesTheAddedLinesNoTestRuns(t *testing.T) {
	dir := scratchModule(t)
	write(t, dir, "p/p.go", "// Package p is a fixture.\npackage p\n\n// Tested is run by the test.\nfunc Tested() int {\n\treturn 1\n}\n\n// Untested is not.\nfunc Untested() int {\n\treturn 2\n}\n")
	write(t, dir, "p/new.go", "package p\n\n// Fresh is new and untested.\nfunc Fresh() int {\n\treturn 3\n}\n")

	var stdout, stderr bytes.Buffer
	prof := profile(t, dir)
	if code := realMain(dir, []string{"-base", "main", "-json", prof}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	var rep report
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
		t.Fatalf("%v: %s", err, stdout.String())
	}
	// A block starts at its first statement, so a func line is not named.
	want := []string{"p/new.go:5-6", "p/p.go:11-12"}
	var got []string
	for _, s := range rep.Unreached {
		got = append(got, s.String())
	}
	if strings.Join(got, " ") != strings.Join(want, " ") || rep.Lines != 4 {
		t.Errorf("unreached %v (%d lines), want %v (4 lines)", got, rep.Lines, want)
	}

	stdout.Reset()
	if code := realMain(dir, []string{"-base", "main", "-fail", prof}, &stdout, &stderr); code != 1 {
		t.Errorf("-fail with unreached lines exited %d, want 1", code)
	}
	if !strings.Contains(stdout.String(), "p/p.go:11-12") {
		t.Errorf("text report %q does not name p/p.go:11-12", stdout.String())
	}
}

// TestCovdiff_SaysSoWhenEveryAddedLineRuns: a tested addition names nothing.
func TestCovdiff_SaysSoWhenEveryAddedLineRuns(t *testing.T) {
	dir := scratchModule(t)
	write(t, dir, "p/p.go", "// Package p is a fixture.\npackage p\n\n// Tested is run by the test.\nfunc Tested() int {\n\tx := 1\n\treturn x\n}\n")
	var stdout, stderr bytes.Buffer
	if code := realMain(dir, []string{"-base", "main", "-fail", profile(t, dir)}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s%s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "no line the branch adds") {
		t.Errorf("report %q", stdout.String())
	}
}

// TestCovdiff_IgnoresAnUntrackedFileThatIsNotRegular: a link to something
// that is not a regular file is not read, so a pipe cannot hang the run.
func TestCovdiff_IgnoresAnUntrackedFileThatIsNotRegular(t *testing.T) {
	dir := scratchModule(t)
	prof := profile(t, dir)
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, "p", "dir.go")); err != nil {
		t.Skipf("this machine cannot make a link: %v", err)
	}
	var stdout, stderr bytes.Buffer
	if code := realMain(dir, []string{"-base", "main", prof}, &stdout, &stderr); code != 0 {
		t.Errorf("exit %d: %s", code, stderr.String())
	}
}

// TestCovdiff_RefusesWhatItCannotRun: no package is a usage error, and a base
// that is not a ref is an error.
func TestCovdiff_RefusesWhatItCannotRun(t *testing.T) {
	dir := scratchModule(t)
	var stdout, stderr bytes.Buffer
	if code := realMain(dir, nil, &stdout, &stderr); code != 2 {
		t.Errorf("no profile: exit %d, want 2", code)
	}
	if code := realMain(dir, []string{"-base", "--exec=x", "p.out"}, &stdout, &stderr); code != 2 {
		t.Errorf("a base that reads as an option: exit %d, want 2", code)
	}
	if code := realMain(dir, []string{"-base", "main", filepath.Join(t.TempDir(), "none.out")}, &stdout, &stderr); code != 1 {
		t.Errorf("a missing profile: exit %d, want 1", code)
	}
	bad := filepath.Join(t.TempDir(), "bad.out")
	write(t, filepath.Dir(bad), "bad.out", "mode: set\nnot a block\n")
	if code := realMain(dir, []string{"-base", "main", bad}, &stdout, &stderr); code != 1 {
		t.Errorf("an unreadable profile: exit %d, want 1", code)
	}
	if code := realMain(dir, []string{"-nosuchflag"}, &stdout, &stderr); code != 2 {
		t.Errorf("unknown flag: exit %d, want 2", code)
	}
	if code := realMain(dir, []string{"-base", "no-such-ref", "p.out"}, &stdout, &stderr); code != 1 {
		t.Errorf("unknown base: exit %d, want 1", code)
	}
}
