// Tests for what a changed go.mod and the other root files select.
package main

import (
	"path/filepath"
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
