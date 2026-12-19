// Package loader: tests of sizes, their numbers and how an approval chooses one.
package loader

import (
	"strings"
	"testing"

	"github.com/Subject-Void-LLC/the-pleiades/pkg/collection"
)

// TestParseBytes_ReadsWholeBinaryUnitsOnly holds the byte counts an XL
// approval gives to whole numbers in KiB to TiB, refusing anything that could
// be read two ways or would overflow.
func TestParseBytes_ReadsWholeBinaryUnitsOnly(t *testing.T) {
	for in, want := range map[string]uint64{"0": 0, "512": 512, "4KiB": 4096, "512MiB": 512 << 20, "16GiB": 16 << 30, "1TiB": 1 << 40} {
		if got, err := ParseBytes(in); err != nil || got != want {
			t.Errorf("ParseBytes(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "1.5GiB", "16GB", "16G", "-1MiB", "GiB", "99999999999TiB"} {
		if got, err := ParseBytes(in); err == nil {
			t.Errorf("ParseBytes(%q) = %d, want a refusal", in, got)
		}
	}
	for n, want := range map[uint64]string{256 << 20: "256MiB", 2 << 30: "2GiB", 1536 << 20: "1536MiB", 1000: "1000 bytes", 1 << 40: "1TiB"} {
		if got := FormatBytes(n); got != want {
			t.Errorf("FormatBytes(%d) = %q, want %q", n, got, want)
		}
	}
}

// TestParseLimits_TakesAllThreeWithinBounds holds an XL approval to giving
// memory, threads and file once each, no less than S and no more than the
// ceiling.
func TestParseLimits_TakesAllThreeWithinBounds(t *testing.T) {
	l, err := ParseLimits("memory=16GiB, threads=256,file=8GiB")
	if err != nil {
		t.Fatal(err)
	}
	if want := (Limits{Size: collection.SizeExtraLarge, Memory: 16 << 30, Threads: 256, File: 8 << 30}); l != want {
		t.Errorf("ParseLimits = %+v, want %+v", l, want)
	}
	if l.GOMAXPROCS() != 32 {
		t.Errorf("GOMAXPROCS = %d, want 32", l.GOMAXPROCS())
	}
	for in, want := range map[string]string{
		"memory=16GiB,threads=256":                 "give all of",
		"memory=16GiB,threads=256,file=8GiB,cpu=1": "unknown limit",
		"memory=16GiB,memory=8GiB,file=8GiB":       "given once",
		"memory=16GiB,threads=8,file=8GiB":         "threads 8 is outside",
		"memory=1MiB,threads=64,file=8GiB":         "memory 1MiB is outside",
		"memory=16GiB,threads=64,file=2TiB":        "largest file 2TiB is outside",
		"memory=16GiB,threads=many,file=8GiB":      "threads",
		"memory=16 GiB,threads=64,file=8GiB":       "not a whole number",
	} {
		if _, err := ParseLimits(in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ParseLimits(%q) = %v, want an error naming %q", in, err, want)
		}
	}
}

// TestLimitsFor_TheApprovalWinsAndXLNeedsIt: a call runs at the size its
// build's approval chose, by name for S to L so a later release's numbers
// apply, and else at its declared size, which for XL means it is refused.
func TestLimitsFor_TheApprovalWinsAndXLNeedsIt(t *testing.T) {
	xl := Limits{Size: collection.SizeExtraLarge, Memory: 16 << 30, Threads: 256, File: 8 << 30}
	approvals := []Approval{
		{Program: "p", Digest: "d1", Limits: map[string]Limits{"a.big": {Size: collection.SizeLarge}, "a.huge": xl}},
		{Program: "p", Digest: "d2"},
	}
	for _, tc := range []struct {
		digest, fqcn string
		size         collection.Size
		want         Limits
	}{
		{"d1", "a.big", collection.SizeSmall, sizeLimits[collection.SizeLarge]},
		{"d1", "a.huge", collection.SizeExtraLarge, xl},
		{"d1", "a.other", collection.SizeMedium, sizeLimits[collection.SizeMedium]},
		{"d2", "a.big", collection.SizeSmall, sizeLimits[collection.SizeSmall]},
		{"d2", "a.big", "", sizeLimits[collection.SizeSmall]},
	} {
		if got, err := limitsFor(approvals, "p", tc.digest, tc.fqcn, tc.size); err != nil || got != tc.want {
			t.Errorf("limitsFor(%s, %s, %s) = %+v, %v; want %+v", tc.digest, tc.fqcn, tc.size, got, err, tc.want)
		}
	}
	if _, err := limitsFor(approvals, "p", "d2", "a.huge", collection.SizeExtraLarge); err == nil || !strings.Contains(err.Error(), "--limits a.huge=") {
		t.Errorf("an XL method approved with no numbers = %v, want a refusal naming how to approve it", err)
	}
}

// TestApprovalLimits_AreANameOrXLNumbers refuses an approval that records
// numbers for a named size, an unknown size, or XL numbers out of bounds.
func TestApprovalLimits_AreANameOrXLNumbers(t *testing.T) {
	base := Approval{Program: "p", Digest: "sha256:" + strings.Repeat("a", 64), ApprovedBy: "a", ApprovedAt: "2026-12-18T00:00:00Z"}
	for name, l := range map[string]Limits{
		"numbers for M":   {Size: collection.SizeMedium, Memory: 2 << 30},
		"an unknown size": {Size: "XXL"},
		"no size":         {},
		"XL with too few": {Size: collection.SizeExtraLarge, Memory: 16 << 30, Threads: 4, File: 8 << 30},
	} {
		a := base
		a.Limits = map[string]Limits{"p.run": l}
		if err := a.validate(); err == nil {
			t.Errorf("%s: an approval with limits %+v was accepted", name, l)
		}
	}
	a := base
	a.Limits = map[string]Limits{"p.run": {Size: collection.SizeLarge}}
	if err := a.validate(); err != nil {
		t.Errorf("an approval at L by name: %v", err)
	}
}

// TestReachedLimit_NamesTheLimitFromHowItEnded maps how a program ended, its
// last words and its peak to the limit behind them, and says nothing for an
// ordinary failure, however much memory it held.
func TestReachedLimit_NamesTheLimitFromHowItEnded(t *testing.T) {
	s := sizeLimits[collection.SizeSmall]
	for _, tc := range []struct {
		stderr, ended string
		peak          uint64
		want          string
	}{
		{"fatal error: runtime: out of memory", "exit status 2", 0, "out of memory at its limit of 256MiB"},
		{"SIGSEGV: segmentation violation", "exit status 2", 200 << 20, "out of memory at its limit of 256MiB"},
		{"", "signal: killed", 250 << 20, "out of memory at its limit of 256MiB"},
		{"runtime: failed to create new OS thread (have 33 already; errno=11)", "exit status 2", 0, "no more threads at its limit of 32"},
		{"runtime/cgo: pthread_create failed: Resource temporarily unavailable", "exit status 2", 0, "no more threads at its limit of 32"},
		{"", "signal: file size limit exceeded", 0, "a file past its limit of 64MiB"},
		{"SIGSEGV: segmentation violation", "exit status 2", 10 << 20, "crashed while held to S: memory 256MiB a process, 32 threads"},
		{"device refused the login", "exit status 1", 250 << 20, ""},
		{"panic: index out of range", "exit status 1", 100 << 20, ""},
	} {
		got := reachedLimit(tc.stderr, tc.ended, s, tc.peak)
		if (tc.want == "" && got != "") || !strings.Contains(got, tc.want) {
			t.Errorf("reachedLimit(%q, %q, %d) = %q, want %q", tc.stderr, tc.ended, tc.peak, got, tc.want)
		}
	}
	if got := reachedLimit("fatal error: runtime: out of memory", "exit status 2", Limits{}, 0); got != "" {
		t.Errorf("a run with no limits named one: %q", got)
	}
}
