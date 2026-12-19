// Package a: a fixture of tools/testgate's session test, printing the
// testcontainers session this test binary is in.
package a

import (
	"fmt"
	"testing"

	"github.com/testcontainers/testcontainers-go"
)

// TestSession prints the session, which the caller compares across packages.
func TestSession(*testing.T) {
	fmt.Println("SESSION", testcontainers.SessionID())
}
