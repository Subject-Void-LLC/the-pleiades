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
	err := pullAll(lock{}, []string{image})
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
	tryAll(lock{}, []string{image}, &log)
	if !strings.Contains(log.String(), "1 of 1 image(s) did not arrive on the first pass") {
		t.Errorf("log = %q, want the count of what is missing", log.String())
	}
	if got := absentFrom([]string{image}); len(got) != 1 || got[0] != image {
		t.Errorf("absentFrom = %v, want the image that does not exist", got)
	}
}

// TestPullAll_ALockedImageArrivesUnderItsTag pulls a small image by its digest
// and finds it under the tag a test would start, with the recorded digest. An
// entry whose digest no registry has fails instead of falling back to the tag.
func TestPullAll_ALockedImageArrivesUnderItsTag(t *testing.T) {
	needDocker(t)
	held, err := parseLock(readRepoFile(t, lockPath))
	if err != nil {
		t.Fatal(err)
	}
	const source = "alpine:3.20.10"
	digest, image := held[source], "alpine:pleiades-lock-test"
	if digest == "" {
		t.Fatalf("images.lock no longer holds %s; name another small image here", source)
	}
	t.Cleanup(func() { _ = exec.Command("docker", "image", "rm", image).Run() })
	if err := pullAll(lock{image: digestA}, []string{image}); err == nil {
		t.Fatal("a digest no registry has was pulled")
	}
	if err := pullAll(lock{image: digest}, []string{image}); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("docker", "image", "inspect", "--format={{.RepoDigests}}", image).Output()
	if err != nil || !strings.Contains(string(out), digest) {
		t.Fatalf("the image under the tag has digests %s (%v), want %s", out, err, digest)
	}
}
