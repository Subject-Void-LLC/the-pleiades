// Tests of the repeats command: a test this run tolerated fails once main's
// recent runs tolerated it often enough, a run that cannot be read is named
// and not counted, and a run that tolerated nothing reads no history.
package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Subject-Void-LLC/the-pleiades/tools/internal/flakegate"
)

// writeRecord writes a testgate record with failures to dir/name.
func writeRecord(t *testing.T, dir, name string, failures ...flakegate.RunFailure) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := flakegate.WriteRun(filepath.Join(dir, name), flakegate.Run{Verdict: flakegate.VerdictPass, Failures: failures}); err != nil {
		t.Fatal(err)
	}
}

// contention is a failure tolerated as contention.
func contention(pkg, test string) flakegate.RunFailure {
	return flakegate.RunFailure{Package: pkg, Test: test, Kind: "test", Outcome: flakegate.OutcomeContention}
}

// recordZip is an artifact archive holding one record with failures.
func recordZip(t *testing.T, failures ...flakegate.RunFailure) string {
	t.Helper()
	dir := t.TempDir()
	writeRecord(t, dir, "r.json", failures...)
	data, err := os.ReadFile(filepath.Join(dir, "r.json"))
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	w, err := zw.Create("fast.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// history is a GitHub whose recent CI runs are the given ones, alternately
// pushes and pull requests, each holding one record artifact with its
// failures; a nil entry is a run with no record artifact, and a run of a
// schedule and of a dispatch, which keep none, are listed too.
func history(t *testing.T, runs map[int64][]flakegate.RunFailure) fakeGitHub {
	t.Helper()
	const r = "repos/" + repo + "/actions/"
	gh := fakeGitHub{}
	var list []string
	for id, failures := range runs {
		event := "push"
		if id%2 == 0 {
			event = "pull_request"
		}
		list = append(list, fmt.Sprintf(`{"id":%d,"event":%q}`, id, event))
		if failures == nil {
			gh[fmt.Sprintf(r+"runs/%d/artifacts?per_page=100", id)] = `{"artifacts":[{"id":1,"name":"coverage-fast"}]}`
			continue
		}
		gh[fmt.Sprintf(r+"runs/%d/artifacts?per_page=100", id)] = fmt.Sprintf(`{"artifacts":[{"id":%d,"name":"testgate-record-fast"},{"id":%d,"name":"testgate-record-old","expired":true}]}`, id*10, id*10+1)
		gh[fmt.Sprintf(r+"artifacts/%d/zip", id*10)] = recordZip(t, failures...)
	}
	list = append(list, `{"id":500,"event":"schedule"}`, `{"id":501,"event":"workflow_dispatch"}`)
	gh[r+"workflows/ci.yml/runs?status=completed&per_page=30"] = `{"workflow_runs":[` + strings.Join(list, ",") + `]}`
	return gh
}

// repeats runs the command over a this-run directory with failures.
func repeats(t *testing.T, gh github, failures ...flakegate.RunFailure) (string, error) {
	t.Helper()
	dir := t.TempDir()
	writeRecord(t, filepath.Join(dir, "testgate-record-containers-1"), "containers.json", failures...)
	summary := filepath.Join(t.TempDir(), "summary.md")
	t.Setenv("GITHUB_STEP_SUMMARY", summary)
	var out, errOut bytes.Buffer
	err := runRepeats([]string{"-this", dir, "-current", "99"}, &out, &errOut, gh)
	written, rerr := os.ReadFile(summary)
	if rerr != nil {
		t.Fatalf("no summary written: %v", rerr)
	}
	if string(written) != out.String() {
		t.Errorf("the summary differs from what was printed:\n%s\n%s", written, out.String())
	}
	return out.String(), err
}

func TestRepeatsFailsATestToleratedForTheThirdTime(t *testing.T) {
	flaky := contention("example.com/p", "TestRace/sub")
	gh := history(t, map[int64][]flakegate.RunFailure{
		1: {contention("example.com/p", "TestRace")},
		2: {flaky},
		3: {},
		// This run itself, as main's own run sees it: never counted twice.
		99: {flaky},
	})
	out, err := repeats(t, gh, flaky, contention("example.com/q", "TestOnce"))
	if err == nil || !strings.Contains(err.Error(), "example.com/p.TestRace") || strings.Contains(err.Error(), "TestOnce") {
		t.Fatalf("want a failure naming only example.com/p.TestRace, got %v", err)
	}
	for _, want := range []string{"| `example.com/p.TestRace` | 2 | **fails", "| `example.com/q.TestOnce` | 0 | tolerated |", "3 earlier CI run(s)"} {
		if !strings.Contains(out, want) {
			t.Errorf("summary lacks %q:\n%s", want, out)
		}
	}
}

func TestRepeatsWarnsOneRunBeforeTheLimit(t *testing.T) {
	flaky := contention("example.com/p", "TestRace")
	gh := history(t, map[int64][]flakegate.RunFailure{1: {flaky}, 2: {}})
	out, err := repeats(t, gh, flaky)
	if err != nil {
		t.Fatalf("a second time is tolerated: %v", err)
	}
	if !strings.Contains(out, "one more and it fails") {
		t.Errorf("no warning in:\n%s", out)
	}
}

func TestRepeatsNamesARunItCouldNotReadAndDoesNotCountIt(t *testing.T) {
	flaky := contention("example.com/p", "TestRace")
	gh := history(t, map[int64][]flakegate.RunFailure{1: {flaky}, 2: nil, 3: nil})
	out, err := repeats(t, gh, flaky)
	if err != nil {
		t.Fatalf("runs with no record must not count: %v", err)
	}
	if !strings.Contains(out, "no testgate record kept") || !strings.Contains(out, "1 earlier CI run(s)") {
		t.Errorf("unread runs not named:\n%s", out)
	}
}

func TestRepeatsFailsWhenTheHistoryCannotBeRead(t *testing.T) {
	flaky := contention("example.com/p", "TestRace")
	if _, err := repeats(t, fakeGitHub{}, flaky); err == nil || !strings.Contains(err.Error(), "the list of runs") {
		t.Fatalf("an unreadable list of runs must fail, not forgive: %v", err)
	}
	// A record artifact that exists and cannot be read fails too.
	gh := history(t, map[int64][]flakegate.RunFailure{1: {flaky}})
	gh["repos/"+repo+"/actions/artifacts/10/zip"] = "not a zip"
	if _, err := repeats(t, gh, flaky); err == nil || !strings.Contains(err.Error(), "run 1") {
		t.Fatalf("a damaged archive must fail, not forgive: %v", err)
	}
}

func TestRepeatsNamesARecordOfAnotherSchema(t *testing.T) {
	flaky := contention("example.com/p", "TestRace")
	gh := history(t, map[int64][]flakegate.RunFailure{1: {flaky}, 2: {flaky}})
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	w, err := zw.Create("fast.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(`{"schema":2,"kind":"testgate"}`)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	gh["repos/"+repo+"/actions/artifacts/20/zip"] = b.String()
	out, err := repeats(t, gh, flaky)
	if err != nil {
		t.Fatalf("a record of another schema is named, not counted or failed: %v", err)
	}
	if !strings.Contains(out, "run 2: testgate-record-fast: fast.json is a record of schema 2") {
		t.Errorf("the schema gap is not named:\n%s", out)
	}
}

func TestRepeatsFailsWithNoRecordForThisRun(t *testing.T) {
	t.Setenv("GITHUB_STEP_SUMMARY", "")
	var out, errOut bytes.Buffer
	err := runRepeats([]string{"-this", t.TempDir()}, &out, &errOut, fakeGitHub{})
	if err == nil || !strings.Contains(err.Error(), "no testgate record") {
		t.Fatalf("an empty directory read as a clean run: %v", err)
	}
}

func TestRepeatsRefusesMoreArtifactsThanOnePage(t *testing.T) {
	flaky := contention("example.com/p", "TestRace")
	gh := history(t, map[int64][]flakegate.RunFailure{1: {flaky}})
	gh["repos/"+repo+"/actions/runs/1/artifacts?per_page=100"] = `{"total_count":101,"artifacts":[]}`
	if _, err := repeats(t, gh, flaky); err == nil || !strings.Contains(err.Error(), "more than one page") {
		t.Fatalf("a second page of artifacts was ignored: %v", err)
	}
}

func TestRepeatsReadsNoHistoryWhenNothingWasTolerated(t *testing.T) {
	failed := flakegate.RunFailure{Package: "example.com/p", Test: "TestReal", Kind: "test", Outcome: flakegate.OutcomeFailed}
	// An empty GitHub errs on every call, and the command must make none.
	out, err := repeats(t, fakeGitHub{}, failed)
	if err != nil || !strings.Contains(out, "No failure was tolerated") || strings.Contains(out, "list of runs") {
		t.Fatalf("got %v:\n%s", err, out)
	}
}

func TestRepeatsRefusesAFileThatIsNoTestgateRecord(t *testing.T) {
	t.Setenv("GITHUB_STEP_SUMMARY", "")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x.json"), []byte(`{"kind":"other"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if err := runRepeats([]string{"-this", dir}, &out, &errOut, fakeGitHub{}); err == nil {
		t.Fatal("a file of another kind was read as a record")
	}
}

func TestRepeatsRefusesBadFlags(t *testing.T) {
	for _, args := range [][]string{{}, {"-this", "d", "-limit", "1"}, {"-this", "d", "-window", "0"}, {"-this", "d", "-window", "101"}, {"-this", "d", "extra"}} {
		var out, errOut bytes.Buffer
		if code := run(append([]string{"repeats"}, args...), &out, &errOut, fakeGitHub{}); code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
	}
}

func TestAddFromArchiveBoundsARecord(t *testing.T) {
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	w, err := zw.Create("big.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(bytes.Repeat([]byte(" "), maxRecordBytes+1)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := addFromArchive(map[string]bool{}, b.Bytes()); err == nil || !strings.Contains(err.Error(), "over") {
		t.Fatalf("want the bound to refuse it, got %v", err)
	}
	if err := addFromArchive(map[string]bool{}, []byte("not a zip")); err == nil {
		t.Fatal("a damaged archive was read")
	}
}

func TestRepeatsSaysWhenTheSummaryCannotBeWritten(t *testing.T) {
	dir := t.TempDir()
	writeRecord(t, dir, "fast.json")
	t.Setenv("GITHUB_STEP_SUMMARY", t.TempDir())
	var out, errOut bytes.Buffer
	if err := runRepeats([]string{"-this", dir}, &out, &errOut, fakeGitHub{}); err != nil {
		t.Fatalf("an unwritable summary must not change the verdict: %v", err)
	}
	if !strings.Contains(errOut.String(), "could not write the job summary") {
		t.Errorf("not said: %q", errOut.String())
	}
}

func TestRepeatsRefusesAMissingDirectory(t *testing.T) {
	var out, errOut bytes.Buffer
	if err := runRepeats([]string{"-this", filepath.Join(t.TempDir(), "none")}, &out, &errOut, fakeGitHub{}); err == nil {
		t.Fatal("a missing directory was read")
	}
}
