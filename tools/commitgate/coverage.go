// Package main: a warning when a commit changes code in a package with a
// coverage floor and stages no test beside it.
//
// It cannot know whether the code is covered, since it runs no test. It knows
// only that a package held to a floor (coverage-floor.json) got new code and
// no new test in the same commit, which is how a floor is usually missed: the
// code was tested from another package, and coverage counts only a package's
// own tests. So it warns and names the command that does know.
package main

import (
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"
)

// coverageRule is the rule's name as a finding prints it.
const coverageRule = "a package held to a coverage floor gets its tests in the same commit"

// checkCoverageTests reads the floors and the module path as this commit
// records them and warns about each package that gains code and no test. A
// floor file or go.mod it cannot read means no warning: this is a nudge,
// never a reason to refuse a commit.
func checkCoverageTests(entries []stagedEntry, added func(string) ([]addedLine, error)) []Finding {
	floorsRaw, err := stagedContent("coverage-floor.json")
	if err != nil {
		return nil
	}
	modRaw, err := stagedContent("go.mod")
	if err != nil {
		return nil
	}
	var floors struct {
		Floors map[string]float64 `json:"floors"`
	}
	if err := json.Unmarshal(floorsRaw, &floors); err != nil {
		return nil
	}
	return coverageFindings(entries, added, floors.Floors, modulePath(string(modRaw)))
}

// modulePath reads the module path from go.mod's text, empty when it has none.
func modulePath(gomod string) string {
	for _, line := range strings.Split(gomod, "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "module "); ok {
			return strings.Trim(strings.TrimSpace(rest), "\"")
		}
	}
	return ""
}

// coverageFindings warns once for each directory where the commit adds a
// line of code (not a blank or comment line) to a non-test Go file and stages
// no _test.go file, when the directory's package has a floor.
func coverageFindings(entries []stagedEntry, added func(string) ([]addedLine, error), floors map[string]float64, module string) []Finding {
	if module == "" {
		return nil
	}
	tested := map[string]bool{}
	changed := map[string][]string{}
	for _, e := range entries {
		if !isGoSource(e.Path) || strings.Contains("/"+e.Path, "/testdata/") {
			continue
		}
		dir := path.Dir(e.Path)
		if strings.HasSuffix(e.Path, "_test.go") {
			tested[dir] = true
			continue
		}
		if isGeneratedSource(e.Content) || !addsCode(e.Path, added) {
			continue
		}
		changed[dir] = append(changed[dir], path.Base(e.Path))
	}
	dirs := make([]string, 0, len(changed))
	for dir := range changed {
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs)
	var findings []Finding
	for _, dir := range dirs {
		if tested[dir] {
			continue
		}
		pkg := module
		if dir != "." {
			pkg = module + "/" + dir
		}
		floor, ok := floors[pkg]
		if !ok {
			continue
		}
		findings = append(findings, Finding{
			Severity: SeverityWarn,
			Rule:     coverageRule,
			File:     dir + "/",
			Detail: fmt.Sprintf("%s gains code and this commit stages no test there, and the package's coverage floor is %.1f%%; "+
				"coverage counts only its own tests, so run make cover-changed before committing", strings.Join(changed[dir], ", "), floor),
		})
	}
	return findings
}

// addsCode reports whether the commit adds a line to path that is neither
// blank nor a comment. A file whose added lines cannot be read counts as
// adding code, so the warning errs toward showing.
func addsCode(path string, added func(string) ([]addedLine, error)) bool {
	lines, err := added(path)
	if err != nil {
		return true
	}
	for _, l := range lines {
		t := strings.TrimSpace(l.Text)
		if t != "" && !strings.HasPrefix(t, "//") {
			return true
		}
	}
	return false
}
