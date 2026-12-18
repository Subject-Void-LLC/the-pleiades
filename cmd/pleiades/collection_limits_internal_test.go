// Package main: tests of the sizes collection approve records.
package main

import (
	"strings"
	"testing"

	"github.com/Subject-Void-LLC/the-pleiades/internal/loader"
	"github.com/Subject-Void-LLC/the-pleiades/pkg/collection"
	"github.com/Subject-Void-LLC/the-pleiades/pkg/external"
)

// described is a build providing one method at each size.
var described = external.Description{Methods: []external.DescribedMethod{
	{Name: "acme.small"},
	{Name: "acme.medium", Manifest: collection.Manifest{Size: collection.SizeMedium}},
	{Name: "acme.huge", Manifest: collection.Manifest{Size: collection.SizeExtraLarge}},
}}

// TestApproveSizes_RecordOnlyWhatDiffers holds approval to recording a method
// only when it runs at another size than it declares, or at XL, and to
// refusing an XL method with no limits or a size for a method the build lacks.
func TestApproveSizes_RecordOnlyWhatDiffers(t *testing.T) {
	chosen := methodLimits{}
	for _, err := range []error{
		sizeFlag{chosen}.Set("acme.small=L"),
		sizeFlag{chosen}.Set("acme.medium=M"),
		limitsFlag{chosen}.Set("acme.huge=memory=16GiB,threads=256,file=8GiB"),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	recorded, err := chosen.against(described)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]loader.Limits{
		"acme.small": {Size: collection.SizeLarge},
		"acme.huge":  {Size: collection.SizeExtraLarge, Memory: 16 << 30, Threads: 256, File: 8 << 30},
	}
	if len(recorded) != len(want) || recorded["acme.small"] != want["acme.small"] || recorded["acme.huge"] != want["acme.huge"] {
		t.Errorf("recorded %+v, want %+v", recorded, want)
	}

	if _, err := (methodLimits{}).against(described); err == nil || !strings.Contains(err.Error(), "--limits acme.huge=") {
		t.Errorf("an XL method with no limits = %v, want a refusal saying how to give them", err)
	}
	stray := methodLimits{"acme.huge": want["acme.huge"], "acme.gone": {Size: collection.SizeSmall}}
	if _, err := stray.against(described); err == nil || !strings.Contains(err.Error(), "acme.gone") {
		t.Errorf("a size for a method the build lacks = %v, want it refused", err)
	}
	if (methodLimits{}).orNil() != nil {
		t.Error("an approval at every declared size recorded limits")
	}
}

// TestApproveSizes_FlagsRefuseWhatTheyCannotRead covers each malformed
// --size and --limits.
func TestApproveSizes_FlagsRefuseWhatTheyCannotRead(t *testing.T) {
	m := methodLimits{}
	for in, want := range map[string]string{
		"acme.run":       "is not <method>=<value>",
		"=L":             "is not <method>=<value>",
		"acme.run=XL":    "XL is given with --limits",
		"acme.run=":      "--size takes S, M or L",
		"acme.run=large": "--size takes S, M or L",
	} {
		if err := (sizeFlag{m}).Set(in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("--size %q = %v, want %q", in, err, want)
		}
	}
	if err := (sizeFlag{m}).Set("acme.run=M"); err != nil {
		t.Fatal(err)
	}
	if err := (limitsFlag{m}).Set("acme.run=memory=16GiB,threads=256,file=8GiB"); err == nil || !strings.Contains(err.Error(), "twice") {
		t.Errorf("a method given two sizes = %v, want it refused", err)
	}
	if err := (limitsFlag{m}).Set("acme.other=memory=16GiB"); err == nil {
		t.Error("--limits missing threads and file was accepted")
	}
}

// TestSizeLine_SaysTheSizeAndItsNumbers shows a person the numbers a method
// will run at, and what it declared when another size was chosen.
func TestSizeLine_SaysTheSizeAndItsNumbers(t *testing.T) {
	chosen := methodLimits{"acme.small": {Size: collection.SizeLarge}}
	for _, tc := range []struct {
		name     string
		declared collection.Size
		want     string
	}{
		{"acme.small", "", "L: memory 8GiB a process, 128 threads, files up to 4GiB (it declares S)"},
		{"acme.medium", collection.SizeMedium, "M: memory 2GiB a process, 64 threads, files up to 512MiB"},
		{"acme.huge", collection.SizeExtraLarge, "XL, limits set at approval"},
	} {
		if got := sizeLine(tc.name, tc.declared, chosen); got != tc.want {
			t.Errorf("sizeLine(%s) = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// TestApproveSizes_AHostileSizeIsRefusedEscaped refuses a described size that
// is not one of the four before anything is printed, and names it escaped, so
// a program's text cannot redraw the approval prompt.
func TestApproveSizes_AHostileSizeIsRefusedEscaped(t *testing.T) {
	hostile := external.Description{Methods: []external.DescribedMethod{
		{Name: "acme.run", Manifest: collection.Manifest{Size: "S\x1b[2J\rapproved"}},
	}}
	_, err := (methodLimits{}).against(hostile)
	if err == nil || !strings.Contains(err.Error(), "one of S, M, L or XL") {
		t.Fatalf("a hostile size = %v, want it refused", err)
	}
	if strings.ContainsAny(err.Error(), "\x1b\r") {
		t.Errorf("the refusal carries the program's control characters: %q", err)
	}
	if got := sizeLine("acme.run", "S\x1b[2J", methodLimits{}); strings.ContainsAny(got, "\x1b") {
		t.Errorf("sizeLine printed a control character: %q", got)
	}
}

// TestApproveSizes_ApprovingAgainKeepsAnEarlierChoice: approving a build again
// with no --size or --limits keeps the sizes it was approved at, rather than
// dropping each method back to what it declares.
func TestApproveSizes_ApprovingAgainKeepsAnEarlierChoice(t *testing.T) {
	dir := t.TempDir()
	digest := "sha256:" + strings.Repeat("b", 64)
	if err := loader.Approve(dir, loader.Approval{
		Program: "acme", Digest: digest, ApprovedBy: "a", ApprovedAt: "2026-12-18T00:00:00Z",
		Limits: map[string]loader.Limits{"acme.small": {Size: collection.SizeLarge}},
	}); err != nil {
		t.Fatal(err)
	}
	if got := earlierChoice(dir, "acme", digest); got["acme.small"].Size != collection.SizeLarge || len(got) != 1 {
		t.Errorf("earlierChoice = %+v, want acme.small at L", got)
	}
	if got := earlierChoice(dir, "acme", "sha256:"+strings.Repeat("c", 64)); len(got) != 0 {
		t.Errorf("another build's choice = %+v, want none", got)
	}
	if got := earlierChoice(t.TempDir()+"/missing", "acme", digest); len(got) != 0 {
		t.Errorf("an unreadable directory = %+v, want none", got)
	}
}
