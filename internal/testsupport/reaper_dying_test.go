// Holds what testcontainers does when the reaper it finds for its session is
// not running: the state a reaper is in for a moment as it exits, after its
// last connection closed and RYUK_RECONNECTION_TIMEOUT passed.
package testsupport_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"

	"github.com/Subject-Void-LLC/the-pleiades/internal/testsupport"
	"github.com/Subject-Void-LLC/the-pleiades/internal/testsupport/need"
)

// dyingReaperChild makes this test binary, re-run, the fresh process the test
// needs: one that has not yet looked for its session's reaper.
const dyingReaperChild = "PLEIADES_TEST_DYING_REAPER_CHILD"

// TestReaper_OneFoundStoppedFailsTheStartNotReplaced stops a real reaper after
// it says Started, under the name and labels testcontainers looks for, and
// then starts a container in a process of that session. testcontainers finds
// the stopped reaper and fails the start with "wait for reaper", rather than
// start a reaper of its own. Every test binary one go test starts shares one
// session, so a package that finds the last package's reaper on its way out
// fails the same way: the nightly runs of 2026-12-08, 12-14 and 12-18 failed
// internal/storage/rowlocktest with "wait for reaper" after a 60 second wait,
// a state of a reaper this test does not reproduce (a stopped one fails at
// once). testgate's -exec gives each package a session of its own, so no
// package finds another's reaper in any state. If an upgrade makes
// testcontainers replace such a reaper, this test fails.
func TestReaper_OneFoundStoppedFailsTheStartNotReplaced(t *testing.T) {
	if os.Getenv(dyingReaperChild) != "" {
		fmt.Println("RESULT:", startBesideAStoppedReaper())
		return
	}
	why := testsupport.DockerMissing()
	testsupport.Require(t, need.Docker, why == "", why)
	cmd := exec.Command(os.Args[0], "-test.run=^TestReaper_OneFoundStoppedFailsTheStartNotReplaced$", "-test.v")
	cmd.Env = append(os.Environ(), dyingReaperChild+"=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("the child failed: %v\n%s", err, out)
	}
	result := ""
	for line := range strings.SplitSeq(string(out), "\n") {
		if rest, ok := strings.CutPrefix(line, "RESULT: "); ok {
			result = rest
		}
	}
	if !strings.Contains(result, "wait for reaper") {
		t.Errorf("starting a container beside a stopped reaper = %q, want it to fail on that reaper\n%s", result, out)
	}
}

// startBesideAStoppedReaper makes this process's reaper and stops it, then
// starts a container, and says how the start ended.
func startBesideAStoppedReaper() string {
	session := testcontainers.SessionID()
	name := "reaper_" + session
	docker := func(args ...string) (string, error) {
		out, err := exec.Command("docker", args...).CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	defer func() { _, _ = docker("rm", "-f", name) }()
	if out, err := docker("run", "-d", "--name", name,
		"--label", "org.testcontainers.sessionId="+session,
		"--label", "org.testcontainers.reaper=true",
		"--label", "org.testcontainers.ryuk=true",
		"-e", "RYUK_CONNECTION_TIMEOUT=5m",
		"-v", "/var/run/docker.sock:/var/run/docker.sock",
		"-p", "8080", testsupport.ReaperImage); err != nil {
		return "setup: run the reaper: " + out
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		logs, _ := docker("logs", name)
		if strings.Contains(logs, "Started") {
			break
		}
		if time.Now().After(deadline) {
			return "setup: the reaper never said Started: " + logs
		}
		time.Sleep(200 * time.Millisecond)
	}
	if out, err := docker("stop", name); err != nil {
		return "setup: stop the reaper: " + out
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		// Not the reaper's own image, for which testcontainers starts no reaper.
		ContainerRequest: testcontainers.ContainerRequest{Image: testsupport.NATSImage},
		Started:          true,
	})
	if c != nil {
		_ = c.Terminate(context.Background())
	}
	if err == nil {
		return "started, with a reaper of its own"
	}
	return err.Error()
}
