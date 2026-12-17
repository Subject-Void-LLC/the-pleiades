// Holds ReaperImage to the image testcontainers really starts.
package testsupport_test

import (
	"testing"

	"github.com/testcontainers/testcontainers-go"

	"github.com/Subject-Void-LLC/the-pleiades/internal/testsupport"
)

// TestReaperImageIsTheOneStarted fails when a testcontainers upgrade starts
// another reaper than the one CI fetches and caches.
func TestReaperImageIsTheOneStarted(t *testing.T) {
	if testsupport.ReaperImage != testcontainers.ReaperDefaultImage {
		t.Errorf("ReaperImage = %s, but testcontainers starts %s; change the constant", testsupport.ReaperImage, testcontainers.ReaperDefaultImage)
	}
}
