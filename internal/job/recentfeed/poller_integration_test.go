//go:build integration

// Integration test for Poller.Poll against real Postgres: every process publishes each
// queued job once, expired rows leave the queue (recent_feed_outbox, see
// migrations/0144_recent_feed_outbox.sql), and an empty outbox must publish nothing.
// Run with: go test -tags=integration ./internal/job/recentfeed/
// Requires Docker (testcontainers spins up a throwaway Postgres with the migrations).
package recentfeed

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

var pollerJobSeq int

func insertPollerTestJob(t *testing.T, pool *pgxpool.Pool, title, company string) int64 {
	t.Helper()
	pollerJobSeq++
	externalID := fmt.Sprintf("recentfeed-test:%d", pollerJobSeq)
	publicSlug := fmt.Sprintf("recentfeed-test-%d", pollerJobSeq)

	var id int64
	err := pool.QueryRow(context.Background(),
		`INSERT INTO jobs (source, external_id, url, title, company, public_slug)
		 VALUES ('test', $1, 'https://example.com/job', $2, $3, $4)
		 RETURNING id`,
		externalID, title, company, publicSlug).Scan(&id)
	if err != nil {
		t.Fatalf("insert test job: %v", err)
	}
	return id
}

func outboxRowCount(t *testing.T, pool *pgxpool.Pool, jobID int64) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(),
		`SELECT count(*) FROM recent_feed_outbox WHERE job_id = $1`, jobID).Scan(&n); err != nil {
		t.Fatalf("count outbox rows: %v", err)
	}
	return n
}

func TestPoller_PollPublishesEachJobOnce(t *testing.T) {
	pool := testdb.Pool(t)
	q := db.New(pool)
	ctx := context.Background()

	jobID := insertPollerTestJob(t, pool, "Senior Backend Engineer", "Acme")
	if err := q.EnqueueRecentFeedOutbox(ctx, jobID); err != nil {
		t.Fatalf("enqueue: %v", err)
	}

	b := NewBroadcaster(10)
	p := NewPoller(q, b, 100)
	for range 2 {
		if err := p.Poll(ctx); err != nil {
			t.Fatalf("Poll: %v", err)
		}
	}

	backlog, _, cancel := b.Subscribe()
	defer cancel()
	if len(backlog) != 1 {
		t.Fatalf("backlog = %d entries after two polls, want 1: %+v", len(backlog), backlog)
	}
	if backlog[0].Title != "Senior Backend Engineer" || backlog[0].CompanyName != "Acme" {
		t.Errorf("unexpected entry: %+v", backlog[0])
	}
	if backlog[0].Kind != KindSingle {
		t.Errorf("Kind = %q, want %q for a single claimed job", backlog[0].Kind, KindSingle)
	}
	if backlog[0].ProducedAt.IsZero() || time.Since(backlog[0].ProducedAt) > time.Minute {
		t.Errorf("ProducedAt = %v, want stamped to roughly now", backlog[0].ProducedAt)
	}
}

// Both colors of a blue-green release run at once, and the visitors of each need every job.
func TestPoller_EveryProcessPublishesEveryJob(t *testing.T) {
	pool := testdb.Pool(t)
	q := db.New(pool)
	ctx := context.Background()

	if err := q.EnqueueRecentFeedOutbox(ctx, insertPollerTestJob(t, pool, "Data Engineer", "Acme")); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	for _, color := range []string{"blue", "green"} {
		b := NewBroadcaster(10)
		if err := NewPoller(q, b, 100).Poll(ctx); err != nil {
			t.Fatalf("Poll of %s: %v", color, err)
		}
		backlog, _, cancel := b.Subscribe()
		cancel()
		if len(backlog) != 1 {
			t.Errorf("%s shows %d entries, want 1: %+v", color, len(backlog), backlog)
		}
	}
}

// A visitor who comes to a process that has just started sees the last minutes, not an empty list.
func TestPoller_RunPollsAtOnce(t *testing.T) {
	pool := testdb.Pool(t)
	q := db.New(pool)
	ctx, stop := context.WithTimeout(context.Background(), 30*time.Second)
	defer stop()

	if err := q.EnqueueRecentFeedOutbox(ctx, insertPollerTestJob(t, pool, "Data Engineer", "Acme")); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	b := NewBroadcaster(10)
	_, entries, cancel := b.Subscribe()
	defer cancel()
	go NewPoller(q, b, 100).Run(ctx, time.Hour)
	select {
	case <-entries:
	case <-ctx.Done():
		t.Fatal("no entry before the first tick")
	}
}

// A crawl can wait minutes for a lock before it queues its job.
func TestEnqueue_DatesARowByItsWriteNotByItsTransaction(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	jobID := insertPollerTestJob(t, pool, "Data Engineer", "Acme")

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := db.New(tx).EnqueueRecentFeedOutbox(ctx, jobID); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	var later bool
	if err := tx.QueryRow(ctx, `SELECT created_at > now() FROM recent_feed_outbox WHERE job_id = $1`, jobID).Scan(&later); err != nil {
		t.Fatalf("read the row: %v", err)
	}
	if !later {
		t.Error("the row is as old as its transaction")
	}
}

