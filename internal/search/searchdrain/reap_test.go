package searchdrain

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRunnerReapsIneligibleEntriesBeforeDraining(t *testing.T) {
	store := newFakeStore()
	store.reaped = 7
	ix := newFakeIndexer()
	seed(store, 1, 2)

	stats, err := Runner{Store: store, Indexer: ix}.Run(context.Background(), opt())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if len(store.reapCalls) != 1 {
		t.Fatalf("Reap called %d times, want exactly once per run", len(store.reapCalls))
	}
	if stats.Reaped != 7 {
		t.Errorf("stats.Reaped = %d, want 7", stats.Reaped)
	}
	// Reaping first means the claim does not have to scan past rows it would only
	// skip, and the depth gauge stops counting work nobody will ever do.
	if stats.Indexed != 2 {
		t.Errorf("stats.Indexed = %d, want 2 — reaping must not disturb the drain", stats.Indexed)
	}
}

func TestRunnerDrainsEvenWhenReapFails(t *testing.T) {
	store := newFakeStore()
	store.reapErr = errors.New("deadlock detected")
	ix := newFakeIndexer()
	seed(store, 1, 2, 3)

	stats, err := Runner{Store: store, Indexer: ix}.Run(context.Background(), opt())

	// Reaping is housekeeping. Letting it fail the run would trade a queue that is
	// merely untidy for one that is not being drained at all.
	if err != nil {
		t.Fatalf("Run returned %v, want the reap failure to be logged and the drain to continue", err)
	}
	if stats.Indexed != 3 {
		t.Errorf("stats.Indexed = %d, want 3", stats.Indexed)
	}
	if stats.Reaped != 0 {
		t.Errorf("stats.Reaped = %d, want 0 when the reap failed", stats.Reaped)
	}
}

func TestHousekeepingHasBoundedDeadline(t *testing.T) {
	store := newFakeStore()
	start := time.Now()
	reap(context.Background(), store)
	if store.reapDeadline.IsZero() || store.reapDeadline.After(start.Add(6*time.Second)) {
		t.Fatalf("housekeeping deadline = %v, want within six seconds", store.reapDeadline)
	}
}
