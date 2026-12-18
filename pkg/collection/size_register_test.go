// Package collection_test: Register holds a method to a size it can be given.
package collection_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Subject-Void-LLC/the-pleiades/pkg/collection"
	"github.com/Subject-Void-LLC/the-pleiades/pkg/inventory"
	"github.com/Subject-Void-LLC/the-pleiades/pkg/sdk"
)

// TestRegister_RefusesAnUnknownSize: Register refuses a method declaring a
// size that is not one of the four, and registers one declaring M.
func TestRegister_RefusesAnUnknownSize(t *testing.T) {
	t.Cleanup(collection.SnapshotForTest())
	run := func(context.Context, sdk.RunbookContext, inventory.InventoryItem, map[string]any) (collection.Result, error) {
		return collection.Result{}, nil
	}
	sized := func(name string, size collection.Size) collection.Descriptor {
		return collection.Descriptor{Name: name, Manifest: collection.Manifest{
			Status: collection.StatusImplemented, Reversibility: collection.Reversibility{ReadOnly: true, Notes: "Reading is not changing."},
			Size: size,
		}, Invoke: run}
	}
	if err := collection.Register(sized("sizetest.huge", "XXL")); err == nil || !strings.Contains(err.Error(), "one of S, M, L or XL") {
		t.Errorf("Register at XXL = %v, want it refused", err)
	}
	if err := collection.Register(sized("sizetest.medium", collection.SizeMedium)); err != nil {
		t.Errorf("Register at M = %v, want it registered", err)
	}
}
