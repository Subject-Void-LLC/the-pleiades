// The repeats command: a failure tolerated as contention is forgiven once,
// not forever. It reads the testgate records this workflow run's test jobs
// wrote, and for each test this run tolerated it counts the recent CI runs,
// on main and on every pull request, that tolerated the same test. A test
// tolerated in -limit runs or more, this one included, fails the command: a
// real concurrency bug passes when re-run alone exactly as contention does,
// and its repeating is the only thing that tells the two apart. Pull
// requests count because a race usually shows on branches that never
// touched the test (FAILURE_PATTERNS 843).
package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/Subject-Void-LLC/the-pleiades/tools/internal/flakegate"
)

// recordArtifactPrefix starts the name of every artifact a CI test job keeps
// its testgate record in (ci.yml's "Keep the testgate record" steps).
const recordArtifactPrefix = "testgate-record-"

// maxRecordBytes bounds one record read from an artifact's archive. A record
// is tens of kilobytes; the bound keeps a damaged archive from filling memory.
const maxRecordBytes = 16 << 20

// runRepeats is the repeats command.
func runRepeats(args []string, stdout, stderr io.Writer, gh github) error {
	fs := flag.NewFlagSet("repeats", flag.ContinueOnError)
	this := fs.String("this", "", "the directory holding this run's testgate records")
	limit := fs.Int("limit", 3, "fail a test tolerated in this many runs, this one included")
	window := fs.Int("window", 30, "how many of the most recent completed CI runs to read")
	current := fs.Int64("current", envRunID(), "this run's id, left out of the history (default GITHUB_RUN_ID)")
	if err := flags(fs, args, stderr); err != nil {
		return err
	}
	if *this == "" {
		return usageError{"-this is required"}
	}
	if *limit < 2 || *window < 1 || *window > 100 {
		return usageError{"-limit is at least 2 and -window from 1 to 100"}
	}
	tolerated, records, err := toleratedIn(*this)
	if err != nil {
		return err
	}
	if records == 0 {
		// No record is not a run that tolerated nothing: an upload, a
		// download pattern or TESTGATE_RECORDS went missing.
		return fmt.Errorf("no testgate record under %s: a test job kept none, or the download found none", *this)
	}
	v := repeatsVerdict{Limit: *limit, Records: records, This: sortedKeys(tolerated)}
	if len(tolerated) > 0 {
		if v.History, v.Read, v.Unread, err = historyCounts(gh, *window, *current); err != nil {
			err = fmt.Errorf("reading the history, so no test can be judged: %w", err)
			say(stdout, stderr, "### Repeated contention\n\nThis run tolerated "+strings.Join(v.This, ", ")+", and "+err.Error()+".\n")
			return err
		}
	}
	text := v.markdown()
	say(stdout, stderr, text)
	if failing := v.failing(); len(failing) > 0 {
		return fmt.Errorf("%d test(s) tolerated as contention in %d or more recent runs, so read as bugs, not contention: %s. Read each one's own output in its job's summary and fix it; re-running this job reads the same records and fails again", len(failing), *limit, strings.Join(failing, ", "))
	}
	return nil
}

// say prints text and appends it to the job summary when Actions names one
// (GITHUB_STEP_SUMMARY, a path GitHub hands the step and nothing else sets,
// opened only to append this text).
func say(stdout, stderr io.Writer, text string) {
	fmt.Fprint(stdout, text)
	path := os.Getenv("GITHUB_STEP_SUMMARY")
	if path == "" {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) // #nosec G304 -- the job summary path Actions hands the step
	if err == nil {
		_, err = f.WriteString(text)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}
	if err != nil {
		fmt.Fprintf(stderr, "failures repeats: could not write the job summary: %v\n", err)
	}
}

// envRunID is GITHUB_RUN_ID as a number, or 0 outside Actions.
func envRunID() int64 {
	id, _ := strconv.ParseInt(os.Getenv("GITHUB_RUN_ID"), 10, 64)
	return id
}

