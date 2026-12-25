package searchdrain

import (
	"context"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/pgconv"
)

// changingStore is a store whose jobs change before every read; a job's updated_at counts its reads.
type changingStore struct {
	*fakeStore
	reads, completedAs map[int64]int64
}

func (s *changingStore) Jobs(ctx context.Context, ids []int64) ([]db.Job, error) {
	jobs, err := s.fakeStore.Jobs(ctx, ids)
	for i, job := range jobs {
		s.reads[job.ID]++
		jobs[i].UpdatedAt = pgconv.Instant(time.Unix(s.reads[job.ID], 0))
	}
	return jobs, err
}

func (s *changingStore) Complete(ctx context.Context, entries []Claimed) error {
	for _, e := range entries {
		s.completedAs[e.JobID] = e.JobUpdatedAt.Unix()
	}
	return s.fakeStore.Complete(ctx, entries)
}

// Complete keeps the entry of a job that changed since its document was built, so it has to get the
// version that document was built from: the last one read, when a rejected wave is read again.
func TestRunnerCompletesAnEntryWithTheVersionItIndexed(t *testing.T) {
	for name, c := range map[string]struct {
		maxBatch int
		reads    int64
	}{
		"a wave taken whole":      {0, 1},
		"a wave taken in halves":  {2, 2},
		"a wave taken one by one": {1, 3},
	} {
		t.Run(name, func(t *testing.T) {
			store := &changingStore{newFakeStore(), map[int64]int64{}, map[int64]int64{}}
			seed(store.fakeStore, 1, 2, 3, 4)
			ix := newFakeIndexer()
			ix.maxBatch = c.maxBatch

			stats, err := Runner{Store: store, Indexer: ix}.Run(context.Background(), opt())
			if err != nil || stats.Indexed != 4 {
				t.Fatalf("Run: %+v, %v; want 4 indexed", stats, err)
			}
			for id := int64(1); id <= 4; id++ {
				if got := store.completedAs[id]; got != c.reads {
					t.Errorf("job %d completed as version %d, want %d", id, got, c.reads)
				}
			}
		})
	}
}
