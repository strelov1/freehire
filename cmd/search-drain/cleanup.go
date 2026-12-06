package main

import (
	"context"
	"log"
	"time"
)

// cleanupBatch is one DELETE's row bound. A reap statement walks the queue looking each
// entry's job up, so a smaller bound keeps each statement and its snapshot short.
const cleanupBatch = 2000

// cleanupDeadline bounds one cleanup invocation. The reap on a large queue costs minutes of
// disk reads (measured 2026-11-16: ~9 min for 72 rows in a 950k queue); what is left waits
// for the next daily run, since the rows it removes are only skipped by Claim, never harmful.
const cleanupDeadline = 30 * time.Minute

// ineligibleReaper deletes up to maxRows search_outbox entries Claim can never take.
type ineligibleReaper interface {
	DeleteIneligibleSearchOutbox(ctx context.Context, maxRows int32) (int64, error)
}

// cleanup is the daily housekeeping run (-cleanup, freehire-search-outbox-cleanup.timer):
// it deletes the entries whose job closed, became a repost, turned private or is gone, batch
// by batch until a batch comes back short. The drain itself never reaps: a reap inside the
// 10-minute drain kept the database busy for minutes on every run.
func cleanup(ctx context.Context, q ineligibleReaper) int {
	ctx, cancel := context.WithTimeout(ctx, cleanupDeadline)
	defer cancel()
	var total int64
	for {
		n, err := q.DeleteIneligibleSearchOutbox(ctx, cleanupBatch)
		total += n
		if err != nil {
			if ctx.Err() != nil {
				log.Printf("search-drain cleanup: stopped at the deadline after %d entries; the next run continues", total)
				return 0
			}
			log.Printf("search-drain cleanup: reap ineligible entries after %d: %v", total, err)
			return 1
		}
		if n < cleanupBatch {
			log.Printf("search-drain cleanup done: reaped=%d", total)
			return 0
		}
	}
}
