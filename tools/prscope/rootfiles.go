// The files no package sits above, and which packages a change to one selects.
package main

import (
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"
)

// rootFileReaders maps a file at the module's root, or a directory of such
// files, to the packages whose tests read it. Without an entry a change to
// one selects nothing, and the test that holds it to the code runs only in
// CI. A package the module lacks is passed over, so a scratch module in a
// test needs none of them.
var rootFileReaders = map[string][]string{
	"go.mod":             {"cmd/pleiades", "internal/forge/externalscaffold"},
	"docker-compose.yml": {"internal/testsupport", "internal/setup", "cmd/controller"},
	"Dockerfile.*":       {"internal/testsupport", "pkg/imagepin", "cmd/controller"},
	".dockerignore":      {"internal/testsupport"},
	".github/*/*":        {"tools/branchci", "internal/buildinfo", "internal/testsupport/need"},
	".github/*/*/*":      {"tools/branchci"},
	"Makefile":           {"tools/testgate", "tools/coverage-check", "tools/gosec-check"},
}

// addRootFileReaders adds to found the packages whose tests read a changed
// root file.
func addRootFileReaders(files []string, packages map[string]string, found map[string]bool) {
	for _, file := range files {
		for pattern, readers := range rootFileReaders {
			if ok, _ := path.Match(pattern, file); !ok {
				continue
			}
			for _, dir := range readers {
				if ip, ok := packages[dir]; ok {
					found[ip] = true
				}
			}
		}
	}
}

// goModFile is the part of go mod edit -json's output prscope compares.
type goModFile struct {
	Go        string
	Toolchain string
	Require   []struct{ Path, Version string }
	Replace   []struct {
		Old, New struct{ Path, Version string }
	}
}

// versions maps each module f requires or replaces to what it resolves to.
func (f goModFile) versions() map[string]string {
	out := map[string]string{}
	for _, r := range f.Require {
		out[r.Path] += "require " + r.Version + ";"
	}
	for _, r := range f.Replace {
		out[r.Old.Path] += "replace " + r.Old.Version + " " + r.New.Path + " " + r.New.Version + ";"
	}
	return out
}

// addGoModUsers adds to found the packages a changed go.mod can break: every
// package when the Go release moved, and otherwise each one importing from a
// module whose version did. It returns what it selected by, for the notice,
// or "" when go.mod did not change.
//
// A branch that only upgraded modules used to test three packages and get its
// receipt. One such upgrade dropped DSA keys from SSH, and pkg/remoteexec's
// own test of them never ran here (FAILURE_PATTERNS 1383).
func addGoModUsers(root, mergeBase string, files []string, imports map[string][]string, found map[string]bool) (string, error) {
	changed := false
	for _, file := range files {
		changed = changed || file == "go.mod"
	}
	if !changed {
		return "", nil
	}
	before, err := run(root, "git", "show", mergeBase+":go.mod")
	if err != nil {
		return "", err
	}
	was, err := parseGoMod(root, before)
	if err != nil {
		return "", err
	}
	now, err := parseGoMod(root, "")
	if err != nil {
		return "", err
	}
	if was.Go != now.Go || was.Toolchain != now.Toolchain {
		for ip := range imports {
			found[ip] = true
		}
		return "the Go release", nil
	}
	old, current := was.versions(), now.versions()
	var moved []string
	for module, version := range current {
		if old[module] != version {
			moved = append(moved, module)
		}
	}
	for module := range old {
		if _, ok := current[module]; !ok {
			moved = append(moved, module)
		}
	}
	sort.Strings(moved)
	for ip, deps := range imports {
		for _, dep := range deps {
			for _, module := range moved {
				if dep == module || strings.HasPrefix(dep, module+"/") {
					found[ip] = true
				}
			}
		}
	}
	return strings.Join(moved, ", "), nil
}

// parseGoMod reads the go.mod at root, or text when it is not empty, through
// the go command, so no second parser of the format lives here.
func parseGoMod(root, text string) (goModFile, error) {
	var f goModFile
	args := []string{"mod", "edit", "-json"}
	if text != "" {
		file, remove, err := tempGoMod(text)
		if err != nil {
			return f, err
		}
		defer remove()
		args = append(args, file)
	}
	out, err := run(root, "go", args...)
	if err != nil {
		return f, err
	}
	if err := json.Unmarshal([]byte(out), &f); err != nil {
		return f, fmt.Errorf("reading go mod edit's output: %w", err)
	}
	return f, nil
}
