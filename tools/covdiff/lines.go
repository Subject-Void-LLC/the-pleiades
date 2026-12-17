// Package main: reading a diff and a coverage profile, and where they meet.
package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// span is a run of lines in one file.
type span struct {
	File  string `json:"file"`
	Start int    `json:"start"`
	End   int    `json:"end"`
}

// String renders a span as file:line or file:start-end, which an editor opens.
func (s span) String() string {
	if s.Start == s.End {
		return fmt.Sprintf("%s:%d", s.File, s.Start)
	}
	return fmt.Sprintf("%s:%d-%d", s.File, s.Start, s.End)
}

// block is one statement block of a coverage profile.
type block struct {
	File       string
	Start, End int
	Count      int
}

// parseDiff reads a zero-context unified diff, written with the prefixes a/
// and b/, and maps each file it adds lines to, by its new path, to those
// lines' numbers. A deleted file adds nothing. A file header it cannot read (a
// path git quoted) is an error, never a file silently left out, since a file
// left out reads as one with nothing unreached.
func parseDiff(diff string) (map[string]map[int]bool, error) {
	added := map[string]map[int]bool{}
	file := ""
	for _, line := range strings.Split(diff, "\n") {
		switch {
		case strings.HasPrefix(line, "+++ "):
			header := strings.TrimSuffix(line, "\t")
			name, ok := strings.CutPrefix(header, "+++ b/")
			switch {
			case header == "+++ /dev/null":
				file = ""
			case ok:
				file = name
			default:
				return nil, fmt.Errorf("cannot read the diff header %q", line)
			}
		case strings.HasPrefix(line, "@@") && file != "":
			start, count, ok := hunkNew(line)
			if !ok || count == 0 {
				continue
			}
			if added[file] == nil {
				added[file] = map[int]bool{}
			}
			for n := start; n < start+count; n++ {
				added[file][n] = true
			}
		}
	}
	return added, nil
}

// hunkNew reads the new side of a hunk header, "@@ -12,0 +13,4 @@": its first
// line and how many lines it holds (one when the count is left out).
func hunkNew(header string) (start, count int, ok bool) {
	fields := strings.Fields(header)
	if len(fields) < 3 || !strings.HasPrefix(fields[2], "+") {
		return 0, 0, false
	}
	first, rest, has := strings.Cut(fields[2][1:], ",")
	start, err := strconv.Atoi(first)
	if err != nil {
		return 0, 0, false
	}
	count = 1
	if has {
		if count, err = strconv.Atoi(rest); err != nil {
			return 0, 0, false
		}
	}
	return start, count, true
}

// parseProfile reads a go test coverage profile, naming each block's file by
// its path in the module (module is the module's import path).
func parseProfile(profile, module string) ([]block, error) {
	var blocks []block
	for i, line := range strings.Split(profile, "\n") {
		if line == "" || strings.HasPrefix(line, "mode:") {
			continue
		}
		b, err := parseBlock(line, module)
		if err != nil {
			return nil, fmt.Errorf("coverage profile line %d: %w", i+1, err)
		}
		blocks = append(blocks, b)
	}
	return blocks, nil
}

// parseBlock reads one profile line,
// "example.com/m/pkg/f.go:12.3,14.2 2 0".
func parseBlock(line, module string) (block, error) {
	colon := strings.LastIndex(line, ":")
	if colon < 0 {
		return block{}, fmt.Errorf("no position in %q", line)
	}
	fields := strings.Fields(line[colon+1:])
	if len(fields) != 3 {
		return block{}, fmt.Errorf("want a range, a statement count and a run count in %q", line)
	}
	from, to, ok := strings.Cut(fields[0], ",")
	if !ok {
		return block{}, fmt.Errorf("no range in %q", line)
	}
	start, err := lineOf(from)
	if err != nil {
		return block{}, err
	}
	end, err := lineOf(to)
	if err != nil {
		return block{}, err
	}
	count, err := strconv.Atoi(fields[2])
	if err != nil {
		return block{}, fmt.Errorf("run count in %q: %w", line, err)
	}
	file := strings.TrimPrefix(line[:colon], module+"/")
	return block{File: file, Start: start, End: end, Count: count}, nil
}

// lineOf reads the line of a "line.column" position.
func lineOf(pos string) (int, error) {
	l, _, _ := strings.Cut(pos, ".")
	n, err := strconv.Atoi(l)
	if err != nil {
		return 0, fmt.Errorf("position %q: %w", pos, err)
	}
	return n, nil
}

// unreached returns the added lines that sit inside a block run zero times,
// as runs of consecutive lines, sorted by file and line. A block a profile
// lists more than once (one per test binary that compiled it) is unrun only
// when every copy says so.
func unreached(added map[string]map[int]bool, blocks []block) []span {
	type key struct {
		file       string
		start, end int
	}
	runs := map[key]int{}
	for _, b := range blocks {
		runs[key{b.File, b.Start, b.End}] += b.Count
	}
	hit := map[string]map[int]bool{}
	for k, count := range runs {
		b := block{File: k.file, Start: k.start, End: k.end, Count: count}
		if b.Count != 0 {
			continue
		}
		for n := b.Start; n <= b.End; n++ {
			if added[b.File][n] {
				if hit[b.File] == nil {
					hit[b.File] = map[int]bool{}
				}
				hit[b.File][n] = true
			}
		}
	}
	var spans []span
	for file, lines := range hit {
		nums := make([]int, 0, len(lines))
		for n := range lines {
			nums = append(nums, n)
		}
		sort.Ints(nums)
		cur := span{File: file, Start: nums[0], End: nums[0]}
		for _, n := range nums[1:] {
			if n == cur.End+1 {
				cur.End = n
				continue
			}
			spans = append(spans, cur)
			cur = span{File: file, Start: n, End: n}
		}
		spans = append(spans, cur)
	}
	sort.Slice(spans, func(i, j int) bool {
		if spans[i].File != spans[j].File {
			return spans[i].File < spans[j].File
		}
		return spans[i].Start < spans[j].Start
	})
	return spans
}
