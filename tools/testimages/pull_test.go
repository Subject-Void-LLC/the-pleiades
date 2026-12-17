// The puller against a real Docker daemon: an image that does not exist is
// retried and then named, never reported as pulled.
package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Subject-Void-LLC/the-pleiades/internal/testsupport"
	"github.com/Subject-Void-LLC/the-pleiades/internal/testsupport/need"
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
	if got := absentFrom(lock{}, []string{image}); len(got) != 1 || got[0] != image {
		t.Errorf("absentFrom = %v, want the image that does not exist", got)
	}
}

// fakeDocker puts a stand-in for docker first on PATH: an engine kept in a
// directory, one file per reference holding its image ID, and a registry that
// serves only what REGISTRY names. It needs no network, so the fast tier does
// not fail when Docker Hub refuses a runner; CI's own pull step is the proof
// against a real engine, since -pull fails unless each tag ends on its digest.
func fakeDocker(t *testing.T, registry string) (held func(ref, id string)) {
	t.Helper()
	need.POSIXShell(t)
	dir, store := t.TempDir(), t.TempDir()
	script := `#!/bin/sh
file() { echo "$STORE/$(echo "$1" | tr '/:@' '___')"; }
case "$1" in
pull) for served in $REGISTRY; do [ "$served" = "$3" ] && { echo "id-of-$3" > "$(file "$3")"; exit 0; }; done; exit 1 ;;
tag) cat "$(file "$2")" > "$(file "$3")" ;;
image) cat "$(file "$4")" 2> /dev/null ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o700); err != nil { // #nosec G306 -- a test's own stand-in program
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("STORE", store)
	t.Setenv("REGISTRY", registry)
	saved := pullBackoff
	pullBackoff = []time.Duration{time.Millisecond}
	t.Cleanup(func() { pullBackoff = saved })
	return func(ref, id string) {
		name := strings.NewReplacer("/", "_", ":", "_", "@", "_").Replace(ref)
		if err := os.WriteFile(filepath.Join(store, name), []byte(id+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// TestPullAll_PutsTheTagOnTheRecordedCopy covers an engine with nothing, one
// whose tag is on another copy (the lock moved), and a digest no registry
// serves, which fails even though the tag itself would pull.
func TestPullAll_PutsTheTagOnTheRecordedCopy(t *testing.T) {
	const image = "nats:2.10"
	held := lock{image: digestA}
	exact := held.exact(image)
	t.Run("nothing held", func(t *testing.T) {
		fakeDocker(t, exact)
		if err := pullAll(held, []string{image}); err != nil || imageID(image) != "id-of-"+exact {
			t.Fatalf("the tag is on %q, %v; want the recorded copy", imageID(image), err)
		}
	})
	t.Run("an older copy under the tag", func(t *testing.T) {
		hold := fakeDocker(t, exact)
		hold(image, "an-older-copy")
		if absent := absentFrom(held, []string{image}); len(absent) != 1 {
			t.Fatal("an older copy under the tag counts as the recorded one")
		}
		if err := pullAll(held, []string{image}); err != nil || imageID(image) != "id-of-"+exact {
			t.Fatalf("the tag is on %q, %v; want it moved to the recorded copy", imageID(image), err)
		}
		if absent := absentFrom(held, []string{image}); len(absent) != 0 {
			t.Errorf("the recorded copy under its tag counts as absent")
		}
	})
	t.Run("a digest no registry serves", func(t *testing.T) {
		fakeDocker(t, image)
		if err := pullAll(held, []string{image}); err == nil || !strings.Contains(err.Error(), image) {
			t.Fatalf("err = %v, want a failure naming %s instead of a pull by tag", err, image)
		}
	})
}
