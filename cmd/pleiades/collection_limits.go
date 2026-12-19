// The sizes a person approves an external Collection's methods at.
package main

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Subject-Void-LLC/the-pleiades/internal/loader"
	"github.com/Subject-Void-LLC/the-pleiades/internal/termsafe"
	"github.com/Subject-Void-LLC/the-pleiades/pkg/collection"
	"github.com/Subject-Void-LLC/the-pleiades/pkg/external"
)

// methodLimits is the size chosen for each method named by --size or --limits.
type methodLimits map[string]loader.Limits

// add records l for the method named before the first "=" in s, refusing a
// method named twice.
func (m methodLimits) add(s string, parse func(string) (loader.Limits, error)) error {
	method, value, ok := strings.Cut(s, "=")
	if !ok || method == "" {
		return fmt.Errorf("%q is not <method>=<value>", s)
	}
	if _, dup := m[method]; dup {
		return fmt.Errorf("method %q is given a size twice", method)
	}
	l, err := parse(value)
	if err != nil {
		return fmt.Errorf("method %q: %w", method, err)
	}
	m[method] = l
	return nil
}

// sizeFlag is --size <method>=S|M|L.
type sizeFlag struct{ m methodLimits }

// String is the flag's empty default.
func (sizeFlag) String() string { return "" }

// Set records one --size.
func (f sizeFlag) Set(s string) error {
	return f.m.add(s, func(v string) (loader.Limits, error) {
		size := collection.Size(v)
		if _, err := loader.LimitsOf(size); err != nil || v == "" {
			return loader.Limits{}, fmt.Errorf("size %q: --size takes S, M or L; XL is given with --limits", v)
		}
		return loader.Limits{Size: size}, nil
	})
}

// limitsFlag is --limits <method>=memory=<bytes>,threads=<count>,file=<bytes>.
type limitsFlag struct{ m methodLimits }

// String is the flag's empty default.
func (limitsFlag) String() string { return "" }

// Set records one --limits.
func (f limitsFlag) Set(s string) error { return f.m.add(s, loader.ParseLimits) }

// earlierChoice is the sizes already approved for this build of program, so
// approving it again without --size or --limits keeps them rather than
// dropping them to what each method declares. It is empty when there are none
// or the list cannot be read, which Approve then reports.
func earlierChoice(dir, program, digest string) methodLimits {
	approvals, err := loader.ReadApprovals(dir)
	if err != nil {
		return methodLimits{}
	}
	for _, a := range approvals {
		if a.Program == program && a.Digest == digest && len(a.Limits) > 0 {
			return maps.Clone(methodLimits(a.Limits))
		}
	}
	return methodLimits{}
}

// against checks the chosen sizes against what the build describes, and
// returns what the approval records: only the methods run at another size
// than they declare, or declared XL. It refuses a size for a method the
// build does not provide, and an XL method with no limits.
func (m methodLimits) against(desc external.Description) (methodLimits, error) {
	declared := map[string]collection.Size{}
	var problems []error
	for _, method := range desc.Methods {
		size := method.Manifest.Size.OrDefault()
		// The program's own text, read before anything has validated it.
		if _, err := loader.LimitsOf(size); err != nil && size != collection.SizeExtraLarge {
			problems = append(problems, fmt.Errorf("method %q declares size %q; a size is one of S, M, L or XL", termsafe.EscapeLine(method.Name), termsafe.EscapeLine(string(size))))
		}
		declared[method.Name] = size
	}
	for _, name := range slices.Sorted(maps.Keys(m)) {
		if _, ok := declared[name]; !ok {
			problems = append(problems, fmt.Errorf("--size or --limits names %q, which this build does not provide", termsafe.EscapeLine(name)))
		}
	}
	recorded := methodLimits{}
	for name, size := range declared {
		l, ok := m[name]
		switch {
		case !ok && size == collection.SizeExtraLarge:
			problems = append(problems, fmt.Errorf("method %q declares size XL, which has no numbers of its own: give them with --limits %s=memory=<bytes>,threads=<count>,file=<bytes>", termsafe.EscapeLine(name), termsafe.EscapeLine(name)))
		case ok && (l.Size != size || size == collection.SizeExtraLarge):
			recorded[name] = l
		}
	}
	return recorded, errors.Join(problems...)
}

// orNil is m, or nil when it is empty, so an approval at every declared size
// records no limits at all.
func (m methodLimits) orNil() map[string]loader.Limits {
	if len(m) == 0 {
		return nil
	}
	return m
}

// sizeLine says what size a method runs at: the one it declares, or the one
// chosen and the one it declared, with the numbers each stands for.
func sizeLine(name string, declared collection.Size, chosen methodLimits) string {
	declared = declared.OrDefault()
	describe := func(size collection.Size) string {
		l, err := loader.LimitsOf(size)
		if err != nil {
			return termsafe.EscapeLine(string(size)) + ", limits set at approval"
		}
		return l.String()
	}
	if l, ok := chosen[name]; ok {
		if l.Size != collection.SizeExtraLarge {
			l, _ = loader.LimitsOf(l.Size)
		}
		if l.Size == declared {
			return l.String()
		}
		return fmt.Sprintf("%s (it declares %s)", l, termsafe.EscapeLine(string(declared)))
	}
	return describe(declared)
}
