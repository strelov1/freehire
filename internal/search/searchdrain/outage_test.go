package searchdrain_test

import (
	"context"
	"testing"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/search/search"
	"github.com/strelov1/freehire/internal/search/searchdrain"
)

// unreachableURL refuses connections at once, which is what a stopped Meilisearch looks like.
const unreachableURL = "http://127.0.0.1:1"

// leaseStore is an outbox in memory: Fail dead-letters at maxAttempts, and expireLeases models
// the lease running out between two cron runs.
type leaseStore struct {
	ids      []int64
	attempts map[int64]int
	dead     map[int64]bool
	leased   map[int64]bool
	done     map[int64]bool
}

func newLeaseStore(n int) *leaseStore {
	s := &leaseStore{attempts: map[int64]int{}, dead: map[int64]bool{}, leased: map[int64]bool{}, done: map[int64]bool{}}
	for id := int64(1); id <= int64(n); id++ {
		s.ids = append(s.ids, id)
	}
	return s
}

func (s *leaseStore) expireLeases() { s.leased = map[int64]bool{} }

func (s *leaseStore) Claim(_ context.Context, batch, _ int) ([]searchdrain.Claimed, error) {
	var out []searchdrain.Claimed
	for _, id := range s.ids {
		if len(out) == batch {
			break
		}
		if s.dead[id] || s.leased[id] || s.done[id] {
			continue
		}
		s.leased[id] = true
		out = append(out, searchdrain.Claimed{OutboxID: id, JobID: id})
	}
	return out, nil
}

func (s *leaseStore) Jobs(_ context.Context, ids []int64) ([]db.Job, error) {
	out := make([]db.Job, len(ids))
	for i, id := range ids {
		out[i] = db.Job{ID: id}
	}
	return out, nil
}

func (s *leaseStore) Complete(_ context.Context, entries []searchdrain.Claimed) error {
	for _, e := range entries {
		s.done[e.OutboxID] = true
	}
	return nil
}

func (s *leaseStore) Fail(_ context.Context, outboxID int64, _ string, maxAttempts int) (bool, error) {
	s.attempts[outboxID]++
	if s.attempts[outboxID] >= maxAttempts {
		s.dead[outboxID] = true
		return true, nil
	}
	return false, nil
}

func (s *leaseStore) Reap(context.Context, int) (int64, error) { return 0, nil }

// unreachableIndexer pushes through the real client, so the error is the one the SDK reports.
type unreachableIndexer struct{ c *search.Client }

func (u unreachableIndexer) IndexBatch(ctx context.Context, jobs []db.Job) (searchdrain.Wait, error) {
	docs := make([]search.JobDocument, len(jobs))
	for i, j := range jobs {
		docs[i] = search.JobDocument{ID: j.ID}
	}
	index := u.c.Async()
	return index.Wait, index.IndexJobs(ctx, docs)
}

// hardDeleteOnly is what facetDeleter does for a wave of private or missing jobs: no closes or
// markers, only a physical delete.
type hardDeleteOnly struct{ c *search.Client }

func (h hardDeleteOnly) DeleteBatch(ctx context.Context, ids []int64) (searchdrain.Wait, error) {
	remove := h.c.Async()
	if err := remove.CloseJobs(ctx, nil); err != nil {
		return nil, err
	}
	return remove.Wait, remove.DeleteJobs(ctx, ids)
}

// An unreachable engine is not the entries' fault: three runs against it must leave every
// healthy entry claimable instead of dead-lettering it, since nothing re-queues a dead letter.
func TestMeiliOutageDoesNotDeadLetterQueuedJobs(t *testing.T) {
	store := newLeaseStore(10)
	runner := searchdrain.Runner{Store: store, Indexer: unreachableIndexer{search.NewClient(unreachableURL, "key")}}
	opt := searchdrain.RunOptions{BatchSize: 4, LeaseSeconds: 600, MaxAttempts: 3}

	for run := 1; run <= 3; run++ {
		stats, err := runner.Run(context.Background(), opt)
		if err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
		if stats.Failed != 0 || stats.DeadLettered != 0 {
			t.Fatalf("run %d: stats = %+v, want no failed or dead-lettered entries", run, stats)
		}
		store.expireLeases()
	}
	if len(store.dead) != 0 || len(store.attempts) != 0 {
		t.Errorf("dead-lettered %d, charged %d of 10 healthy entries; want 0 and 0", len(store.dead), len(store.attempts))
	}
}

// The same outage must not dead-letter removals: a private or deleted job whose removal is
// dead-lettered stays publicly searchable, and nothing re-queues a job that is gone.
func TestMeiliOutageDoesNotDeadLetterRemovals(t *testing.T) {
	store := newLeaseStore(4)
	runner := searchdrain.DeletionRunner{Store: deletionStore{store}, Deleter: hardDeleteOnly{search.NewClient(unreachableURL, "key")}}
	opt := searchdrain.RunOptions{BatchSize: 4, LeaseSeconds: 600, MaxAttempts: 3}

	for run := 1; run <= 3; run++ {
		stats, err := runner.Run(context.Background(), opt)
		if err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
		if stats.Failed != 0 || stats.DeadLettered != 0 {
			t.Fatalf("run %d: stats = %+v, want no failed or dead-lettered removals", run, stats)
		}
		store.expireLeases()
	}
	if len(store.dead) != 0 || len(store.attempts) != 0 {
		t.Errorf("dead-lettered %d, charged %d of 4 removals; want 0 and 0", len(store.dead), len(store.attempts))
	}
}

// deletionStore narrows leaseStore to the removal queue's port.
type deletionStore struct{ *leaseStore }
