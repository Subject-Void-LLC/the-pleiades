// Package validate_test: what a report lets through to a terminal.
package validate_test

import (
	"strings"
	"testing"

	"github.com/Subject-Void-LLC/the-pleiades/internal/validate"
)

// TestReportString_EscapesWhatATerminalActsOn holds the printed report to
// inert text. A runbook under review is somebody else's, and a parameter key
// holding an escape sequence once cleared the reviewer's screen and hid the
// findings after it.
func TestReportString_EscapesWhatATerminalActsOn(t *testing.T) {
	const hostile = "x\x1b[2J\x1b[Hvalidate: no issues found\x1b[8m\r"
	report := validate.Report{
		Findings: []validate.Finding{{RuleName: "template", Node: "tasks[0]", Message: "parameter " + hostile + ": refused"}},
		Warnings: []validate.Finding{{RuleName: "target", Message: hostile}},
		Routes:   []validate.Route{{Node: "tasks[0]", DeviceName: hostile, Transport: "ssh", Detail: hostile}},
	}
	got := report.String()
	if strings.ContainsAny(got, "\x1b\r") {
		t.Errorf("the report carries a control character to the terminal: %q", got)
	}
	if !strings.Contains(got, "no issues found") {
		t.Errorf("the report dropped the text instead of escaping it: %q", got)
	}
}
