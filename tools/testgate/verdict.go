// How testgate reaches and explains a verdict: the strict judgment, the
// re-measurement of a package whose failure was contention, and the output
// it prints for each failure so a log alone says why.
package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/Subject-Void-LLC/the-pleiades/tools/internal/flakegate"
)

// judgeStrict is the verdict with no tolerance: any failure fails, and so
// does a non-zero exit from go test with nothing classified, which is go
// test refusing to run at all (a package list it could not load, say).
func judgeStrict(failures []flakegate.Failure, waitErr error, events int) error {
	if len(failures) > 0 {
		fmt.Fprintf(os.Stderr, "\ntestgate: %d failure(s), and -strict re-runs nothing:\n\n", len(failures))
		for _, f := range failures {
			if f.Test == "" {
				fmt.Fprintf(os.Stderr, "  %s: %s\n", f.Package, f.Kind)
				continue
			}
			fmt.Fprintf(os.Stderr, "  %s: %s\n", f.Package, f.Test)
		}
		return fmt.Errorf("%d failure(s)", len(failures))
	}
	if waitErr != nil {
		return fmt.Errorf("go test exited with %v and %d event(s), none of them a failure it could name", waitErr, events)
	}
	fmt.Println("testgate: all tests passed")
	return nil
}

// failureLines is how much of a failure's own output testgate prints: its
// end, which is where a test states why it failed.
const failureLines = 40

// recordFailureLines is how much of a failure's output the run record keeps.
// It is far more than the console shows because a test's own failure message
// is not always near its end: a gate that logs every command it runs, and
// tears its fixture down with more logged commands, put the failing assertion
// of tests/e2e's upgrade gate about 200 lines before the end, and a record
// that kept the last 40 kept only the teardown, so the cause was lost and
// could not be told from contention (the record is read back later, with no
// way to rerun the failure).
const recordFailureLines = 400

// contentionLines is how much of a tolerated failure's output testgate
// prints: enough to see what timed out or raced, short enough that a busy
// run's log stays readable.
const contentionLines = 15

// indent prefixes every line of text with four spaces, so quoted output
// reads as belonging to the line above it.
func indent(text string) string {
	return "    " + strings.ReplaceAll(text, "\n", "\n    ")
}

// printOutput prints each failure's own output from the run, so a failure
// can be understood from the gate's log alone.
func printOutput(events []flakegate.Event, failures []flakegate.Failure) {
	for _, f := range failures {
		out := flakegate.FailureOutput(events, f, failureLines)
		if out == "" {
			continue
		}
		fmt.Fprintf(os.Stderr, "\n--- %s %s ---\n%s\n", f.Package, f.Test, scrub(out))
	}
}

// shownWhenTooMany is how many failures printTooMany quotes.
const shownWhenTooMany = 5

// printTooMany reports failures that were too many to re-run: every name, and
// the output of a few, each with a different last line. One cause usually
// fails them all, and a log with the names alone hid it: on 2026-12-16 a
// registry refusing one image failed 118 tests and the log never said so.
func printTooMany(events []flakegate.Event, failures []flakegate.Failure) {
	fmt.Fprintf(os.Stderr, "\ntestgate: %d failure(s) were NOT re-run, because more than %d distinct tests failed:\n\n", len(failures), flakegate.MaxIsolationRetries)
	for _, f := range failures {
		name := f.Test
		if name == "" {
			name = f.Kind.String()
		}
		fmt.Fprintf(os.Stderr, "  %s: %s\n", f.Package, name)
	}
	shown := distinctFailures(events, failures, shownWhenTooMany)
	fmt.Fprintf(os.Stderr, "\nThe output of %d of them, each ending differently:\n", len(shown))
	printOutput(events, shown)
	fmt.Fprintln(os.Stderr, "\nThat many failures at once usually have one cause. Read the output above first: it is either "+
		"something this change broke or something every test needs, such as a registry, Docker or the disk.")
}

// distinctFailures returns up to limit of failures that have output, taking
// one for each different reason first. A test's reason is its last line that
// is not go test's own (--- FAIL, FAIL, ok), with its digits dropped, so a
// port or a duration does not make two of one.
func distinctFailures(events []flakegate.Event, failures []flakegate.Failure, limit int) []flakegate.Failure {
	var shown []flakegate.Failure
	seen := map[string]bool{}
	for _, f := range failures {
		out := flakegate.FailureOutput(events, f, failureLines)
		if out == "" {
			continue
		}
		reason := lastReason(out)
		if seen[reason] {
			continue
		}
		seen[reason] = true
		if shown = append(shown, f); len(shown) == limit {
			break
		}
	}
	return shown
}

// lastReason is the line distinctFailures compares out by.
func lastReason(out string) string {
	lines := strings.Split(out, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" || strings.HasPrefix(line, "--- ") || strings.HasPrefix(line, "=== ") || strings.HasPrefix(line, "FAIL") {
			continue
		}
		return strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return -1
			}
			return r
		}, line)
	}
	return ""
}

// remeasure runs each package that had a contention failure again, alone
// and as much of it as this run owns (argsFor), and records its coverage
// from that run in coverage. It returns a package-level failure for each
// one that fails even alone.
func remeasure(argsFor func(pkg string) []string, contention []flakegate.Failure, coverage map[string]float64) []flakegate.Failure {
	var failed []flakegate.Failure
	for pkg := range flakegate.FailedPackages(contention) {
		fmt.Printf("testgate: re-measuring %s alone, since its coverage came from a run where a test stopped partway\n", pkg)
		events, _ := flakegate.RunGoTestJSONPackages(argsFor(pkg), []string{pkg}, testOutput)
		hard, warned := flakegate.Classify(events, nil)
		if len(hard)+len(warned) > 0 {
			printOutput(events, append(hard, warned...))
			failed = append(failed, flakegate.Failure{Package: pkg, Kind: flakegate.FailedPackage})
			continue
		}
		if pct, ok := flakegate.Coverage(events)[pkg]; ok {
			coverage[pkg] = pct
		} else {
			delete(coverage, pkg)
		}
	}
	return failed
}
