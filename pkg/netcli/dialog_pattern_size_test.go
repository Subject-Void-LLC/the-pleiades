// This file tests the joined pattern against regexp's own size limit.
package netcli

import (
	"regexp"
	"strings"
	"testing"
)

// TestDialogPattern_PatternsTooLargeTogetherDoNotPanic holds joining an
// author's prompts to an error. Each compiles alone and the joined one is over
// regexp's limit, which MustCompile once turned into a panic mid-run.
func TestDialogPattern_PatternsTooLargeTogetherDoNotPanic(t *testing.T) {
	one := regexp.MustCompile(strings.Repeat("[a-z]{1000}", 1200))
	defer func() {
		if recover() != nil {
			t.Error("joining prompts that each compile panicked, want an error")
		}
	}()
	if _, err := dialogPattern(regexp.MustCompile(`#`), []*regexp.Regexp{one, one, one, one, one}); err == nil {
		t.Error("joining prompts over regexp's size limit gave no error")
	}
	if _, err := dialogPattern(regexp.MustCompile(`#`), []*regexp.Regexp{regexp.MustCompile(`\?`)}); err != nil {
		t.Errorf("joining two small patterns: %v", err)
	}
}
