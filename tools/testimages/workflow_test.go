// Holds the workflows to fetching images one way, and the release to the
// rules a wrong edit would drop without any run failing.
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// readRepoFile returns a file named from the module's root.
func readRepoFile(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(data), "\r\n", "\n")
}

// TestWorkflows_FetchImagesThroughTheSharedAction proves no CI job pulls
// images by itself. branch-containers had its own copy of the steps, which
// never saved the cache, and nightly another with no cache or mirror, so one
// registry's refusal failed every run (2026-12-16).
func TestWorkflows_FetchImagesThroughTheSharedAction(t *testing.T) {
	ci := readRepoFile(t, ".github/workflows/ci.yml")
	if strings.Contains(ci, "make ci-images") || strings.Contains(ci, "docker login") {
		t.Error("a job in ci.yml pulls images or logs in by itself; use ./.github/actions/test-images")
	}
	if got := strings.Count(ci, "uses: ./.github/actions/test-images"); got != 3 {
		t.Errorf("%d jobs use the shared action, want the containers, branch-containers and nightly jobs", got)
	}
	action := readRepoFile(t, ".github/actions/test-images/action.yml")
	for _, want := range []string{"https://mirror.gcr.io", "docker logout", "actions/cache/save@"} {
		if !strings.Contains(action, want) {
			t.Errorf("the shared action no longer holds %q", want)
		}
	}
	// The engine sends a Docker Hub login to a mirror too, so the token may be
	// in no step that sets one, and the login must follow the mirror's removal.
	// The removal is an empty list: a reload ignores a setting left out.
	on, off, login := strings.Index(action, `"registry-mirrors" = ["https://mirror.gcr.io"]`), strings.Index(action, `"registry-mirrors" = []`), strings.Index(action, "docker login")
	if on < 0 || on > off || off > login {
		t.Errorf("the mirror is set at %d, removed at %d and the login made at %d; want that order", on, off, login)
	}
	if step := action[:off]; strings.Contains(step[strings.Index(step, "steps:"):on], "TOKEN") {
		t.Error("the Docker Hub token reaches a step that runs before the mirror is removed")
	}
}

// TestReleaseWorkflow_ScansBuildsCleanAndPublishesOnlyATagPush holds the
// release to three rules: it scans for vulnerabilities before it builds, it
// shares no build cache, and only a pushed tag publishes (a manual run
// started on a tag is still a dry run).
func TestReleaseWorkflow_ScansBuildsCleanAndPublishesOnlyATagPush(t *testing.T) {
	release := readRepoFile(t, ".github/workflows/release.yml")
	scan, build := strings.Index(release, "govulncheck-platforms"), strings.Index(release, "run: make release\n")
	if scan < 0 || build < 0 || scan > build {
		t.Errorf("the vulnerability scan (at %d) does not come before the build (at %d)", scan, build)
	}
	if setups, uncached := strings.Count(release, "uses: ./.github/actions/setup-go"), strings.Count(release, `cache: "false"`); setups == 0 || setups != uncached {
		t.Errorf("%d of %d Go setups leave the shared build cache out, want all", uncached, setups)
	}
	if !strings.Contains(release, "if: github.event_name == 'push' && github.ref_type == 'tag'\n    needs: [build, build-fips]") {
		t.Error("the publish job does not require a pushed tag")
	}
}

// TestWorkflows_RequiredNeedsEveryJobAMergeDependsOn holds the one check the
// merge rule names to the jobs behind it, and to running when one failed: a
// skipped required check counts as passed.
func TestWorkflows_RequiredNeedsEveryJobAMergeDependsOn(t *testing.T) {
	ci := readRepoFile(t, ".github/workflows/ci.yml")
	_, job, found := strings.Cut(ci, "\n  required:\n")
	if !found {
		t.Fatal("ci.yml has no job named required")
	}
	job, _, _ = strings.Cut(job, "\n    steps:")
	if !strings.Contains(job, "needs: [ci, fast, containers, coverage, repeats]") || !strings.Contains(job, "if: always() &&") {
		t.Errorf("the required job does not wait for every job, or is skipped when one fails:\n%s", job)
	}
	// A run that skips the job must not leave a check of that name behind.
	if !strings.Contains(job, "name: ${{ github.event_name != 'schedule' && inputs.packages == '' && 'required' || 'required (not this run)' }}") {
		t.Errorf("a run that skips the required job names its check required, which GitHub takes as a pass:\n%s", job)
	}
	if _, rest, _ := strings.Cut(ci, "\n  required:\n"); !strings.Contains(rest, `jq -e 'length > 0 and all(.[]; .result == "success")'`) {
		t.Error("the required job no longer fails on every result but success")
	}
}
