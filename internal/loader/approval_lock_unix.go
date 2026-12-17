//go:build unix

// Package loader: one writer of the approval list at a time.
package loader

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

// approvalLockFile is the file beside the approval list that a writer locks.
// Load skips it, as it skips every name starting with a dot. The list itself
// cannot be the lock, since each write replaces it.
const approvalLockFile = ".pleiades-approvals.lock"

// approvalLockWait is how long a writer waits for another one, which holds the
// lock for milliseconds. A variable so a test need not wait it out.
var approvalLockWait = 10 * time.Second

// errApprovalsHeld reports a lock still held after approvalLockWait.
var errApprovalsHeld = errors.New("something has held it all that time")

// lockApprovals makes this process root's only writer of the approval list
// until unlock is called. Approve and Revoke each read the list and then
// replace it, so without this the later of two at once undid the earlier, and
// a build just revoked could come back.
func lockApprovals(root string) (unlock func(), err error) {
	path := filepath.Join(root, approvalLockFile)
	// O_NOFOLLOW: never a file a link put elsewhere.
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|unix.O_NOFOLLOW, 0o600) // #nosec G304 -- a fixed name inside a directory checkDir vetted
	if err != nil {
		return nil, fmt.Errorf("locking the approval list: %w", err)
	}
	for deadline := time.Now().Add(approvalLockWait); ; time.Sleep(20 * time.Millisecond) {
		err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) // #nosec G115 -- an open file's descriptor fits an int
		if err == nil {
			return func() { _ = f.Close() }, nil // closing releases the lock
		}
		if !errors.Is(err, unix.EWOULDBLOCK) && !errors.Is(err, unix.EINTR) {
			_ = f.Close()
			return nil, fmt.Errorf("locking the approval list through %s: %w", path, err)
		}
		if time.Now().After(deadline) {
			_ = f.Close()
			return nil, fmt.Errorf("locking the approval list through %s for %s: %w", path, approvalLockWait, errApprovalsHeld)
		}
	}
}
