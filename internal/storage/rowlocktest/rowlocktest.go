// Package rowlocktest holds the scenario that proves a store's fold update
// runs under its row's write lock: the inventory set store's and the
// announcement store's UpdateWith, on SQLite in their own packages' tests and
// on PostgreSQL in this package's.
//
// The scenario holds one update inside its fold and starts a second. Under
// the lock the second update's fold cannot run until the first has
// committed, so it folds over what the first wrote. Without it, the second
// reads the row as it was and writes that back over the first's change.
package rowlocktest

import (
	"fmt"
	"sync/atomic"
	"testing"
	"time"
)

// Update is one fold update of a store. It calls onFold first thing inside
// its fold and returns the update's error.
type Update func(onFold func()) error

// settle is how long the second update is given to reach its fold before the
// first is released, where nothing can say it is waiting (SQLite). A slow
// start only makes the scenario pass without proving the lock, never fail
// with it.
const settle = 200 * time.Millisecond

// waitingTimeout bounds how long the second update may take to reach the lock
// where the database can say it is waiting.
const waitingTimeout = time.Minute

// Waiting reports whether an update is waiting for a lock in the database.
type Waiting func() (bool, error)

// SecondFoldWaits runs first with its fold held open, starts second, and
// releases first once waiting says second is at the lock, or after settle
// when waiting is nil. It fails t when either update fails, when second's
// fold ran before first was released, or when second never came to wait, and
// returns only once both have finished, so the caller can then check what
// second's fold saw and what was saved.
func SecondFoldWaits(t *testing.T, waiting Waiting, first, second Update) {
	t.Helper()
	for _, problem := range secondFoldWaits(waiting, first, second) {
		t.Error(problem)
	}
}

// secondFoldWaits is the scenario itself, returning each thing wrong, so a
// test can hold it to finding a store with no lock.
func secondFoldWaits(waiting Waiting, first, second Update) []string {
	inside, release := make(chan struct{}), make(chan struct{})
	firstDone := make(chan error, 1)
	go func() {
		firstDone <- first(func() {
			close(inside)
			<-release
		})
	}()
	// A first update that fails before its fold would leave inside open
	// forever; report its error rather than waiting for the package's
	// timeout to hide it.
	select {
	case <-inside:
	case err := <-firstDone:
		return []string{fmt.Sprintf("first update ended before its fold ran: %v", err)}
	}

	var released, foldedEarly atomic.Bool
	started := make(chan struct{})
	secondDone := make(chan error, 1)
	go func() {
		close(started)
		secondDone <- second(func() {
			if !released.Load() {
				foldedEarly.Store(true)
			}
		})
	}()

	// The second update has at least been called before the clock starts.
	<-started
	var problems []string
	if waiting == nil {
		time.Sleep(settle)
	} else if err := awaitLock(waiting, &foldedEarly); err != nil {
		problems = append(problems, err.Error())
	}
	released.Store(true)
	close(release)
	if err := <-firstDone; err != nil {
		problems = append(problems, fmt.Sprintf("first update: %v", err))
	}
	if err := <-secondDone; err != nil {
		problems = append(problems, fmt.Sprintf("second update: %v", err))
	}
	if foldedEarly.Load() {
		problems = append(problems, "the second update ran its fold while the first held the row's lock")
	}
	return problems
}

// awaitLock returns once waiting reports an update at the lock or folded
// reports that the second never stopped for one.
func awaitLock(waiting Waiting, folded *atomic.Bool) error {
	for deadline := time.Now().Add(waitingTimeout); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if folded.Load() {
			return nil
		}
		if at, err := waiting(); err != nil {
			return fmt.Errorf("asking the database whether the second update waits: %w", err)
		} else if at {
			return nil
		}
	}
	return fmt.Errorf("the second update neither waited for the row's lock nor ran its fold within %s", waitingTimeout)
}
