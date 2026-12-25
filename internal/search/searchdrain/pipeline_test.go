package searchdrain

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/strelov1/freehire/internal/platform/db"
)

// slowEngine takes every wave at once and works on it only when waited for, so its log shows
// which waves were handed over while an earlier one was still being worked on.
type slowEngine struct {
	log []string
	// reject fails a wave of more than one job that holds this job.
	reject int64
	// waited runs at the start of each wait.
	waited func()
}

func (e *slowEngine) take(verb string, ids []int64) Wait {
	e.log = append(e.log, fmt.Sprint(verb, " ", ids))
	return func(ctx context.Context) error {
		if e.waited != nil {
			e.waited()
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		e.log = append(e.log, fmt.Sprint("wait ", ids))
		if len(ids) > 1 && has(ids, e.reject) {
			return errors.New("document rejected")
		}
		return nil
	}
}

func (e *slowEngine) IndexBatch(_ context.Context, jobs []db.Job) (Wait, error) {
	ids := make([]int64, len(jobs))
	for i, j := range jobs {
		ids[i] = j.ID
	}
	return e.take("index", ids), nil
}

func (e *slowEngine) DeleteBatch(_ context.Context, ids []int64) (Wait, error) {
	return e.take("remove", ids), nil
}

// The engine must have the next wave before it is waited for, or it idles for the minutes a wave
// takes to read. One wave ahead is enough: a second would only hold more documents in memory.
func TestDrainHandsOverTheNextWaveBeforeWaiting(t *testing.T) {
	engine := &slowEngine{}
	store, removals := queuedIndexStore(1, 2, 3, 4, 5, 6), newFakeDeleteStore(11, 12, 13)

	indexed, deleted, err := Drain(context.Background(), Runner{Store: store, Indexer: engine},
		DeletionRunner{Store: removals, Deleter: engine}, deleteOptions())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"remove [11 12]", "index [1 2]",
		"remove [13]", "index [3 4]", "wait [11 12]", "wait [1 2]",
		"index [5 6]", "wait [13]", "wait [3 4]",
		"wait [5 6]",
	}
	if !reflect.DeepEqual(engine.log, want) {
		t.Errorf("engine log:\n%q\nwant\n%q", engine.log, want)
	}
	if indexed.Indexed != 6 || deleted.Deleted != 3 {
		t.Errorf("indexed %+v, deleted %+v, want 6 and 3", indexed, deleted)
	}
}

// A rejected wave is read again in its own turn: after the wave handed over since, before that one
// is settled.
func TestDrainRetriesARejectedWaveInItsTurn(t *testing.T) {
	engine := &slowEngine{reject: 2}
	store := queuedIndexStore(1, 2, 3)

	indexed, _, err := Drain(context.Background(), Runner{Store: store, Indexer: engine},
		DeletionRunner{Store: newFakeDeleteStore(), Deleter: engine}, deleteOptions())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"index [1 2]", "index [3]", "wait [1 2]",
		"index [1]", "wait [1]", "index [2]", "wait [2]",
		"wait [3]",
	}
	if !reflect.DeepEqual(engine.log, want) {
		t.Errorf("engine log:\n%q\nwant\n%q", engine.log, want)
	}
	if indexed.Indexed != 3 || indexed.Failed != 0 {
		t.Errorf("stats = %+v, want all 3 indexed", indexed)
	}
}

// claimOnceStore hands out one wave, then fails to claim.
type claimOnceStore struct {
	*fakeStore
	claims int
}

func (s *claimOnceStore) Claim(ctx context.Context, batch, lease int) ([]Claimed, error) {
	if s.claims++; s.claims > 1 {
		return nil, errors.New("database unavailable")
	}
	return s.fakeStore.Claim(ctx, batch, lease)
}

// What the engine already holds is completed however the run ends: left claimed, it would be built
// and indexed again.
func TestDrainSettlesWhatItHandedOverWhenItStopsEarly(t *testing.T) {
	for name, tc := range map[string]struct {
		claimFails bool
		stopAfter  int // Stop answers true from this check on
		wantErr    bool
	}{
		"claim error": {claimFails: true, wantErr: true},
		"paused":      {stopAfter: 1},
	} {
		t.Run(name, func(t *testing.T) {
			engine, queue := &slowEngine{}, queuedIndexStore(1, 2, 3, 4)
			var store Store = queue
			if tc.claimFails {
				store = &claimOnceStore{fakeStore: queue}
			}
			opts, checks := deleteOptions(), 0
			opts.Stop = func() bool { checks++; return tc.stopAfter > 0 && checks > tc.stopAfter }

			indexed, _, err := Drain(context.Background(), Runner{Store: store, Indexer: engine},
				DeletionRunner{Store: newFakeDeleteStore(), Deleter: engine}, opts)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, want an error: %t", err, tc.wantErr)
			}
			if indexed.Indexed != 2 || !reflect.DeepEqual(queue.completed, []int64{1, 2}) || len(queue.pending) != 2 {
				t.Errorf("stats = %+v, completed %v, %d still queued; want the first wave completed and the rest queued",
					indexed, queue.completed, len(queue.pending))
			}
		})
	}
}

// A stop mid-run leaves every wave in flight claimed, and charges none of them.
func TestDrainLeavesWavesInFlightClaimedWhenTheRunIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	engine := &slowEngine{waited: cancel}
	store, removals := queuedIndexStore(1, 2, 3, 4, 5, 6), newFakeDeleteStore(11)

	indexed, deleted, err := Drain(ctx, Runner{Store: store, Indexer: engine}, DeletionRunner{Store: removals, Deleter: engine}, deleteOptions())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want the cancellation", err)
	}
	if want := []string{"remove [11]", "index [1 2]", "index [3 4]"}; !reflect.DeepEqual(engine.log, want) {
		t.Errorf("engine log = %q, want %q: nothing retried, nothing claimed after the stop", engine.log, want)
	}
	if len(store.completed)+len(removals.completed)+len(store.failCalls)+len(removals.failed) != 0 {
		t.Errorf("completed %v and %v, charged %v and %v; want none", store.completed, removals.completed, store.failCalls, removals.failed)
	}
	if indexed.Claimed != 4 || indexed.Indexed != 0 || deleted.Deleted != 0 {
		t.Errorf("stats = %+v and %+v", indexed, deleted)
	}
}
