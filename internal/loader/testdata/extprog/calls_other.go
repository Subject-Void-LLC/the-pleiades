//go:build !linux

// Nothing to try where programs are never confined.
package main

import (
	"context"

	"github.com/Subject-Void-LLC/the-pleiades/pkg/collection"
	"github.com/Subject-Void-LLC/the-pleiades/pkg/inventory"
	"github.com/Subject-Void-LLC/the-pleiades/pkg/sdk"
)

// tryCalls does nothing off Linux.
func tryCalls(sdk.RunbookContext, map[string]any) error { return nil }

// grow does nothing off Linux, where programs are held to no size.
func grow(context.Context, sdk.RunbookContext, inventory.InventoryItem, map[string]any) (collection.Result, error) {
	return collection.Result{}, nil
}
