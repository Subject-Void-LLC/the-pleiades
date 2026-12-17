// The puller against a real Docker daemon: an image that does not exist is
// retried and then named, never reported as pulled.
package main

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/Subject-Void-LLC/the-pleiades/internal/testsupport"
)

// TestPullAll_NamesAnImageThatNeverArrived proves a failed pull is retried
// and then reported by name. The waits are shortened for the test; the
// image cannot exist, so no registry can answer it.
func TestPullAll_NamesAnImageThatNeverArrived(t *testing.T) {
	daemon := exec.Command("docker", "info").Run()
	testsupport.Require(t, "docker", daemon == nil, "no Docker daemon answered docker info")
	saved := pullBackoff
	pullBackoff = []time.Duration{time.Millisecond}
	t.Cleanup(func() { pullBackoff = saved })

	image := "pleiades-test-nonexistent/never-published:0.0.0"
	err := pullAll([]string{image})
	if err == nil || !strings.Contains(err.Error(), image) {
		t.Fatalf("err = %v, want it to name %s", err, image)
	}
}

// TestTryAll_CountsWhatDidNotArriveAndFailsNothing is the first pass at a
// mirror: an image it cannot get is counted, once and without a retry, and
// left to pullAll. It holds with no Docker daemon too, where nothing arrives.
func TestTryAll_CountsWhatDidNotArriveAndFailsNothing(t *testing.T) {
	image := "pleiades-test-nonexistent/never-published:0.0.0"
	var log bytes.Buffer
	tryAll([]string{image}, &log)
	if !strings.Contains(log.String(), "1 of 1 image(s) did not arrive on the first pass") {
		t.Errorf("log = %q, want the count of what is missing", log.String())
	}
	if got := absentFrom([]string{image}); len(got) != 1 || got[0] != image {
		t.Errorf("absentFrom = %v, want the image that does not exist", got)
	}
}
