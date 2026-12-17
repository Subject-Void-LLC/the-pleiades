//go:build linux

// Package loader: tests of what confinement must hold beyond opening a file.
package loader

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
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

// supervisorOf returns the running supervisor this process started last, by
// its argument zero, waiting for one to appear.
func supervisorOf(t *testing.T) int {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		for _, pid := range children() {
			line, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
			if strings.HasPrefix(string(line), supervisorName+"\x00") {
				return pid
			}
		}
	}
	t.Fatal("no supervisor is running")
	return 0
}

// slowProgram loads a program that writes its own process ID to a file, starts
// a child in a session of its own, ignores SIGTERM and never ends, and returns
// its method and a function that waits for both IDs.
func slowProgram(t *testing.T, name string, opts Options) (collection.Descriptor, func() []int) {
	t.Helper()
	dir, record := programDir(t), t.TempDir()
	opts.testWritable = append(opts.testWritable, record)
	oneMethodProgram(t, dir, name, false, `trap '' TERM
setsid sh -c 'echo $$ > "`+record+`/child"; exec sleep 300' &
echo $$ > '`+record+`/self'
while :; do sleep 1; done`)
	return loadOne(t, dir, name, opts), func() []int {
		var pids []int
		for _, file := range []string{"self", "child"} {
			for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
				data, _ := os.ReadFile(filepath.Join(record, file))
				if pid, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil {
					pids = append(pids, pid)
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("the program never wrote %s", file)
				}
			}
		}
		return pids
	}
}

// gone waits for every process to end.
func gone(t *testing.T, pids []int) {
	t.Helper()
	for _, pid := range pids {
		for deadline := time.Now().Add(10 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				_ = syscall.Kill(pid, syscall.SIGKILL)
				t.Errorf("process %d still runs", pid)
				break
			}
		}
	}
}

// TestSupervisor_ACanceledCallLeavesNothing cancels a call to a program that
// ignores SIGTERM and has a child in another session: both must go, once the
// program's grace is over.
func TestSupervisor_ACanceledCallLeavesNothing(t *testing.T) {
	makeDumpable(t)
	opts := testOptions()
	opts.waitDelay = 200 * time.Millisecond
	d, pids := slowProgram(t, "loadertest.slow.cancel", opts)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		_, err := d.Invoke(ctx, newRecordingContext(), newSSHDevice(), nil)
		done <- err
	}()
	running := pids()
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("the canceled call returned %v", err)
	}
	for _, pid := range running {
		if syscall.Kill(pid, 0) == nil {
			t.Errorf("process %d was still running when the canceled call returned", pid)
		}
	}
	gone(t, running)
}

// TestSupervisor_OneThatIsKilledFailsTheCall stands in for a program on a
// kernel before Landlock's signal scoping, which can kill its supervisor: the
// call must fail and say something may still run, never pass.
func TestSupervisor_OneThatIsKilledFailsTheCall(t *testing.T) {
	makeDumpable(t)
	opts := testOptions()
	opts.waitDelay = 200 * time.Millisecond
	d, pids := slowProgram(t, "loadertest.slow.killed", opts)
	done := make(chan error, 1)
	go func() {
		_, err := d.Invoke(t.Context(), newRecordingContext(), newSSHDevice(), nil)
		done <- err
	}()
	running := pids()
	t.Cleanup(func() {
		for _, pid := range running {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	})
	if err := syscall.Kill(supervisorOf(t), syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err == nil || !strings.Contains(err.Error(), "may still run") {
		t.Errorf("a call whose supervisor was killed returned %v", err)
	}
}

// parentProbeEnv switches this test binary into parentProbe, and names the
// directory its program records its process IDs in.
const parentProbeEnv = "LOADER_TEST_PARENT_PROBE"

// init registers parentProbe for that run.
func init() {
	if os.Getenv(parentProbeEnv) != "" {
		testProbes = append(testProbes, parentProbe)
	}
}

// parentProbe starts a supervised program that never ends and waits for it, so
// a test can kill this process from under both.
func parentProbe() int {
	record := os.Getenv(parentProbeEnv)
	cmd := exec.Command("/bin/sh", filepath.Join(record, "run"))
	cmd.ExtraFiles = []*os.File{nil, os.Stdin}
	wait, err := (&sandbox{off: true}).start(cmd)
	if err != nil {
		fmt.Println(err)
		return 1
	}
	_, _ = wait()
	return 0
}

// TestSupervisor_OutlivesItsParentOnlyToCleanUp kills the process that made the
// call outright, as the kernel does when memory runs out: the program and what
// it started must go too.
func TestSupervisor_OutlivesItsParentOnlyToCleanUp(t *testing.T) {
	record := t.TempDir()
	script := "setsid sleep 300 & echo $! > " + record + "/child; echo $$ > " + record + "/self; exec sleep 300"
	if err := os.WriteFile(filepath.Join(record, "run"), []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), parentProbeEnv+"="+record)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var pids []int
	for deadline := time.Now().Add(10 * time.Second); len(pids) < 2; time.Sleep(5 * time.Millisecond) {
		pids = pids[:0]
		for _, file := range []string{"self", "child"} {
			data, _ := os.ReadFile(filepath.Join(record, file))
			if pid, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil {
				pids = append(pids, pid)
			}
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			t.Fatal("the program never started")
		}
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	gone(t, pids)
}

// TestJudgeReport_NeverReadsTroubleAsSuccess covers each report a supervisor
// can make, and none at all.
func TestJudgeReport_NeverReadsTroubleAsSuccess(t *testing.T) {
	for _, tc := range []struct{ name, report, want string }{
		{"a clean end", `{"Left": 2}`, ""},
		{"no report", "", "may still run"},
		{"half a report", `{"Ended": "ex`, "may still run"},
		{"never started", `{"StartError": "no such file"}`, "could not be started: no such file"},
		{"a failure", `{"Ended": "exit status 3"}`, "exit status 3"},
		{"more than could be stopped", `{"Remaining": true}`, "may still run"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := judgeReport([]byte(tc.report), nil)
			if (err == nil) != (tc.want == "") || err != nil && !strings.Contains(err.Error(), tc.want) {
				t.Errorf("judgeReport = %v, want %q", err, tc.want)
			}
		})
	}
}

// TestInspect_RunsOnlyTheBuildItWasHeldTo swaps in another build after a person
// was shown the first: the new one must not run.
func TestInspect_RunsOnlyTheBuildItWasHeldTo(t *testing.T) {
	requireConfinement(t)
	makeDumpable(t)
	dir := programDir(t)
	oneMethodProgram(t, dir, "loadertest.shown.run", false, `printf '{}' >&3`)
	shown, err := ProgramDigest(dir, "loadertest_shown_run")
	if err != nil {
		t.Fatal(err)
	}
	opts := testOptions()
	opts.OnlyDigest = shown
	if _, _, err := Inspect(t.Context(), dir, "loadertest_shown_run", opts); err != nil {
		t.Fatalf("the build that was shown did not run: %v", err)
	}
	writeProgram(t, dir, "loadertest_shown_run", "#!/bin/sh\nexit 9\n")
	if _, _, err := Inspect(t.Context(), dir, "loadertest_shown_run", opts); err == nil || !strings.Contains(err.Error(), "it was not run") {
		t.Errorf("another build under the same name: %v, want it refused unrun", err)
	}
}
