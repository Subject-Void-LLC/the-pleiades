// Runs .github/scripts/ci-alert.sh, the script that tells somebody a scheduled
// run failed, against a stand-in for gh that records what it is asked.
package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Subject-Void-LLC/the-pleiades/internal/testsupport"
	"github.com/Subject-Void-LLC/the-pleiades/internal/testsupport/need"
)

// TestCIAlert_OpensCommentsAndClosesOneIssue drives each outcome: the first
// failure opens an issue, a later one comments on it, a pass closes it, and a
// pass with nothing open does nothing. A job out of time, which GitHub calls
// canceled, is a failure, and a run whose jobs were all skipped says nothing.
// An issue a person opened under the same title is never touched.
func TestCIAlert_OpensCommentsAndClosesOneIssue(t *testing.T) {
	_, noJQ := exec.LookPath("jq")
	testsupport.Require(t, need.JQ, noJQ == nil && runtime.GOOS != "windows", "jq and a POSIX shell are not both here")
	const (
		ours   = `[{"number": 7, "title": "T", "author": {"is_bot": true}}]`
		theirs = `[{"number": 8, "title": "T", "author": {"is_bot": false}}]`
		fail   = `{"nightly": {"result": "failure"}, "vulns": {"result": "success"}, "ci": {"result": "skipped"}}`
		pass   = `{"nightly": {"result": "success"}, "vulns": {"result": "success"}, "ci": {"result": "skipped"}}`
		cancel = `{"nightly": {"result": "cancelled"}, "vulns": {"result": "success"}}`
		skip   = `{"nightly": {"result": "skipped"}, "vulns": {"result": "skipped"}}`
	)
	for name, tc := range map[string]struct{ needs, open, want string }{
		"a first failure":                  {fail, "[]", "issue create"},
		"a repeated failure":               {fail, ours, "issue comment 7"},
		"a failure beside someone's issue": {fail, theirs, "issue create"},
		"a pass":                           {pass, ours, "issue close 7"},
		"a pass beside someone's issue":    {pass, theirs, ""},
		"a pass with nothing open":         {pass, "[]", ""},
		"a job out of time":                {cancel, "[]", "issue create"},
		"a job out of time again":          {cancel, ours, "issue comment 7"},
		"a run that tested nothing":        {skip, ours, ""},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			gh := "#!/bin/sh\nif [ \"$2\" = list ]; then echo \"$OPEN\"; else echo \"$@\" >> \"$CALLS\"; fi\n"
			if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(gh), 0o700); err != nil { // #nosec G306 -- a test's own stand-in program
				t.Fatal(err)
			}
			calls := filepath.Join(dir, "calls")
			cmd := exec.Command("bash", filepath.Join("..", "..", ".github", "scripts", "ci-alert.sh"))
			cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"),
				"NEEDS="+tc.needs, "OPEN="+tc.open, "CALLS="+calls, "TITLE=T", "REPO=o/r", "RUN_URL=https://example.com/run/1")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			got, _ := os.ReadFile(calls)
			if tc.want == "" {
				if len(got) != 0 {
					t.Fatalf("gh was asked to %s, want nothing", got)
				}
				return
			}
			if !strings.HasPrefix(string(got), tc.want) || !strings.Contains(string(got), "https://example.com/run/1") {
				t.Fatalf("gh was asked to %q, want %q with the run's address", got, tc.want)
			}
			if (tc.needs == fail || tc.needs == cancel) && (!strings.Contains(string(got), "- nightly") || strings.Contains(string(got), "- vulns")) {
				t.Errorf("the issue names the wrong jobs:\n%s", got)
			}
		})
	}
}
