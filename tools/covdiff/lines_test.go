// Tests for reading a diff and a profile and finding where they meet.
package main

import (
	"reflect"
	"testing"
)

// TestParseDiff reads added lines by new path, a hunk with no count as one
// line, a pure deletion (count 0) as none, and a deleted file as nothing.
func TestParseDiff(t *testing.T) {
	diff := "diff --git a/p/a.go b/p/a.go\n--- a/p/a.go\n+++ b/p/a.go\n" +
		"@@ -3,0 +4,2 @@ func x() {\n+one\n+two\n" +
		"@@ -10 +12 @@\n-old\n+new\n" +
		"@@ -20,3 +21,0 @@\n-gone\n-gone\n-gone\n" +
		"diff --git a/p/b.go b/p/b.go\n--- a/p/b.go\n+++ /dev/null\n@@ -1,2 +0,0 @@\n-x\n-y\n"
	got, err := parseDiff(diff)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]map[int]bool{"p/a.go": {4: true, 5: true, 12: true}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseDiff = %v, want %v", got, want)
	}
	// git ends a header naming a path with a space in a tab.
	spaced, err := parseDiff("+++ b/p/a b.go\t\n@@ -0,0 +1 @@\n+x\n")
	if err != nil || !spaced["p/a b.go"][1] {
		t.Errorf("a path with a space: %v, %v", spaced, err)
	}
	// A header with no b/ prefix (diff.noprefix, diff.mnemonicPrefix) or a
	// path git quoted is refused, never a file silently left out.
	for _, header := range []string{"+++ p/a.go", "+++ w/p/a.go", "+++ \"b/p/\\303\\251.go\""} {
		if _, err := parseDiff(header + "\n@@ -0,0 +1 @@\n+x\n"); err == nil {
			t.Errorf("parseDiff accepted the header %q", header)
		}
	}
}

// TestHunkNew refuses a header it cannot read rather than guessing.
func TestHunkNew(t *testing.T) {
	for _, tt := range []struct {
		header       string
		start, count int
		ok           bool
	}{
		{"@@ -1,2 +3,4 @@", 3, 4, true},
		{"@@ -1 +7 @@ func f()", 7, 1, true},
		{"@@ -1 @@", 0, 0, false},
		{"@@ -1 +x,2 @@", 0, 0, false},
		{"@@ -1 +2,y @@", 0, 0, false},
	} {
		start, count, ok := hunkNew(tt.header)
		if start != tt.start || count != tt.count || ok != tt.ok {
			t.Errorf("hunkNew(%q) = %d, %d, %v; want %d, %d, %v", tt.header, start, count, ok, tt.start, tt.count, tt.ok)
		}
	}
}

// TestParseProfile names files by their path in the module and refuses a line
// it cannot read.
func TestParseProfile(t *testing.T) {
	got, err := parseProfile("mode: set\nexample.com/m/p/a.go:4.10,6.3 2 0\nexample.com/m/root.go:1.1,1.20 1 1\n", "example.com/m")
	if err != nil {
		t.Fatal(err)
	}
	want := []block{{File: "p/a.go", Start: 4, End: 6, Count: 0}, {File: "root.go", Start: 1, End: 1, Count: 1}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseProfile = %v, want %v", got, want)
	}
	for _, bad := range []string{
		"no position here",
		"example.com/m/a.go:4.1,5.1 2",
		"example.com/m/a.go:4.1 2 0",
		"example.com/m/a.go:x.1,5.1 2 0",
		"example.com/m/a.go:4.1,y.1 2 0",
		"example.com/m/a.go:4.1,5.1 2 z",
	} {
		if _, err := parseProfile(bad, "example.com/m"); err == nil {
			t.Errorf("parseProfile(%q) accepted it", bad)
		}
	}
}

// TestUnreached keeps only added lines in a block run zero times, joins
// consecutive ones, and sorts by file and line.
func TestUnreached(t *testing.T) {
	added := map[string]map[int]bool{
		"p/a.go": {2: true, 3: true, 5: true, 9: true},
		"p/b.go": {1: true},
	}
	blocks := []block{
		{File: "p/a.go", Start: 1, End: 5, Count: 0},
		{File: "p/a.go", Start: 8, End: 10, Count: 3},
		{File: "p/b.go", Start: 1, End: 1, Count: 0},
		{File: "p/c.go", Start: 1, End: 4, Count: 0},
	}
	got := unreached(added, blocks)
	want := []span{{File: "p/a.go", Start: 2, End: 3}, {File: "p/a.go", Start: 5, End: 5}, {File: "p/b.go", Start: 1, End: 1}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("unreached = %v, want %v", got, want)
	}
	// The same block from two test binaries is unrun only if both say so.
	twice := []block{{File: "p/a.go", Start: 2, End: 3, Count: 0}, {File: "p/a.go", Start: 2, End: 3, Count: 1}}
	if got := unreached(added, twice); len(got) != 0 {
		t.Errorf("a block one binary ran was named: %v", got)
	}
	if got := (span{File: "f.go", Start: 2, End: 2}).String(); got != "f.go:2" {
		t.Errorf("one line renders %q", got)
	}
	if got := (span{File: "f.go", Start: 2, End: 4}).String(); got != "f.go:2-4" {
		t.Errorf("a run renders %q", got)
	}
}