// repeatsVerdict is what the repeats command decided and why.
type repeatsVerdict struct {
	// Limit is the run count at which a tolerated test fails.
	Limit int
	// Records is how many testgate records this run kept.
	Records int
	// This is every test this run tolerated, sorted.
	This []string
	// History counts, per test, the earlier runs that tolerated it.
	History map[string]int
	// Read is how many earlier runs were read.
	Read int
	// Unread says why each other run could not be read, one line each.
	Unread []string
}

// failing lists the tests this run tolerated that reach the limit.
func (v repeatsVerdict) failing() []string {
	var out []string
	for _, t := range v.This {
		if v.History[t]+1 >= v.Limit {
			out = append(out, t)
		}
	}
	return out
}

// markdown is the verdict as the job summary shows it.
func (v repeatsVerdict) markdown() string {
	var b strings.Builder
	b.WriteString("### Repeated contention\n\n")
	if len(v.This) == 0 {
		fmt.Fprintf(&b, "No failure was tolerated as contention in this run (%d testgate record(s) read).\n", v.Records)
		return b.String()
	}
	fmt.Fprintf(&b, "This run's %d testgate record(s) tolerated %d test(s). Each one tolerated in %d runs or more, this one included, fails; %d earlier CI run(s) were read.\n\n", v.Records, len(v.This), v.Limit, v.Read)
	b.WriteString("| Test | Earlier runs | Verdict |\n|---|---|---|\n")
	for _, t := range v.This {
		n := v.History[t]
		verdict := "tolerated"
		switch {
		case n+1 >= v.Limit:
			verdict = "**fails: it keeps repeating, so read it as a bug**"
		case n+2 >= v.Limit:
			verdict = "tolerated, one more and it fails"
		}
		fmt.Fprintf(&b, "| `%s` | %d | %s |\n", t, n, verdict)
	}
	if len(v.Unread) > 0 {
		b.WriteString("\nNot read, so not counted:\n\n")
		for _, u := range v.Unread {
			fmt.Fprintf(&b, "- %s\n", u)
		}
	}
	return b.String()
}

// toleratedIn is the set of tests the testgate records under dir tolerated
// as contention, and how many records there were. Every JSON file there must
// be a testgate record. It reads through an os.Root, so a link inside dir
// cannot lead outside it.
func toleratedIn(dir string) (map[string]bool, int, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = root.Close() }()
	tree := root.FS()
	out, records := map[string]bool{}, 0
	err = fs.WalkDir(tree, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || filepath.Ext(path) != ".json" {
			return nil
		}
		data, err := fs.ReadFile(tree, path)
		if err != nil {
			return err
		}
		r, err := flakegate.ReadRun(data)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		addTolerated(out, r)
		records++
		return nil
	})
	return out, records, err
}

// addTolerated adds r's contention failures to set, by package and
// top-level test, since a subtest that failed is its test failing.
func addTolerated(set map[string]bool, r flakegate.Run) {
	for _, f := range r.Failures {
		if f.Outcome == flakegate.OutcomeContention {
			set[failureKey(f.Package, f.Test)] = true
		}
	}
}

// failureKey names a failure as package.Test, or the package alone for a
// package-level one.
func failureKey(pkg, test string) string {
	if test == "" {
		return pkg
	}
	top, _, _ := strings.Cut(test, "/")
	return pkg + "." + top
}

