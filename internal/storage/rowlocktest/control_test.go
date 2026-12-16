// The scenario's own control: it must fail a store with no lock and pass one
// that has it, or a green run on a real store says nothing.
package rowlocktest

import (
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// TestSecondFoldWaits_CatchesAStoreWithNoLock runs the scenario over updates
// that take no lock, beside a database that says nobody waits, and requires it
// to say the second fold ran early.
func TestSecondFoldWaits_CatchesAStoreWithNoLock(t *testing.T) {
	unlocked := func(onFold func()) error { onFold(); return nil }
	nobody := func() (bool, error) { return false, nil }
	if problems := secondFoldWaits(nobody, unlocked, unlocked); len(problems) != 1 || !strings.Contains(problems[0], "ran its fold while the first held") {
		t.Errorf("problems = %v, want the early fold alone", problems)
	}
}

// TestSecondFoldWaits_PassesALockedStore runs it over a mutex whose waiters
// are counted, so the first is released only once the second is waiting.
func TestSecondFoldWaits_PassesALockedStore(t *testing.T) {
	var mu sync.Mutex
	var queued atomic.Int32
	locked := func(onFold func()) error {
		queued.Add(1)
		mu.Lock()
		defer mu.Unlock()
		queued.Add(-1)
		onFold()
		return nil
	}
	waiting := func() (bool, error) { return queued.Load() > 0, nil }
	if problems := secondFoldWaits(waiting, locked, locked); len(problems) != 0 {
		t.Errorf("a locked store: %v, want nothing wrong", problems)
	}
}

// TestSecondFoldWaits_ReportsWhatItCannotAsk covers a first update that fails
// before its fold and a database that cannot answer.
func TestSecondFoldWaits_ReportsWhatItCannotAsk(t *testing.T) {
	broken := errors.New("broken")
	if problems := secondFoldWaits(nil, func(func()) error { return broken }, nil); len(problems) != 1 || !strings.Contains(problems[0], "ended before its fold") {
		t.Errorf("a first update that fails: %v", problems)
	}
	var mu sync.Mutex
	locked := func(onFold func()) error { mu.Lock(); defer mu.Unlock(); onFold(); return nil }
	if problems := secondFoldWaits(func() (bool, error) { return false, broken }, locked, locked); len(problems) != 1 || !strings.Contains(problems[0], "broken") {
		t.Errorf("a database that cannot answer: %v", problems)
	}
}
