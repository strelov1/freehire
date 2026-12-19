package searchdrain

import (
	"context"
	"errors"
	"testing"
	"time"
)

// A batch that failed for an ordinary reason falls back per entry, and that call can then hit
// CallTimeout. The entry did nothing wrong, so it keeps its attempt: three timeouts charged here
// would dead-letter a healthy job that the enqueue's ON CONFLICT DO NOTHING never re-adds.
func TestRunnerDoesNotChargeAnAttemptWhenThePerEntryCallTimesOut(t *testing.T) {
	store := newFakeStore()
	ix := newFakeIndexer()
	ix.batchFails = true
	ix.blockSingles = true
	seed(store, 1, 2)

	opts := opt()
	opts.CallTimeout = 20 * time.Millisecond

	stats, err := Runner{Store: store, Indexer: ix}.Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(ix.indexCalls) != 3 {
		t.Fatalf("IndexBatch calls = %d, want 3 (the batch, then each entry) — the per-entry path was not reached",
			len(ix.indexCalls))
	}
	if len(store.failCalls) != 0 {
		t.Errorf("failCalls = %+v, want none — an abandoned call must not spend the attempt budget", store.failCalls)
	}
	if stats.Failed != 0 || stats.DeadLettered != 0 {
		t.Errorf("stats = %+v, want no failures — the entries stay claimed for lease expiry", stats)
	}
}

// failErrStore reports a dead letter whose bookkeeping failed: the row may or may not have been
// marked, so the entry must not be counted as dead-lettered.
type failErrStore struct{ *fakeStore }

func (s failErrStore) Fail(ctx context.Context, outboxID int64, msg string, maxAttempts int) (bool, error) {
	_, _ = s.fakeStore.Fail(ctx, outboxID, msg, maxAttempts)
	return true, errors.New("connection reset")
}

// One outcome per entry: when Fail reports a dead letter together with an error, the entry is
// counted as failed only, never as dead-lettered.
func TestRunnerCountsAFailWhoseBookkeepingFailedAsFailedNotDead(t *testing.T) {
	store := newFakeStore()
	ix := newFakeIndexer()
	ix.waveErr = errors.New("document rejected")
	seed(store, 1)

	stats, err := Runner{Store: failErrStore{store}, Indexer: ix}.Run(context.Background(), opt())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if stats.Failed != 1 || stats.DeadLettered != 0 {
		t.Errorf("stats = %+v, want Failed=1 DeadLettered=0", stats)
	}
}
