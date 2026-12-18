// Package collection: the size an external Collection's program declares for
// each method, which decides how much it may use while it runs.
package collection

import "fmt"

// Size is how much an external Collection's program may use while it runs one
// method: memory, threads, the largest file it writes and its scratch space.
// The loader holds the program to the numbers each size stands for, and the
// person approving a build sees them and may approve another size. A built-in
// method runs inside The Pleiades and leaves Size empty.
type Size string

const (
	// SizeSmall is the default, and what an empty Size means.
	SizeSmall Size = "S"
	// SizeMedium is for a program that holds a large index or document set.
	SizeMedium Size = "M"
	// SizeLarge is for a program that builds a large model in memory.
	SizeLarge Size = "L"
	// SizeExtraLarge has no numbers of its own: the person approving the build
	// sets them, and the program does not run until they have.
	SizeExtraLarge Size = "XL"
)

// Sizes is every Size, smallest first.
var Sizes = []Size{SizeSmall, SizeMedium, SizeLarge, SizeExtraLarge}

// OrDefault is s, or SizeSmall when s is empty.
func (s Size) OrDefault() Size {
	if s == "" {
		return SizeSmall
	}
	return s
}

// checkSize refuses a Size that is not empty or one of Sizes.
func checkSize(d Descriptor) error {
	switch d.Manifest.Size {
	case "", SizeSmall, SizeMedium, SizeLarge, SizeExtraLarge:
		return nil
	}
	return fmt.Errorf("collection: %q declares size %q; a size is one of S, M, L or XL", d.Name, d.Manifest.Size)
}
