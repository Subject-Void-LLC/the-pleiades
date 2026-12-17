// Command covdiff names the lines a branch adds that no test in their own
// package runs, file and line, so a coverage floor missed by a tenth of a
// percent reads as the place to write a test rather than as a number.
//
// It reads a statement profile that testgate -full -coverprofile wrote, so the
// tests run once, under testgate's memory policy and output masking, and
// covdiff itself runs none. It compares the working tree (committed, staged,
// unstaged and untracked Go files) with where HEAD left the base and reports
// each added line inside a block the profile counts zero times. Coverage is
// per package, as the floors in coverage-floor.json are: a line another
// package's tests run still counts as unreached here, because it counts as
// unreached there. A file the profiled build did not compile (another
// operating system, another build tag) has no blocks, so it is not measured
// either way.
//
// It reports and exits 0; -fail exits 1 when it names a line. A profile or a
// diff it cannot read exits 1.
//
// Usage:
//
//	go run ./tools/covdiff [-base origin/main] [-json] [-fail] profile
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func main() {
	os.Exit(realMain(".", os.Args[1:], os.Stdout, os.Stderr))
}

// report is what covdiff found, and what -json prints.
type report struct {
	// Base is the ref the branch was compared with.
	Base string `json:"base"`
	// Profile is the coverage profile read.
	Profile string `json:"profile"`
	// Unreached are the added lines no test in their package runs, by file
	// and run of lines.
	Unreached []span `json:"unreached"`
	// Lines is how many added lines Unreached holds.
	Lines int `json:"lines"`
}

// realMain is the command run in the module at root, returning its exit
// status.
func realMain(root string, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("covdiff", flag.ContinueOnError)
	flags.SetOutput(stderr)
	base := flags.String("base", "origin/main", "the ref the branch will merge into; lines are compared with its merge base")
	asJSON := flags.Bool("json", false, "print the report as one JSON document")
	fail := flags.Bool("fail", false, "exit 1 when an added line is unreached")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 1 {
		fmt.Fprintln(stderr, "covdiff: name one coverage profile (testgate -full -coverprofile)")
		return 2
	}
	if strings.HasPrefix(*base, "-") {
		fmt.Fprintf(stderr, "covdiff: -base %q is not a ref\n", *base)
		return 2
	}
	rep, err := measure(root, *base, flags.Arg(0))
	if err != nil {
		fmt.Fprintln(stderr, "covdiff:", err)
		return 1
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			fmt.Fprintln(stderr, "covdiff:", err)
			return 1
		}
	} else {
		printText(stdout, rep)
	}
	if *fail && rep.Lines > 0 {
		return 1
	}
	return 0
}

// printText writes the report for a person.
func printText(w io.Writer, rep report) {
	if rep.Lines == 0 {
		fmt.Fprintf(w, "covdiff: no line the branch adds sits in a block its package's tests leave unrun (against %s; files this build did not compile are not measured)\n", rep.Base)
		return
	}
	fmt.Fprintf(w, "covdiff: %d added line(s) that no test in their own package runs (against %s):\n", rep.Lines, rep.Base)
	for _, s := range rep.Unreached {
		fmt.Fprintf(w, "  %s\n", s)
	}
}

// measure reads the profile and returns the added lines it leaves unreached.
func measure(root, base, profile string) (report, error) {
	mergeBase, err := output(root, "git", "merge-base", "HEAD", base)
	if err != nil {
		return report{}, fmt.Errorf("finding where HEAD left %s: %w", base, err)
	}
	added, err := addedLines(root, strings.TrimSpace(mergeBase))
	if err != nil {
		return report{}, err
	}
	module, err := output(root, "go", "list", "-m")
	if err != nil {
		return report{}, err
	}
	raw, err := os.ReadFile(profile) // #nosec G304 -- the profile path its caller names, written by testgate
	if err != nil {
		return report{}, err
	}
	blocks, err := parseProfile(string(raw), strings.TrimSpace(module))
	if err != nil {
		return report{}, err
	}
	spans := unreached(added, blocks)
	rep := report{Base: base, Profile: profile, Unreached: spans}
	for _, s := range spans {
		rep.Lines += s.End - s.Start + 1
	}
	if rep.Unreached == nil {
		rep.Unreached = []span{}
	}
	return rep, nil
}

// addedLines maps each Go file, repo-relative, to the lines the working tree
// adds to it since mergeBase: tracked files through a zero-context diff, and
// every line of an untracked one.
func addedLines(root, mergeBase string) (map[string]map[int]bool, error) {
	// The prefixes are pinned, since diff.noprefix or diff.mnemonicPrefix in
	// a developer's configuration would otherwise change every header.
	diff, err := output(root, "git", "diff", "-U0", "--no-renames", "--no-color", "--no-ext-diff",
		"--src-prefix=a/", "--dst-prefix=b/", mergeBase, "--", "*.go")
	if err != nil {
		return nil, err
	}
	added, err := parseDiff(diff)
	if err != nil {
		return nil, err
	}
	untracked, err := output(root, "git", "ls-files", "-z", "--others", "--exclude-standard", "--", "*.go")
	if err != nil {
		return nil, err
	}
	for _, name := range strings.Split(untracked, "\x00") {
		if name == "" {
			continue
		}
		full := filepath.Join(root, filepath.FromSlash(name))
		// Only a regular file is read: a link to a pipe would never end.
		if info, err := os.Lstat(full); err != nil || !info.Mode().IsRegular() {
			continue
		}
		body, err := os.ReadFile(full) // #nosec G304 -- a regular file git listed inside this checkout
		if err != nil {
			return nil, err
		}
		lines := map[int]bool{}
		for i := range strings.Count(strings.TrimSuffix(string(body), "\n"), "\n") + 1 {
			lines[i+1] = true
		}
		added[name] = lines
	}
	return added, nil
}

// output runs name with args in dir and returns its standard output; a
// failure carries its standard error.
func output(dir, name string, args ...string) (string, error) {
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