func TestPoller_PollReadsALongQueueInBatches(t *testing.T) {
	pool := testdb.Pool(t)
	q := db.New(pool)
	ctx := context.Background()

	titles := []string{"Data Engineer", "Site Reliability Engineer", "Mobile Developer"}
	for _, title := range titles {
		if err := q.EnqueueRecentFeedOutbox(ctx, insertPollerTestJob(t, pool, title, "Acme")); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
	}

	b := NewBroadcaster(10)
	p := NewPoller(q, b, 2)
	for _, want := range []int{2, 3, 3} {
		if err := p.Poll(ctx); err != nil {
			t.Fatalf("Poll: %v", err)
		}
		backlog, _, cancel := b.Subscribe()
		cancel()
		if len(backlog) != want {
			t.Fatalf("backlog = %d entries, want %d: %+v", len(backlog), want, backlog)
		}
		for i, e := range backlog {
			if e.Title != titles[i] {
				t.Errorf("entry %d is %q, want %q, the oldest first", i, e.Title, titles[i])
			}
		}
	}
}

func TestPoller_PollRemovesExpiredJobsWithoutShowingThem(t *testing.T) {
	pool := testdb.Pool(t)
	q := db.New(pool)
	ctx := context.Background()

	expired := insertPollerTestJob(t, pool, "Data Engineer", "Acme")
	fresh := insertPollerTestJob(t, pool, "Mobile Developer", "Acme")
	for _, id := range []int64{expired, fresh} {
		if err := q.EnqueueRecentFeedOutbox(ctx, id); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
	}
	if _, err := pool.Exec(ctx, `UPDATE recent_feed_outbox SET created_at = now() - $2::interval WHERE job_id = $1`,
		expired, queueKept+time.Second); err != nil {
		t.Fatalf("age the row: %v", err)
	}

	b := NewBroadcaster(10)
	p := NewPoller(q, b, 100)
	p.shown[expired] = time.Now().Add(-queueKept - time.Second)
	if err := p.Poll(ctx); err != nil {
		t.Fatalf("Poll: %v", err)
	}

	backlog, _, cancel := b.Subscribe()
	defer cancel()
	if len(backlog) != 1 || backlog[0].Title != "Mobile Developer" {
		t.Errorf("backlog = %+v, want the fresh job alone", backlog)
	}
	if n := outboxRowCount(t, pool, expired); n != 0 {
		t.Errorf("outbox still holds the expired job")
	}
	if n := outboxRowCount(t, pool, fresh); n != 1 {
		t.Errorf("outbox holds %d row(s) of the fresh job, want 1 for the other processes", n)
	}
	if _, ok := p.shown[expired]; ok || len(p.shown) != 1 {
		t.Errorf("the poller remembers %d job(s), want the fresh one alone", len(p.shown))
	}
}

func TestPoller_PollSkipsPrivateJobs(t *testing.T) {
	pool := testdb.Pool(t)
	q := db.New(pool)
	ctx := context.Background()

	jobID := insertPollerTestJob(t, pool, "Secret Role", "Stealth")
	if _, err := pool.Exec(ctx, `UPDATE jobs SET is_private = true WHERE id = $1`, jobID); err != nil {
		t.Fatalf("mark private: %v", err)
	}
	if err := q.EnqueueRecentFeedOutbox(ctx, jobID); err != nil {
		t.Fatalf("enqueue: %v", err)
	}

	b := NewBroadcaster(10)
	p := NewPoller(q, b, 100)
	if err := p.Poll(ctx); err != nil {
		t.Fatalf("Poll: %v", err)
	}

	backlog, _, cancel := b.Subscribe()
	defer cancel()
	if len(backlog) != 0 {
		t.Errorf("backlog = %d entries for a private job, want 0: %+v", len(backlog), backlog)
	}
}

func TestPoller_PollOnEmptyOutboxPublishesNothing(t *testing.T) {
	pool := testdb.Pool(t)
	q := db.New(pool)
	ctx := context.Background()

	b := NewBroadcaster(10)
	p := NewPoller(q, b, 100)
	if err := p.Poll(ctx); err != nil {
		t.Fatalf("Poll: %v", err)
	}

	backlog, _, cancel := b.Subscribe()
	defer cancel()
	if len(backlog) != 0 {
		t.Errorf("backlog = %d entries on an empty outbox, want 0: %+v", len(backlog), backlog)
	}
}

func TestPoller_PollGroupsABurstAcrossCompanies(t *testing.T) {
	pool := testdb.Pool(t)
	q := db.New(pool)
	ctx := context.Background()

	for i := 0; i < AggregationThreshold; i++ {
		id := insertPollerTestJob(t, pool, "Senior Backend Engineer", fmt.Sprintf("Company %d", i))
		if err := q.EnqueueRecentFeedOutbox(ctx, id); err != nil {
			t.Fatalf("enqueue: %v", err)
		}
	}

	b := NewBroadcaster(10)
	p := NewPoller(q, b, 100)
	if err := p.Poll(ctx); err != nil {
		t.Fatalf("Poll: %v", err)
	}

	backlog, _, cancel := b.Subscribe()
	defer cancel()
	if len(backlog) != 1 {
		t.Fatalf("backlog = %d entries, want 1 aggregated entry: %+v", len(backlog), backlog)
	}
	if backlog[0].Kind != KindAggregate || backlog[0].Count != AggregationThreshold {
		t.Errorf("unexpected entry: %+v", backlog[0])
	}
}
