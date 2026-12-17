//go:build !linux

// Nothing to try where programs are never confined.
package main

import "github.com/Subject-Void-LLC/the-pleiades/pkg/sdk"

// tryCalls does nothing off Linux.
func tryCalls(sdk.RunbookContext, map[string]any) error { return nil }
