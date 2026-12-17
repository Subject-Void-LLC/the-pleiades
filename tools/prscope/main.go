// Command prscope prints the packages a branch changes, one import path per
// line, for `make pr-check`: every package holding a file that differs from
// where the branch left its base, committed, staged, unstaged or untracked.
//
// A changed file belongs to the nearest directory at or above it that is a
// package, so a fixture under testdata, or a JSON file a package embeds
// from a subdirectory with no Go files of its own, names the package that
// reads it. A file no package sits above names the packages whose tests read
// it (rootfiles.go); docs/ and the rest name nothing, since pr-check's static
// checks and its always-run guards read those. A changed go.mod also names
// every package that reaches a module whose version moved, and every package
// of all when the Go release did.
//
// Some changes also name packages they do not touch, each said on standard
// error. Every package that imports a changed one directly, its tests
// included, runs too, since a consumer's assertion about the old behavior
// otherwise breaks only in CI (FAILURE_PATTERNS 631); importers of
// importers do not, since a change to a shared package reaches most of the
// module that way, and CI's own jobs test it all. And a change that can
// alter what validation decides about an existing runbook adds the
// packages that validate and run those runbooks, cmd/pleiades first
// (census.go).
//
// With -direct it prints only the packages holding a changed file, none of
// the others above: `make cover-changed` measures each changed package's
// own coverage, which an importer's tests or the census cannot move.
//
// A rename names both its old path and its new one, so a file moved out of
// a package still selects that package, and paths are read NUL-separated,
// so one holding a space or a character git would quote still matches.
//
// Usage:
//
//	go run ./tools/prscope [-base origin/main] [-direct]
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

func main() {
	os.Exit(realMain(".", os.Args[1:], os.Stdout, os.Stderr))
}

// realMain is the command run in the module at root, returning its exit
// status: 0 with the packages printed, 1 when they cannot be found, 2 for
// a flag it does not know.
func realMain(root string, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("prscope", flag.ContinueOnError)
	flags.SetOutput(stderr)
	base := flags.String("base", "origin/main", "the ref the branch will merge into; files are compared with its merge base")
	direct := flags.Bool("direct", false, "print only the packages holding a changed file: no importers, root-file readers, go.mod users or census")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *direct {
		pkgs, err := directPackages(root, *base)
		if err != nil {
			fmt.Fprintln(stderr, "prscope:", err)
			return 1
		}
		for _, p := range pkgs {
			fmt.Fprintln(stdout, p)
		}
		return 0
	}
	pkgs, importers, trigger, err := changedPackages(root, *base)
	if err != nil {
		fmt.Fprintln(stderr, "prscope:", err)
		return 1
	}
	if len(importers) > 0 {
		fmt.Fprintf(stderr, "prscope: %d package(s) import a changed one, so they run too (FAILURE_PATTERNS 631): %s\n", len(importers), strings.Join(importers, ", "))
	}
	if trigger != "" {
		fmt.Fprintf(stderr, "prscope: %s changes what validation decides, so %s run too (FAILURE_PATTERNS 559)\n", trigger, strings.Join(censusPackages, ", "))
	}
	for _, p := range pkgs {
		fmt.Fprintln(stdout, p)
	}
	return 0
}

// changedPackages is every package of the module at root holding a file
// that differs from the merge base of HEAD and base, every package that
// imports one of those directly, and the census packages when a changed
// file triggers them, sorted. The second result is the importers it added
// that no file of theirs changed, sorted, and the third names the file
// that triggered the census.
func changedPackages(root, base string) ([]string, []string, string, error) {
	c, err := readChanges(root, base)
	if err != nil {
		return nil, nil, "", err
	}
	found := c.owners()
	importers := addImporters(found, c.imports)
	addRootFileReaders(c.files, c.packages, found)
	moved, err := addGoModUsers(root, c.mergeBase, c.files, c.imports, found)
	if err != nil {
		return nil, nil, "", err
	}
	if moved != "" {
		fmt.Fprintf(os.Stderr, "prscope: go.mod moved %s, so every package using it runs too (FAILURE_PATTERNS 1383)\n", moved)
	}
	trigger, err := addCensus(c.files, c.packages, found)
	if err != nil {
		return nil, nil, "", err
	}
	return sortedKeys(found), importers, trigger, nil
}

// directPackages is every package of the module at root holding a file that
// differs from the merge base of HEAD and base, and nothing else, sorted.
func directPackages(root, base string) ([]string, error) {
	c, err := readChanges(root, base)
	if err != nil {
		return nil, err
	}
	return sortedKeys(c.owners()), nil
}

