//go:build linux

// Package loader: the launcher's work run inside the test, on a thread that
// ends with it.
package loader

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// onThreadOfItsOwn runs f on a thread nothing else ever uses: the goroutine
// never unlocks it, so it ends with f.
func onThreadOfItsOwn(f func()) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread()
		f()
	}()
	<-done
}

// TestRestrictThread_HoldsTheThreadAndNoOther confines one thread, for this
// kernel and as for one with the first Landlock: it opens what a rule names,
// nothing else and no Unix socket, and this process's other threads open all.
func TestRestrictThread_HoldsTheThreadAndNoOther(t *testing.T) {
	requireConfinement(t)
	granted, secret := t.TempDir(), filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(secret, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	actual, err := probeLandlock()
	if err != nil {
		t.Fatal(err)
	}
	open := func(path string) error {
		fd, err := unix.Open(path, unix.O_RDONLY|unix.O_CLOEXEC, 0)
		if err == nil {
			_ = unix.Close(fd)
		}
		return err
	}
	for _, abi := range []int{1, actual} {
		var restrict, allowed, denied, socket, missing error
		onThreadOfItsOwn(func() {
			restrict = restrictThread([]confineRule{
				{path: granted, access: readOnly, required: true}, {path: "/dev/null", access: device},
				{path: granted + "/absent", access: readOnly},
			}, abi)
			if restrict != nil {
				return
			}
			allowed, denied = open(granted), open(secret)
			_, socket = unix.Socket(unix.AF_UNIX, unix.SOCK_STREAM, 0)
		})
		if restrict != nil || allowed != nil || !errors.Is(denied, unix.EACCES) || socket == nil {
			t.Errorf("ABI %d: restrict %v, a granted path %v, another %v, a Unix socket %v", abi, restrict, allowed, denied, socket)
		}
		onThreadOfItsOwn(func() {
			missing = restrictThread([]confineRule{{path: granted + "/absent", access: readOnly, required: true}}, abi)
		})
		if missing == nil {
			t.Errorf("ABI %d: a required path that is not there was let pass", abi)
		}
	}
	if err := open(secret); err != nil {
		t.Errorf("another thread of this process is confined too: %v", err)
	}
}

// TestLaunch_SaysWhyItCouldNot covers a launcher told nothing it can read and
// one whose program is not there.
func TestLaunch_SaysWhyItCouldNot(t *testing.T) {
	requireConfinement(t)
	// launch runs here in the test binary, which must keep its own OOM score
	// and core limits (TestLaunch_TheProgramCannotDumpAndGoesFirst covers them).
	prepareProgram = func() error { return nil }
	t.Cleanup(func() { prepareProgram = keepFromCoreAndFirstToGo })
	for arg, want := range map[string]string{
		"{": "unexpected end",
		`{"Path":"/nonexistent","Name":"n","Command":"c","ABI":1}`: "failed to execute it",
	} {
		var err error
		onThreadOfItsOwn(func() { err = launch(arg) })
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("launch(%s) = %v, want %q", arg, err, want)
		}
	}
}
