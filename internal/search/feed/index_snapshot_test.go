package feed

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

type indexQueueStub struct {
	pending pgtype.Timestamptz
	err     error
}

func (q *indexQueueStub) SearchDrainHighWater(context.Context) (pgtype.Timestamptz, error) {
	return q.pending, q.err
}

func TestIndexSnapshot_RetainsLastConfirmedCutoffOnTimeout(t *testing.T) {
	ctx := context.Background()
	now := time.Unix(1_800_000_000, 0)
	pending := now.Add(-time.Hour)
	queue := &indexQueueStub{pending: pgtype.Timestamptz{Time: pending, Valid: true}}
	snapshot := NewIndexSnapshot(queue)
	snapshot.sample(ctx, now)

	queue.err = context.DeadlineExceeded
	later := now.Add(2 * time.Minute)
	snapshot.sample(ctx, later)
	if got, want := snapshot.At(later), pending.Unix()-1; got != want {
		t.Fatalf("cutoff after timeout = %d, want %d", got, want)
	}

	queue.err = nil
	queue.pending = pgtype.Timestamptz{}
	snapshot.sample(ctx, later)
	if got, want := snapshot.At(later.Add(time.Second)), later.Unix()-1; got != want {
		t.Fatalf("cutoff after empty queue sample = %d, want %d", got, want)
	}
}

func TestIndexSnapshot_RefreshesOnDemandAfterExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		snapshot := NewIndexSnapshot(&indexQueueStub{})
		go snapshot.Run(ctx)
		synctest.Wait()
		initial := time.Now().Unix() - 1

		time.Sleep(2 * indexRefreshInterval)
		synctest.Wait()
		if got := snapshot.At(time.Now()); got != initial {
			t.Fatalf("cutoff before demand = %d, want the startup cutoff %d", got, initial)
		}

		synctest.Wait()
		if got, want := snapshot.At(time.Now()), time.Now().Unix()-1; got != want {
			t.Fatalf("cutoff after demand = %d, want %d", got, want)
		}
	})
}