// changes is what the branch changes: the merge base, every changed or
// untracked file, and the module's packages by directory and their imports.
type changes struct {
	mergeBase string
	files     []string
	packages  map[string]string
	imports   map[string][]string
}

// owners maps the import path of each package holding a changed file, the
// nearest package directory at or above the file, to true.
func (c changes) owners() map[string]bool {
	found := map[string]bool{}
	for _, file := range c.files {
		for dir := path.Dir(file); ; dir = path.Dir(dir) {
			if ip, ok := c.packages[dir]; ok {
				found[ip] = true
				break
			}
			if dir == "." || dir == "/" {
				break
			}
		}
	}
	return found
}

// sortedKeys returns the keys of set, sorted.
func sortedKeys(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// readChanges reads what the branch at root changes against base.
func readChanges(root, base string) (changes, error) {
	mergeBase, err := run(root, "git", "merge-base", "HEAD", base)
	if err != nil {
		return changes{}, fmt.Errorf("finding where HEAD left %s: %w", base, err)
	}
	// --no-renames prints a rename's old path beside its new one, and -z
	// prints each path raw, NUL-terminated, where git would otherwise quote
	// one holding a space or a non-ASCII character.
	tracked, err := run(root, "git", "diff", "--name-only", "--no-renames", "-z", strings.TrimSpace(mergeBase))
	if err != nil {
		return changes{}, err
	}
	untracked, err := run(root, "git", "ls-files", "-z", "--others", "--exclude-standard")
	if err != nil {
		return changes{}, err
	}
	packages, imports, err := modulePackages(root)
	if err != nil {
		return changes{}, err
	}
	var files []string
	for _, file := range strings.Split(tracked+"\x00"+untracked, "\x00") {
		if file != "" {
			files = append(files, file)
		}
	}
	return changes{mergeBase: strings.TrimSpace(mergeBase), files: files, packages: packages, imports: imports}, nil
}

// addImporters adds to found every package that imports one already in it
// directly, in its own code or its tests (imports maps each package to
// those it imports), and returns the ones it added, sorted. Only the
// packages found before it ran are followed, so an importer's importers
// are not added.
func addImporters(found map[string]bool, imports map[string][]string) []string {
	var added []string
	for pkg, deps := range imports {
		if found[pkg] {
			continue
		}
		for _, dep := range deps {
			if dep != pkg && found[dep] {
				added = append(added, pkg)
				break
			}
		}
	}
	for _, pkg := range added {
		found[pkg] = true
	}
	sort.Strings(added)
	return added
}

// modulePackages maps each package directory of the module at root,
// slash-separated and relative to root, to its import path, and each
// package's import path to what it imports, its tests' imports included,
// under the integration tag CI's test tiers build with.
func modulePackages(root string) (map[string]string, map[string][]string, error) {
	out, err := run(root, "go", "list", "-tags", "integration", "-f",
		"{{.Dir}}\t{{.ImportPath}}\t{{join .Imports \" \"}} {{join .TestImports \" \"}} {{join .XTestImports \" \"}}", "./...")
	if err != nil {
		return nil, nil, err
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, nil, err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	packages := map[string]string{}
	imports := map[string][]string{}
	for _, line := range strings.Split(out, "\n") {
		// A package with no imports ends its line in a tab and spaces, which
		// trimming would take with it, so only the third field is optional.
		fields := strings.SplitN(line, "\t", 3)
		if len(fields) < 2 {
			continue
		}
		dir, ip := fields[0], fields[1]
		if len(fields) == 3 {
			imports[ip] = strings.Fields(fields[2])
		}
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			dir = resolved
		}
		rel, err := filepath.Rel(abs, dir)
		if err != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		packages[filepath.ToSlash(rel)] = ip
	}
	return packages, imports, nil
}

// tempGoMod writes text to a go.mod in a directory of its own and returns its
// path and what removes it.
func tempGoMod(text string) (string, func(), error) {
	dir, err := os.MkdirTemp("", "prscope")
	if err != nil {
		return "", nil, err
	}
	remove := func() { _ = os.RemoveAll(dir) }
	file := filepath.Join(dir, "go.mod")
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		remove()
		return "", nil, err
	}
	return file, remove, nil
}

// run runs name with args in dir and returns its standard output; a
// failure carries its standard error.
func run(dir, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...) // #nosec G204 -- fixed programs (git, go) with arguments this command builds
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return "", fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
		}
		return "", fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return string(out), nil
}
