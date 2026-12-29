package recentfeed

import (
	"context"
	"log"
	"maps"
	"slices"
	"time"

	"github.com/strelov1/freehire/internal/platform/db"
)

// queueKept is how long a queued job stays for the processes that have not shown it yet. It
// covers a few failed polls and a crawl's transaction, because a row is dated by the start
// of its transaction.
const queueKept = 5 * time.Minute

// Poller reads recent_feed_outbox on a fixed interval inside the long-lived
// cmd/server process and publishes the grouped result to a Broadcaster. The rows stay
// for the other processes, so each remembers what it has published. It is not safe for
// concurrent use.
type Poller struct {
	store       *db.Queries
	broadcaster *Broadcaster
	batchSize   int32
	// shown holds when each job was published here, until its row has expired.
	shown map[int64]time.Time
}

// NewPoller builds a Poller that publishes up to batchSize queued jobs per Poll call.
func NewPoller(store *db.Queries, broadcaster *Broadcaster, batchSize int32) *Poller {
	return &Poller{store: store, broadcaster: broadcaster, batchSize: batchSize, shown: make(map[int64]time.Time)}
}

// Run calls Poll every interval until ctx is cancelled. A failed Poll is logged
// and never stops the loop — a homepage feed missing a few seconds of ticks is
// cosmetic, not a reason to bring down a poller inside the API process.
func (p *Poller) Run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := p.Poll(ctx); err != nil {
				log.Printf("recentfeed: poll: %v", err)
			}
		}
	}
}

// Poll reads one batch, groups it, publishes the resulting entries, and removes the rows
// that every process has had time to read. It is exported so tests can drive one pass
// directly instead of waiting on a ticker.
func (p *Poller) Poll(ctx context.Context) error {
	maps.DeleteFunc(p.shown, func(_ int64, at time.Time) bool { return time.Since(at) > queueKept })
	// Never nil: a NULL list would leave out every job.
	shown := slices.AppendSeq(make([]int64, 0, len(p.shown)), maps.Keys(p.shown))
	kept := int32(queueKept.Seconds())
	rows, err := p.store.ListRecentFeedOutbox(ctx, db.ListRecentFeedOutboxParams{KeptSeconds: kept, Shown: shown, BatchSize: p.batchSize})
	if err != nil {
		return err
	}

	// Stamped here, not in Group, so Group stays pure and one tick's entries share an instant.
	now := time.Now()
	postings := make([]Posting, len(rows))
	for i, r := range rows {
		postings[i] = Posting{Title: r.Title, CompanyName: r.Company, CompanySlug: r.CompanySlug, JobSlug: r.PublicSlug}
		p.shown[r.JobID] = now
	}
	for _, e := range Group(postings) {
		e.ProducedAt = now
		p.broadcaster.Publish(e)
	}
	return p.store.DeleteExpiredRecentFeedOutbox(ctx, kept)
}
