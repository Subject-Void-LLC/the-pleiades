// Tests for what testgate says when more tests fail than it re-runs.
package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/Subject-Void-LLC/the-pleiades/tools/internal/flakegate"
)

// TestPrintTooMany_SaysWhyAndNotOnlyWho fails 40 tests for two reasons and
// requires the log to hold each reason once beside every name. It held the
// names alone, so a registry refusing one image read as 118 broken tests.
func TestPrintTooMany_SaysWhyAndNotOnlyWho(t *testing.T) {
	const pkg = "example.com/x"
	var events []flakegate.Event
	var failures []flakegate.Failure
	for i := range 40 {
		name := fmt.Sprintf("TestN%02d", i)
		reason := fmt.Sprintf("    x_test.go:%d: port %d: registry said unauthorized\n", 10+i, 40000+i)
		if i == 39 {
			reason = "    x_test.go:9: no space left on device\n"
		}
		events = append(events,
			flakegate.Event{Action: "output", Package: pkg, Test: name, Output: reason},
			flakegate.Event{Action: "output", Package: pkg, Test: name, Output: "--- FAIL: " + name + " (0.00s)\n"},
			flakegate.Event{Action: "fail", Package: pkg, Test: name})
		failures = append(failures, flakegate.Failure{Package: pkg, Test: name})
	}

	log := captureStderr(t, func() { printTooMany(events, failures) })
	if got := strings.Count(log, "registry said unauthorized"); got != 1 {
		t.Errorf("the shared reason is printed %d times, want once:\n%s", got, log)
	}
	if !strings.Contains(log, "no space left on device") {
		t.Errorf("the second reason is missing:\n%s", log)
	}
	for _, f := range failures {
		if !strings.Contains(log, f.Test) {
			t.Errorf("%s is not named", f.Test)
		}
	}
}

// captureStderr returns what run writes to standard error.
func captureStderr(t *testing.T, run func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	saved := os.Stderr
	os.Stderr = w
	done := make(chan string, 1)
	go func() {
		out, _ := io.ReadAll(r)
		done <- string(out)
	}()
	defer func() { os.Stderr = saved }()
	run()
	_ = w.Close()
	return <-done
}
