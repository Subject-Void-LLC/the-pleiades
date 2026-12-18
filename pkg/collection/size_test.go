// Package collection: tests of the size a method declares.
package collection

import (
	"strings"
	"testing"
)

// TestCheckSize_RefusesAnUnknownSize holds a declared size to the four names,
// with empty taken as the default.
func TestCheckSize_RefusesAnUnknownSize(t *testing.T) {
	for _, s := range append([]Size{""}, Sizes...) {
		if err := checkSize(Descriptor{Name: "acme.run", Manifest: Manifest{Size: s}}); err != nil {
			t.Errorf("size %q: %v", s, err)
		}
	}
	for _, s := range []Size{"s", "XXL", "small", " M"} {
		err := checkSize(Descriptor{Name: "acme.run", Manifest: Manifest{Size: s}})
		if err == nil || !strings.Contains(err.Error(), "one of S, M, L or XL") {
			t.Errorf("size %q: %v, want a refusal", s, err)
		}
	}
	if SizeSmall.OrDefault() != SizeSmall || Size("").OrDefault() != SizeSmall || SizeLarge.OrDefault() != SizeLarge {
		t.Error("OrDefault does not default an empty size to S alone")
	}
}
