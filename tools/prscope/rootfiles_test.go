// Tests for what a changed go.mod and the other root files select.
package main

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// moduleWithDependency is scratchModule plus a module of its own at dep/,
// required through a replace, that only package user imports.
func moduleWithDependency(t *testing.T) string {
	t.Helper()
	dir := scratchModule(t)
	for name, body := range map[string]string{
		"go.mod":         "module example.com/scope\n\ngo 1.22\n\nrequire example.com/dep v1.0.0\n\nreplace example.com/dep => ./dep\n",
		"dep/go.mod":     "module example.com/dep\n\ngo 1.22\n",
		"dep/sub/sub.go": "// Package sub is a fixture.\npackage sub\n",
		"user/user.go":   "// Package user imports the dependency.\npackage user\n\nimport _ \"example.com/dep/sub\"\n",
	} {
		write(t, dir, name, body)
	}
	git(t, dir, "add", ".")
	git(t, dir, "-c", "user.name=scope", "-c", "user.email=scope@example.com", "commit", "-q", "-m", "a dependency")
	git(t, dir, "branch", "-f", "main", "HEAD")
	return dir
}

// TestChangedPackages_AMovedModuleNamesItsImporters changes one module's
// version and nothing else. It selected no package at all, which is how an
// upgrade that dropped DSA keys got a receipt (FAILURE_PATTERNS 1383).
func TestChangedPackages_AMovedModuleNamesItsImporters(t *testing.T) {
	dir := moduleWithDependency(t)
	write(t, dir, "go.mod", "module example.com/scope\n\ngo 1.22\n\nrequire example.com/dep v1.1.0\n\nreplace example.com/dep => ./dep\n")
	got, _, _, err := changedPackages(dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	if want := "example.com/scope/user"; strings.Join(got, " ") != want {
		t.Errorf("changed packages = %v, want %s", got, want)
	}
}

// TestChangedPackages_AnIndirectModuleNamesWhoReachesIt moves a module that
// no package here imports: only another module does. The package importing
// that one, in its tests alone, runs the moved code and is selected; the one
// importing neither is not.
func TestChangedPackages_AnIndirectModuleNamesWhoReachesIt(t *testing.T) {
	dir := moduleWithDependency(t)
	const mod = "module example.com/scope\n\ngo 1.22\n\nrequire (\n\texample.com/dep v1.0.0\n\texample.com/deep %s // indirect\n)\n\n" +
		"replace example.com/dep => ./dep\n\nreplace example.com/deep => ./deep\n"
	for name, body := range map[string]string{
		"go.mod":            strings.ReplaceAll(mod, "%s", "v1.0.0"),
		"deep/go.mod":       "module example.com/deep\n\ngo 1.22\n",
		"deep/deep.go":      "// Package deep is a fixture.\npackage deep\n",
		"dep/go.mod":        "module example.com/dep\n\ngo 1.22\n\nrequire example.com/deep v1.0.0\n",
		"dep/sub/sub.go":    "// Package sub is a fixture.\npackage sub\n\nimport _ \"example.com/deep\"\n",
		"user/user.go":      "// Package user imports the dependency in its tests.\npackage user\n",
		"user/user_test.go": "package user\n\nimport _ \"example.com/dep/sub\"\n",
	} {
		write(t, dir, name, body)
	}
	git(t, dir, "add", ".")
	git(t, dir, "-c", "user.name=scope", "-c", "user.email=scope@example.com", "commit", "-q", "-m", "a deep dependency")
	git(t, dir, "branch", "-f", "main", "HEAD")
	write(t, dir, "go.mod", strings.ReplaceAll(mod, "%s", "v1.1.0"))
	got, _, _, err := changedPackages(dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	if want := "example.com/scope/user"; strings.Join(got, " ") != want {
		t.Errorf("changed packages = %v, want %s", got, want)
	}
}

// TestRootFileReaders_CoverEveryTestThatClimbsToOne reads every test in the
// module for a quoted path that climbs to a root file and requires the
// package holding it among that file's readers, so a test added later is
// selected without anyone remembering the table. It does not see a path built
// from pieces; those rows are by hand.
func TestRootFileReaders_CoverEveryTestThatClimbsToOne(t *testing.T) {
	root := filepath.Join("..", "..")
	packages, _, err := modulePackages(root)
	if err != nil {
		t.Fatal(err)
	}
	climb := regexp.MustCompile("\"(?:\\.\\./)+([^\"]+)\"")
	checked := 0
	for dir, ip := range packages {
		files, _ := filepath.Glob(filepath.Join(root, filepath.FromSlash(dir), "*_test.go"))
		for _, file := range files {
			src, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range climb.FindAllStringSubmatch(string(src), -1) {
				target := m[1]
				info, err := os.Stat(filepath.Join(root, filepath.FromSlash(target)))
				if err != nil || info.IsDir() || alwaysRun[dir] || holdsPackage(packages, target) {
					continue
				}
				checked++
				found := map[string]bool{}
				addRootFileReaders([]string{target}, packages, found)
				if !found[ip] {
					t.Errorf("%s reads %s, and rootFileReaders does not select %s for it", file, target, dir)
				}
			}
		}
	}
	if checked == 0 {
		t.Error("no test was found reading a root file; the search is broken")
	}
}

// alwaysRun are the packages the Makefile's PR_CHECK_ALWAYS runs whatever
// changed.
var alwaysRun = map[string]bool{"internal/archtest": true, "internal/testsupport/need": true, "tools/internal/flakegate": true}

// holdsPackage reports whether a package sits at or above file's directory,
// in which case a change to it already selects that package and its importers.
func holdsPackage(packages map[string]string, file string) bool {
	for dir := path.Dir(file); dir != "."; dir = path.Dir(dir) {
		if _, ok := packages[dir]; ok {
			return true
		}
	}
	return false
}

// TestChangedPackages_AMovedGoReleaseNamesEverything changes the go line,
// which every package is compiled by.
func TestChangedPackages_AMovedGoReleaseNamesEverything(t *testing.T) {
	dir := moduleWithDependency(t)
	write(t, dir, "go.mod", "module example.com/scope\n\ngo 1.23\n\nrequire example.com/dep v1.0.0\n\nreplace example.com/dep => ./dep\n")
	got, _, _, err := changedPackages(dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	if want := "example.com/scope/a example.com/scope/b example.com/scope/c example.com/scope/user"; strings.Join(got, " ") != want {
		t.Errorf("changed packages = %v, want %s", got, want)
	}
}

// TestRootFileReaders_NameRealPackages holds every reader in the table to a
// package of this module, so one that moves is not passed over unseen.
func TestRootFileReaders_NameRealPackages(t *testing.T) {
	packages, _, err := modulePackages(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	for file, readers := range rootFileReaders {
		for _, dir := range readers {
			if _, ok := packages[dir]; !ok {
				t.Errorf("%s names %s, which is not a package here", file, dir)
			}
		}
	}
	found := map[string]bool{}
	addRootFileReaders([]string{"docker-compose.yml", "Dockerfile.runner", "docs/x.md"}, packages, found)
	if !found["github.com/Subject-Void-LLC/the-pleiades/internal/testsupport"] || !found["github.com/Subject-Void-LLC/the-pleiades/pkg/imagepin"] {
		t.Errorf("a changed compose file and Dockerfile selected %v", found)
	}
}

// TestChangedPackages_GoModEditsThatMoveNoUsedModule covers the edits that are
// not a version change: a comment selects nothing, a dropped module that
// nothing imports selects nothing, and a godebug line, which changes how
// every program here runs, selects everything.
func TestChangedPackages_GoModEditsThatMoveNoUsedModule(t *testing.T) {
	const base = "module example.com/scope\n\ngo 1.22\n\nrequire example.com/dep v1.0.0\n\nreplace example.com/dep => ./dep\n"
	for name, tc := range map[string]struct{ before, after, want string }{
		"a comment":        {base, "// Held.\n" + base, ""},
		"a dropped module": {base + "\nrequire example.com/unused v1.0.0\n", base, ""},
		"a godebug line": {base, base + "\ngodebug panicnil=1\n",
			"example.com/scope/a example.com/scope/b example.com/scope/c example.com/scope/user"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := moduleWithDependency(t)
			write(t, dir, "go.mod", tc.before)
			git(t, dir, "-c", "user.name=scope", "-c", "user.email=scope@example.com", "commit", "-q", "--allow-empty", "-a", "-m", "before")
			git(t, dir, "branch", "-f", "main", "HEAD")
			write(t, dir, "go.mod", tc.after)
			got, _, _, err := changedPackages(dir, "main")
			if err != nil {
				t.Fatal(err)
			}
			if strings.Join(got, " ") != tc.want {
				t.Errorf("changed packages = %v, want %q", got, tc.want)
			}
		})
	}
}

// TestChangedPackages_AnUnreadableOldGoModIsRefused leaves a go.mod on main
// that go cannot parse. Scoping by half a comparison would select too little,
// so it stops.
func TestChangedPackages_AnUnreadableOldGoModIsRefused(t *testing.T) {
	dir := scratchModule(t)
	good, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, dir, "go.mod", "this is not a module file\n")
	git(t, dir, "-c", "user.name=scope", "-c", "user.email=scope@example.com", "commit", "-q", "-a", "-m", "broken")
	git(t, dir, "branch", "-f", "main", "HEAD")
	write(t, dir, "go.mod", string(good))
	if _, _, _, err := changedPackages(dir, "main"); err == nil || !strings.Contains(err.Error(), "go mod edit") {
		t.Errorf("an old go.mod that does not parse: %v, want go mod edit's refusal", err)
	}
}
