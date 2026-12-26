package searchdrain

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/strelov1/freehire/internal/platform/db"
)

// slowEngine takes every wave at once and works on it only when waited for, so its log shows
// which waves were handed over while an earlier one was still being worked on.
type slowEngine struct {
	log []string
	// reject fails a wave of more than one job that holds this job.
	reject int64
	// waited runs at the start of each wait. mirrored runs at the end of one that succeeds, where
	// the write to facetd goes on whatever the context says.
	waited, mirrored func()
}

func (e *slowEngine) take(verb string, ids []int64) Wait {
	wave := fmt.Sprint(verb, " ", ids)
	e.log = append(e.log, wave)
	return func(ctx context.Context) error {
		if e.waited != nil {
			e.waited()
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		e.log = append(e.log, "wait "+wave)
		if len(ids) > 1 && slices.Contains(ids, e.reject) {
			return errors.New("document rejected")
		}
		if e.mirrored != nil {
			e.mirrored()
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
		"remove [13]", "index [3 4]", "wait remove [11 12]", "wait index [1 2]",
		"index [5 6]", "wait remove [13]", "wait index [3 4]",
		"wait index [5 6]",
	}
	if !reflect.DeepEqual(engine.log, want) {
		t.Errorf("engine log:\n%q\nwant\n%q", engine.log, want)
	}
	if indexed.Indexed != 6 || deleted.Deleted != 3 {
		t.Errorf("indexed %+v, deleted %+v, want 6 and 3", indexed, deleted)
	}
}

// A retry reads its jobs again, so facetd must get it after the removal of the same job that was
// handed over before. Facetd gets a wave at the end of its wait.
func TestDrainRetriesARejectedWaveAfterTheWavesSince(t *testing.T) {
	engine := &slowEngine{reject: 2}
	store, removals := queuedIndexStore(1, 2, 3), newFakeDeleteStore(11, 12, 1)

	indexed, deleted, err := Drain(context.Background(), Runner{Store: store, Indexer: engine},
		DeletionRunner{Store: removals, Deleter: engine}, deleteOptions())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"remove [11 12]", "index [1 2]",
		"remove [1]", "index [3]", "wait remove [11 12]", "wait index [1 2]",
		"wait remove [1]", "wait index [3]",
		"index [1]", "wait index [1]", "index [2]", "wait index [2]",
	}
	if !reflect.DeepEqual(engine.log, want) {
		t.Errorf("engine log:\n%q\nwant\n%q", engine.log, want)
	}
	if indexed.Indexed != 3 || indexed.Failed != 0 || deleted.Deleted != 3 {
		t.Errorf("indexed %+v, deleted %+v, want all 3 of each", indexed, deleted)
	}
}

// slowStore takes a while to read a wave's rows.
type slowStore struct {
	*fakeStore
	read  time.Duration
	reads int
}

func (s *slowStore) Jobs(ctx context.Context, ids []int64) ([]db.Job, error) {
	s.reads++
	time.Sleep(s.read)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return s.fakeStore.Jobs(ctx, ids)
}

// Reading the next wave must not use up the time of the one in the engine, and a wave the engine
// is through with is completed however long facetd took: a wave left claimed is indexed again.
func TestDrainBoundsTheReadAndTheWaitOfAWaveOnTheirOwn(t *testing.T) {
	for name, tc := range map[string]struct {
		read, engine, facetd time.Duration
		reject               int64
		reads, indexed       int
	}{
		"read and wait in time":  {read: 9 * time.Minute, engine: 9 * time.Minute, reads: 2, indexed: 4},
		"read too slow":          {read: 11 * time.Minute, reads: 2},
		"engine too slow":        {engine: 11 * time.Minute, reads: 2},
		"facetd slow":            {facetd: 11 * time.Minute, reads: 2, indexed: 4},
		"facetd slow on a retry": {facetd: 11 * time.Minute, reject: 2, reads: 4, indexed: 4},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				store := &slowStore{fakeStore: queuedIndexStore(1, 2, 3, 4), read: tc.read}
				engine := &slowEngine{
					reject:   tc.reject,
					waited:   func() { time.Sleep(tc.engine) },
					mirrored: func() { time.Sleep(tc.facetd) },
				}
				opts := deleteOptions()
				opts.CallTimeout = 10 * time.Minute

				indexed, _, err := Drain(t.Context(), Runner{Store: store, Indexer: engine},
					DeletionRunner{Store: newFakeDeleteStore(), Deleter: engine}, opts)
				if err != nil {
					t.Fatal(err)
				}
				if indexed.Indexed != tc.indexed || len(store.completed) != tc.indexed {
					t.Errorf("stats = %+v, completed %v, want %d", indexed, store.completed, tc.indexed)
				}
				if store.reads != tc.reads || len(store.failCalls) != 0 {
					t.Errorf("%d reads, charged %v; want %d reads and nobody charged", store.reads, store.failCalls, tc.reads)
				}
			})
		})
	}
}

// leasedQueue hands an entry out again once its lease is over, as the queue tables do.
type leasedQueue struct {
	ids     []int64 // queued, in claim order; job and entry share an id
	claimed map[int64]time.Time
}

