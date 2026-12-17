// Tests for testgate's options: the arguments each mode passes to go test,
// the combinations it refuses, and how a package list divides into shards.
package main

import (
	"reflect"
	"strings"
	"testing"
)

// TestGoTestArgs pins what each mode asks go test for.
func TestGoTestArgs(t *testing.T) {
	tests := []struct {
		name string
		o    options
		want []string
	}{
		{"the race pass", options{}, []string{"-race", "-timeout", goTestTimeout}},
		{"integration", options{integration: true}, []string{"-race", "-timeout", goTestTimeout, "-tags", "integration", "-count=1"}},
		{"the one pass", options{full: true}, []string{"-race", "-timeout", goTestTimeout, "-tags", "integration", "-cover", "-count=1"}},
		{"with parallelism", options{full: true, parallel: 1}, []string{"-race", "-timeout", goTestTimeout, "-tags", "integration", "-cover", "-count=1", "-p", "1"}},
		{"the one pass without the race detector", options{full: true, noRace: true}, []string{"-timeout", goTestTimeout, "-tags", "integration", "-cover", "-count=1"}},
		{"test-repeat's pass", options{repeat: 3}, []string{"-count=3", "-timeout", goTestTimeout}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.o.goTestArgs(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("goTestArgs = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestValidate refuses the combinations with no single meaning.
func TestValidate(t *testing.T) {
	for name, o := range map[string]options{
		"-full and -integration":         {full: true, integration: true},
		"coverage without the one pass":  {coverageOut: "c.json"},
		"a shard of ./...":               {shard: "1/2"},
		"-repeat with the one pass":      {repeat: 3, full: true},
		"a negative repeat":              {repeat: -1},
		"a negative budget":              {budgetMB: -1},
		"a commit with no clean":         {commit: strings.Repeat("a", 40)},
		"a clean with no commit":         {clean: "yes"},
		"a short commit":                 {commit: "abc123", clean: "yes"},
		"a clean that is not yes or no":  {commit: strings.Repeat("a", 40), clean: "maybe"},
		"a profile without the one pass": {coverProfile: "p.out"},
		"a profile of a shard":           {full: true, coverProfile: "p.out", shard: "1/2", packages: []string{"a"}},
	} {
		if err := o.validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if err := (options{full: true, coverageOut: "c.json", shard: "1/2", packages: []string{"a"}}).validate(); err != nil {
		t.Errorf("a full, sharded, measured run was refused: %v", err)
	}
	if err := (options{full: true, coverProfile: "p.out", packages: []string{"a"}}).validate(); err != nil {
		t.Errorf("a full run writing a profile was refused: %v", err)
	}
	if err := (options{full: true, commit: strings.Repeat("a", 40), clean: "no"}).validate(); err != nil {
		t.Errorf("a stamped run was refused: %v", err)
	}
}

// TestPieces_WithoutAShardEveryPackageRunsWhole is pr-check's container pass:
// no shard is passed, and every package runs whole, here.
func TestPieces_WithoutAShardEveryPackageRunsWhole(t *testing.T) {
	packages := []string{modulePrefix + "tests/e2e", modulePrefix + "internal/event", modulePrefix + "cmd/pleiades"}
	pieces, err := options{full: true, packages: packages}.pieces()
	if err != nil {
		t.Fatal(err)
	}
	if len(pieces) != len(packages) {
		t.Fatalf("got %d pieces for %d packages: %+v", len(pieces), len(packages), pieces)
	}
	for _, p := range pieces {
		if p.filter() != nil {
			t.Errorf("%s is narrowed with no shard named: %v", p.pkg, p.filter())
		}
	}
}

// TestShardOf proves the shards partition the list: every package lands in
// exactly one shard whatever order the list arrived in, and a malformed or
// empty shard is refused rather than run as an empty success.
func TestShardOf(t *testing.T) {
	packages := []string{"e", "a", "d", "c", "b"}
	seen := map[string]int{}
	for _, shard := range []string{"1/3", "2/3", "3/3"} {
		owned, err := shardOf(packages, shard)
		if err != nil {
			t.Fatalf("%s: %v", shard, err)
		}
		for _, p := range owned {
			seen[p]++
		}
	}
	for _, p := range packages {
		if seen[p] != 1 {
			t.Errorf("%s landed in %d shards, want exactly one", p, seen[p])
		}
	}
	if got, _ := shardOf(packages, "1/3"); !reflect.DeepEqual(got, []string{"a", "d"}) {
		t.Errorf("shard 1/3 = %v, want [a d] (sorted, then every third)", got)
	}
	reversed, _ := shardOf([]string{"b", "a"}, "1/2")
	if !reflect.DeepEqual(reversed, []string{"a"}) {
		t.Errorf("the order the list arrived in changed the shard: %v", reversed)
	}
	all, err := shardOf(packages, "")
	if err != nil || len(all) != len(packages) {
		t.Errorf("no shard = %v, %v; want every package", all, err)
	}
	for _, bad := range []string{"0/3", "4/3", "3", "a/b", "1/0"} {
		if _, err := shardOf(packages, bad); err == nil {
			t.Errorf("shard %q was accepted", bad)
		}
	}
	if _, err := shardOf([]string{"a"}, "2/2"); err == nil || !strings.Contains(err.Error(), "owns none") {
		t.Errorf("a shard owning nothing: err = %v, want a refusal", err)
	}
}
