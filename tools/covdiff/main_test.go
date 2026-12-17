// Tests for covdiff against a real git repository holding a real module,
// whose tests really run.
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
	if code := realMain(dir, []string{"-base", "main", "-json", "example.com/cov/p"}, &stdout, &stderr); code != 0 {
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
	if code := realMain(dir, []string{"-base", "main", "-fail", "example.com/cov/p"}, &stdout, &stderr); code != 1 {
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
	if code := realMain(dir, []string{"-base", "main", "-fail", "example.com/cov/p"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s%s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "every line the branch adds") {
		t.Errorf("report %q", stdout.String())
	}
}

// TestCovdiff_ATestThatFailsNamesNoLine: lines are named only from a passing
// run, since a failing one's counts say nothing.
func TestCovdiff_ATestThatFailsNamesNoLine(t *testing.T) {
	dir := scratchModule(t)
	write(t, dir, "p/p.go", "// Package p is a fixture.\npackage p\n\n// Tested is run by the test.\nfunc Tested() int {\n\treturn 5\n}\n")
	var stdout, stderr bytes.Buffer
	if code := realMain(dir, []string{"-base", "main", "example.com/cov/p"}, &stdout, &stderr); code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "the tests failed") {
		t.Errorf("stderr %q does not say the tests failed", stderr.String())
	}
}

// TestCovdiff_RefusesWhatItCannotRun: no package is a usage error, and a base
// that is not a ref is an error.
func TestCovdiff_RefusesWhatItCannotRun(t *testing.T) {
	dir := scratchModule(t)
	var stdout, stderr bytes.Buffer
	if code := realMain(dir, nil, &stdout, &stderr); code != 2 {
		t.Errorf("no package: exit %d, want 2", code)
	}
	if code := realMain(dir, []string{"-nosuchflag"}, &stdout, &stderr); code != 2 {
		t.Errorf("unknown flag: exit %d, want 2", code)
	}
	if code := realMain(dir, []string{"-base", "no-such-ref", "example.com/cov/p"}, &stdout, &stderr); code != 1 {
		t.Errorf("unknown base: exit %d, want 1", code)
	}
}
