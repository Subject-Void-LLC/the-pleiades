// Package main: validate's own lines escape what a runbook carries.
package main

import (
	"errors"
	"strings"
	"testing"
)

// TestReportMany_EscapesWhatARunbookCarries: a runbook's path, the reason it
// was skipped and the error its build returned (which quotes the runbook) are
// printed on one line each, with nothing a terminal acts on.
func TestReportMany_EscapesWhatARunbookCarries(t *testing.T) {
	hostile := "a\x1b[2Jb\nvalidate: 0 runbooks checked\r"
	checks := []runbookCheck{
		{path: "skipped" + hostile + ".yml", skip: "why" + hostile},
		{path: "broken" + hostile + ".yml", stage: "build", err: errors.New("line 3: " + hostile)},
	}
	out := captureStdout(t, func() { _ = reportMany(checks) })
	if strings.ContainsAny(out, "\x1b\r") {
		t.Errorf("output carries a control character: %q", out)
	}
	for _, line := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		if strings.HasPrefix(line, "validate: 0 runbooks checked") {
			t.Errorf("a runbook's text printed a line of its own: %q", out)
		}
	}
	for _, want := range []string{"skipped", "broken", "line 3"} {
		if !strings.Contains(out, want) {
			t.Errorf("output %q lost %q", out, want)
		}
	}
}
