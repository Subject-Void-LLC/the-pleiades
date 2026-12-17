//go:build linux

// Package loader: tests of what confinement must hold beyond opening a file.
package loader

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Subject-Void-LLC/the-pleiades/pkg/collection"
)

// reachWith calls loadertest.goprog.reach with params and returns its stats.
func reachWith(t *testing.T, d collection.Descriptor, params map[string]any) map[string]any {
	t.Helper()
	rc := newRecordingContext()
	if _, err := d.Invoke(t.Context(), rc, newSSHDevice(), params); err != nil {
		t.Fatalf("reach: %v", err)
	}
	return rc.stats
}

// listenUnix listens on a Unix socket no confinement rule covers, standing in
// for a container engine's or a user's systemd, and returns its path.
func listenUnix(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "pl") // a short path: sun_path holds 108 bytes
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, "s")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return path
}

// TestConfinement_AProgramCannotReachALocalSocket holds a program away from
// the host's own services. Whoever may connect to a container engine's socket
// can mount the host's files, so one open connection undoes every file rule.
func TestConfinement_AProgramCannotReachALocalSocket(t *testing.T) {
	for _, confined := range []bool{true, false} {
		t.Run(fmt.Sprintf("confined=%v", confined), func(t *testing.T) {
			makeDumpable(t)
			dir := installExtprog(t)
			opts := testOptions()
			opts.unconfined = !confined
			d := loadOne(t, dir, "loadertest.goprog.reach", opts)
			socket := listenUnix(t)
			got := reachWith(t, d, map[string]any{"sockets": []any{socket}})["connect:"+socket]
			if confined && got == "ok" {
				t.Error("a confined program connected to a Unix socket outside its rules")
			}
			if !confined && got != "ok" {
				t.Errorf("the unconfined control could not connect: %v, so the confined case proves nothing", got)
			}
		})
	}
}

// TestConfinement_AnOldKernelNeverLetsAProgramEmptyAFile covers a kernel whose
// Landlock has no truncate right (ABI 1 and 2, Linux 5.13 to 6.1). Refusing to
// load there is as good an answer as denying the truncation.
func TestConfinement_AnOldKernelNeverLetsAProgramEmptyAFile(t *testing.T) {
	requireConfinement(t)
	makeDumpable(t)
	dir := installExtprog(t)
	w := newReachWorld(t)
	actual := probeLandlock
	probeLandlock = func() (int, error) { return 2, nil }
	t.Cleanup(func() { probeLandlock = actual })
	t.Cleanup(collection.SnapshotForTest())
	opts := testOptions()
	opts.ProtectedPaths = []string{w.store}
	if _, err := Load(t.Context(), dir, opts); err != nil {
		t.Logf("refused to load: %v", err)
		return
	}
	d, ok := collection.Lookup("loadertest.goprog.reach")
	if !ok {
		t.Fatal("the probe program did not load")
	}
	stats := reachWith(t, d, map[string]any{"truncate": []any{w.creds}})
	if stats["truncate:"+w.creds] == "ok" {
		t.Error("a confined program emptied the credential store")
	}
	if info, err := os.Stat(w.creds); err != nil || info.Size() == 0 {
		t.Errorf("the credential store is empty or gone after the run (%v)", err)
	}
}