// historyCounts reads the records of the most recent completed CI runs, on
// main and on pull requests, and counts, per test, the runs that tolerated it.
// A run that kept no record (older than the records, past their retention,
// or stopped before its tests) and a record of another schema are named in
// unread and not counted. Anything else that cannot be read is an error: a
// history that silently reads as empty would forgive every test forever.
func historyCounts(gh github, window int, current int64) (counts map[string]int, read int, unread []string, err error) {
	counts = map[string]int{}
	body, err := gh.API(fmt.Sprintf("repos/%s/actions/workflows/ci.yml/runs?status=completed&per_page=%d", repo, window))
	if err != nil {
		return nil, 0, nil, fmt.Errorf("the list of runs: %s", scrub(err.Error()))
	}
	var runs struct {
		Runs []struct {
			ID    int64  `json:"id"`
			Event string `json:"event"`
		} `json:"workflow_runs"`
	}
	if err := json.Unmarshal(body, &runs); err != nil {
		return nil, 0, nil, fmt.Errorf("the list of runs: %w", err)
	}
	for _, r := range runs.Runs {
		// Only these runs test anything: a schedule's or a dispatch's keeps
		// no record.
		if r.ID == current || (r.Event != "push" && r.Event != "pull_request") {
			continue
		}
		set, err := runTolerated(gh, r.ID)
		var gap unreadRun
		switch {
		case errors.As(err, &gap):
			unread = append(unread, fmt.Sprintf("run %d: %s", r.ID, gap.why))
			continue
		case err != nil:
			return nil, 0, nil, fmt.Errorf("run %d: %s", r.ID, scrub(err.Error()))
		}
		read++
		for t := range set {
			counts[t]++
		}
	}
	return counts, read, unread, nil
}

// unreadRun is a run whose records are missing for a known reason, named
// rather than counted.
type unreadRun struct{ why string }

// Error is the reason.
func (u unreadRun) Error() string { return u.why }

// runTolerated is the set of tests one run's kept records tolerated.
func runTolerated(gh github, runID int64) (map[string]bool, error) {
	body, err := gh.API(fmt.Sprintf("repos/%s/actions/runs/%d/artifacts?per_page=100", repo, runID))
	if err != nil {
		return nil, err
	}
	var list struct {
		Total     int `json:"total_count"`
		Artifacts []struct {
			ID      int64  `json:"id"`
			Name    string `json:"name"`
			Expired bool   `json:"expired"`
		} `json:"artifacts"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, err
	}
	if list.Total > len(list.Artifacts) {
		return nil, fmt.Errorf("%d artifacts, more than one page of %d", list.Total, len(list.Artifacts))
	}
	set, found := map[string]bool{}, 0
	for _, a := range list.Artifacts {
		if !strings.HasPrefix(a.Name, recordArtifactPrefix) || a.Expired {
			continue
		}
		archive, err := gh.API(fmt.Sprintf("repos/%s/actions/artifacts/%d/zip", repo, a.ID))
		if err != nil {
			return nil, err
		}
		if err := addFromArchive(set, archive); err != nil {
			var gap unreadRun
			if errors.As(err, &gap) {
				return nil, unreadRun{a.Name + ": " + gap.why}
			}
			return nil, fmt.Errorf("%s: %w", a.Name, err)
		}
		found++
	}
	if found == 0 {
		return nil, unreadRun{"no testgate record kept"}
	}
	return set, nil
}

// addFromArchive adds the contention failures of every testgate record in
// an artifact's zip archive to set.
func addFromArchive(set map[string]bool, archive []byte) error {
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return err
	}
	for _, f := range zr.File {
		if filepath.Ext(f.Name) != ".json" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		data, err := io.ReadAll(io.LimitReader(rc, maxRecordBytes+1))
		_ = rc.Close()
		if err != nil {
			return err
		}
		if len(data) > maxRecordBytes {
			return fmt.Errorf("%s is over %d bytes", f.Name, maxRecordBytes)
		}
		var head struct {
			Schema int `json:"schema"`
		}
		if json.Unmarshal(data, &head) == nil && head.Schema != flakegate.RunSchema {
			// A record from before or after a schema change, which this
			// reader cannot judge; one window of runs later there is none.
			return unreadRun{fmt.Sprintf("%s is a record of schema %d, where this reader knows %d", f.Name, head.Schema, flakegate.RunSchema)}
		}
		r, err := flakegate.ReadRun(data)
		if err != nil {
			return fmt.Errorf("%s: %w", f.Name, err)
		}
		addTolerated(set, r)
	}
	return nil
}

// sortedKeys is set's keys in order.
func sortedKeys(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