func newLeasedQueue(ids ...int64) *leasedQueue {
	return &leasedQueue{ids: ids, claimed: map[int64]time.Time{}}
}

func (q *leasedQueue) Claim(_ context.Context, batch, leaseSeconds int) ([]Claimed, error) {
	var wave []Claimed
	for _, id := range q.ids {
		at, held := q.claimed[id]
		if held && time.Since(at) <= time.Duration(leaseSeconds)*time.Second {
			continue
		}
		if len(wave) == batch {
			break
		}
		q.claimed[id] = time.Now()
		wave = append(wave, Claimed{OutboxID: id, JobID: id})
	}
	return wave, nil
}

func (q *leasedQueue) Complete(_ context.Context, entries []Claimed) error {
	done := jobIDs(entries)
	q.ids = slices.DeleteFunc(q.ids, func(id int64) bool { return slices.Contains(done, id) })
	return nil
}

func (q *leasedQueue) Fail(context.Context, int64, string, int) (bool, error) {
	return false, errors.New("nothing fails here")
}

// While the next wave is read, the one in the engine can outlive its lease. Claimed again, it would
// be indexed twice and use up the budget of the run.
func TestDrainDoesNotClaimAWaveInFlightAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		engine := &slowEngine{waited: func() { time.Sleep(time.Minute) }}
		jobs, removals := newLeasedQueue(1, 2, 3, 4, 5, 6), newLeasedQueue(11, 12, 13, 14, 15, 16)
		store := struct {
			*slowStore
			*leasedQueue
		}{&slowStore{fakeStore: queuedIndexStore(jobs.ids...), read: 9 * time.Minute}, jobs}
		opts := deleteOptions()
		opts.CallTimeout, opts.LeaseSeconds, opts.MaxPerRun = 10*time.Minute, 600, 6

		indexed, deleted, err := Drain(t.Context(), Runner{Store: store, Indexer: engine},
			DeletionRunner{Store: removals, Deleter: engine}, opts)
		if err != nil {
			t.Fatal(err)
		}
		if indexed.Indexed != 6 || deleted.Deleted != 6 || len(jobs.ids)+len(removals.ids) != 0 {
			t.Errorf("indexed %+v, deleted %+v, still queued %v and %v; want every entry handled once\nengine log: %q",
				indexed, deleted, jobs.ids, removals.ids, engine.log)
		}
	})
}

// A claim never goes below the configured lease: that one guards the waves of other runs.
func TestLeaseSecondsReachesPastTheOldestWaveInFlight(t *testing.T) {
	opt := RunOptions{LeaseSeconds: 600}
	for age, want := range map[time.Duration]int{time.Minute: 600, 20 * time.Minute: 21 * 60} {
		inFlight := []unsettledWave{{claimed: time.Now().Add(-age)}, {claimed: time.Now()}}
		if got := leaseSeconds(opt, inFlight); got != want {
			t.Errorf("oldest wave claimed %s ago: lease %d s, want %d", age, got, want)
		}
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

// A refused wave is retried only when it is settled, and the run may have been stopped by then. The
// retry would go through every entry on a dead context.
func TestDrainRetriesNothingOnceTheRunIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	deleter := deleteBatchFunc(func(context.Context, []int64) error {
		if calls++; calls == 2 {
			cancel()
		}
		return errors.New("payload too large")
	})
	removals := newFakeDeleteStore(11, 12, 13, 14)

	_, _, err := Drain(ctx, Runner{Store: newFakeStore(), Indexer: newFakeIndexer()},
		DeletionRunner{Store: removals, Deleter: deleter}, deleteOptions())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want the cancellation", err)
	}
	if calls != 2 || len(removals.failed) != 0 {
		t.Errorf("%d calls, charged %v; want only the two waves and nobody charged", calls, removals.failed)
	}
}

// A retry is new work for the engine, and a pause means a rebuild needs it. The rejected wave stays
// claimed and comes back when its lease ends.
func TestDrainRetriesNothingOnceTheRunIsPaused(t *testing.T) {
	store, engine := queuedIndexStore(1, 2, 3, 4), &slowEngine{reject: 2}
	opts := deleteOptions()
	opts.Stop = func() bool { return len(engine.log) > 0 }

	_, _, err := Drain(context.Background(), Runner{Store: store, Indexer: engine},
		DeletionRunner{Store: newFakeDeleteStore(), Deleter: engine}, opts)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"index [1 2]", "wait index [1 2]"}; !reflect.DeepEqual(engine.log, want) {
		t.Errorf("engine log = %q, want %q: nothing sent after the pause", engine.log, want)
	}
	if len(store.completed)+len(store.failCalls) != 0 {
		t.Errorf("completed %v, charged %v; want neither", store.completed, store.failCalls)
	}
}

// The last wait comes after the loop is through, and the caller must hear of a stop during it too.
func TestDrainReportsAStopDuringTheLastWait(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	store, engine := queuedIndexStore(1, 2), &slowEngine{waited: cancel}

	_, _, err := Drain(ctx, Runner{Store: store, Indexer: engine},
		DeletionRunner{Store: newFakeDeleteStore(), Deleter: engine}, deleteOptions())
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want the cancellation", err)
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