// TestRun_NothingAProgramStartsOutlivesItsCall holds a program to its call. A
// process it left behind in a session of its own would keep the device's
// credential, and the network, for as long as it liked.
func TestRun_NothingAProgramStartsOutlivesItsCall(t *testing.T) {
	makeDumpable(t)
	dir := installExtprog(t)
	d := loadOne(t, dir, "loadertest.goprog.reach", testOptions())
	stats := reachWith(t, d, map[string]any{"leave_behind": true})
	pid, err := strconv.Atoi(fmt.Sprint(stats["left_behind"]))
	if err != nil || pid <= 1 {
		t.Fatalf("the program reported no process: %v", stats["left_behind"])
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	deadline := time.Now().Add(5 * time.Second)
	for syscall.Kill(pid, 0) == nil {
		if time.Now().After(deadline) {
			t.Fatalf("process %d still runs five seconds after the call that started it ended", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestApprove_ManyAtOnceAllLand holds the approval list to every write. Each
// approval and each revocation reads the list and replaces it, so two at once
// once kept only the later one's, and a revoked build could come back.
func TestApprove_ManyAtOnceAllLand(t *testing.T) {
	dir := programDir(t)
	const n = 16
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		wg.Go(func() {
			<-start
			if err := Approve(dir, Approval{
				Program: fmt.Sprintf("program-%02d", i), Digest: fmt.Sprintf("sha256:%064x", i+1),
				ApprovedBy: "test", ApprovedAt: "2026-12-16T00:00:00Z",
			}); err != nil {
				t.Errorf("Approve %d: %v", i, err)
			}
		})
	}
	close(start)
	wg.Wait()
	list, err := ReadApprovals(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != n {
		t.Errorf("%d of %d approvals made at once were kept", len(list), n)
	}
}

// TestConfinement_EveryWayRoundTheFilterIsShut tries what reaches the same end
// as a Unix socket by another road: a datagram pair aimed at one after it is
// made, and io_uring. The control proves each works without the filter, where
// this kernel allows it at all, and a pair of streams must work with it.
func TestConfinement_EveryWayRoundTheFilterIsShut(t *testing.T) {
	path := filepath.Join(filepath.Dir(listenUnix(t)), "d")
	conn, err := net.ListenPacket("unixgram", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	for _, confined := range []bool{true, false} {
		t.Run(fmt.Sprintf("confined=%v", confined), func(t *testing.T) {
			if confined {
				requireConfinement(t)
			}
			makeDumpable(t)
			dir := installExtprog(t)
			opts := testOptions()
			opts.unconfined = !confined
			stats := reachWith(t, loadOne(t, dir, "loadertest.goprog.reach", opts), map[string]any{"datagram": path})
			for _, name := range []string{"pair_dgram", "pair_raw"} {
				if ok := stats[name] == "ok"; ok == confined {
					t.Errorf("%s = %v with confined=%v", name, stats[name], confined)
				}
			}
			if confined && stats["io_uring"] != syscall.ENOSYS.Error() {
				t.Errorf("io_uring = %v, want it answered as a call this kernel does not have", stats["io_uring"])
			}
			if stats["pair_stream"] != "ok" {
				t.Errorf("a pair of streams = %v, want ok: it reaches nobody else", stats["pair_stream"])
			}
		})
	}
}

// TestConfinement_AnOldKernelNeverLetsAnOpenEmptyAFile covers the opens that
// empty a file with no right to write it, on a file the program may read and on
// one it may not, with Landlock held to ABI 2. The unconfined control empties
// them, so the refusals are the filter's.
func TestConfinement_AnOldKernelNeverLetsAnOpenEmptyAFile(t *testing.T) {
	requireConfinement(t)
	actual := probeLandlock
	probeLandlock = func() (int, error) { return 2, nil }
	t.Cleanup(func() { probeLandlock = actual })
	for _, confined := range []bool{true, false} {
		t.Run(fmt.Sprintf("confined=%v", confined), func(t *testing.T) {
			makeDumpable(t)
			dir := installExtprog(t)
			w := newReachWorld(t)
			opts := testOptions()
			opts.unconfined = !confined
			opts.ProtectedPaths = []string{w.store}
			opts.ReadPaths = []string{w.grant}
			d := loadOne(t, dir, "loadertest.goprog.reach", opts)
			for _, file := range []string{w.grantFile, w.creds} {
				stats := reachWith(t, d, map[string]any{"empty": file})
				for _, name := range []string{"empty_read", "empty_mode3"} {
					if ok := stats[name] == "ok"; ok == confined {
						t.Errorf("%s of %s = %v with confined=%v", name, file, stats[name], confined)
					}
				}
				info, err := os.Stat(file)
				if err != nil {
					t.Fatal(err)
				}
				if empty := info.Size() == 0; empty == confined {
					t.Errorf("%s holds %d bytes with confined=%v", file, info.Size(), confined)
				}
			}
		})
	}
}

// TestConfinement_RefusedWithoutAFilter proves a system that cannot filter
// system calls gets a refusal, not a program that could reach a socket.
func TestConfinement_RefusedWithoutAFilter(t *testing.T) {
	requireConfinement(t)
	actual := probeSeccomp
	probeSeccomp = func() error { return syscall.ENOSYS }
	t.Cleanup(func() { probeSeccomp = actual })
	if abi, err := confinementAvailable(); err == nil || !strings.Contains(err.Error(), "filter a program's system calls") {
		t.Errorf("confinementAvailable = %d, %v; want a refusal naming the filter", abi, err)
	}
}
