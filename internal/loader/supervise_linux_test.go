//go:build linux

// Package loader: the supervisor's work run inside the test, where each way a
// run ends can be asked for directly. The calls in confine_escape_test.go run
// it as it ships, as a process of its own.
package loader

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// superviseHere runs script under runSupervised in this process, calling
// during once it has written the file "ready", and returns the report.
func superviseHere(t *testing.T, script string, change func(*supervisorSpec), during func(life *os.File)) supervisorReport {
	t.Helper()
	makeDumpable(t)
	t.Cleanup(func() { _ = unix.Prctl(unix.PR_SET_CHILD_SUBREAPER, 0, 0, 0, 0) })
	dir := t.TempDir()
	path := filepath.Join(dir, "run")
	if err := os.WriteFile(path, []byte("#!/bin/sh\ncd "+dir+"\n"+script), 0o700); err != nil { // #nosec G306 -- a test's own program
		t.Fatal(err)
	}
	spec := supervisorSpec{Path: path, Name: path, Command: "invoke", Off: true, Grace: 100 * time.Millisecond}
	if change != nil {
		change(&spec)
	}
	arg, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	life, held, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = held.Close() })
	program, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	response, err := os.OpenFile(filepath.Join(dir, "response"), os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if during != nil {
		go func() {
			for range 2000 {
				if _, err := os.Stat(filepath.Join(dir, "ready")); err == nil {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
			during(held)
		}()
	}
	started := false
	r := runSupervised(string(arg), life, program, func() *os.File { return response }, func() { started = true })
	if !started {
		t.Error("the program was started without saying so first")
	}
	return r
}

// TestRunSupervised_EachWayARunEnds covers a clean end, a failure, a program
// that never starts, confined and not, one that leaves a process in another
// session, one that ignores SIGTERM, and one whose caller is gone.
func TestRunSupervised_EachWayARunEnds(t *testing.T) {
	term := func(*os.File) { _ = syscall.Kill(os.Getpid(), syscall.SIGTERM) }
	confined := func(s *supervisorSpec) {
		abi, _ := probeLandlock()
		s.Off, s.ABI = false, abi
		for _, r := range systemRules {
			s.Rules = append(s.Rules, specRule{Path: r.path, Access: r.access})
		}
		s.Rules = append(s.Rules, specRule{Path: filepath.Dir(s.Path), Access: readExec, Required: true})
	}
	for _, tc := range []struct {
		name, script, ended, startError string
		change                          func(*supervisorSpec)
		during                          func(*os.File)
		left                            int
	}{
		{name: "a clean end", script: "exit 0"},
		{name: "a failure", script: "exit 3", ended: "exit status 3"},
		{name: "a response", script: "echo hi >&3", change: func(s *supervisorSpec) { s.Response = true }},
		{name: "no such program", change: func(s *supervisorSpec) { s.Path = "/nonexistent" }, startError: "no such file"},
		{name: "confined", script: "exit 4", change: confined, ended: "exit status 4"},
		{name: "a process in another session", script: "setsid sleep 300 & exit 0", left: 1},
		{name: "one that ends when asked", script: "trap 'exit 5' TERM; touch ready; while :; do sleep 0.01; done", during: term, ended: "exit status 5"},
		{name: "one that ignores it", script: "trap '' TERM; touch ready; while :; do sleep 0.01; done", during: term, ended: "signal: killed"},
		{name: "one whose caller is gone", script: "touch ready; exec sleep 300", during: func(held *os.File) { _ = held.Close() }, ended: "signal: terminated"},
		{name: "one whose caller is gone cleans up first", script: "trap 'sleep 0.1; exit 5' TERM; touch ready; while :; do sleep 0.01; done", change: func(s *supervisorSpec) { s.Grace = 10 * time.Second }, during: func(held *os.File) { _ = held.Close() }, ended: "exit status 5"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "confined" {
				requireConfinement(t)
			}
			r := superviseHere(t, tc.script, tc.change, tc.during)
			if r.Ended != tc.ended || (r.StartError == "") != (tc.startError == "") || !strings.Contains(r.StartError, tc.startError) || r.Remaining {
				t.Errorf("report = %+v, want ended %q and start error %q", r, tc.ended, tc.startError)
			}
			if r.Left < tc.left {
				t.Errorf("%d processes were cleared, want at least %d", r.Left, tc.left)
			}
			if left := children(); len(left) != 0 {
				t.Errorf("processes %v are still there", left)
			}
		})
	}
	if r := runSupervised("{", os.Stdin, nil, nil, nil); r.StartError == "" {
		t.Error("an argument that cannot be read started something")
	}
}

// TestSweep_SaysWhenItCouldNotFinish gives a sweep a process that its kill does
// not end: it must say so and not claim a clean end.
func TestSweep_SaysWhenItCouldNotFinish(t *testing.T) {
	pid, err := syscall.ForkExec("/bin/sleep", []string{"sleep", "300"}, &syscall.ProcAttr{})
	if err != nil {
		t.Fatal(err)
	}
	if left, remaining := sweep(20*time.Millisecond, func() {}); !remaining {
		t.Errorf("sweep = %d, %v with a process still there, want it said", left, remaining)
	}
	if left, remaining := sweep(sweepBudget, killChildren); remaining {
		t.Errorf("process %d could not be cleared (%d seen)", pid, left)
	}
}
