package main

import (
	"context"
	"log"
	"time"

	"github.com/strelov1/freehire/internal/platform/db"
)

// cleanupBatch is how many queued entries one step looks at. Each step is its own statement
// and commits on its own, so a step's snapshot and locks stay short.
const cleanupBatch = 1000

// cleanupDeadline bounds one cleanup invocation. What is left waits for the next daily run,
// since the rows it removes are only skipped by Claim, never harmful.
const cleanupDeadline = 30 * time.Minute

// outboxSweeper walks search_outbox by id, deleting the entries Claim can never take.
type outboxSweeper interface {
	SearchOutboxMaxID(ctx context.Context) (int64, error)
	ReapIneligibleSearchOutboxAfter(ctx context.Context, arg db.ReapIneligibleSearchOutboxAfterParams) (db.ReapIneligibleSearchOutboxAfterRow, error)
}

// cleanup is the daily housekeeping run (-cleanup, freehire-search-outbox-cleanup.timer):
// it deletes the entries whose job closed, became a repost, turned private or is gone. It
// takes the queue's current max id as a ceiling and walks up to it in id order, so each
// entry is read once and entries enqueued meanwhile wait for the next run. The drain itself
// never sweeps the whole queue: a reap inside the 10-minute drain kept the database busy for
// minutes on every run.
func cleanup(ctx context.Context, q outboxSweeper) int {
	ctx, cancel := context.WithTimeout(ctx, cleanupDeadline)
	defer cancel()
	ceiling, err := q.SearchOutboxMaxID(ctx)
	if err != nil {
		log.Printf("search-drain cleanup: read the queue's max id: %v", err)
		return 1
	}
	var cursor, total int64
	for {
		step, err := q.ReapIneligibleSearchOutboxAfter(ctx, db.ReapIneligibleSearchOutboxAfterParams{
			AfterID: cursor, Ceiling: ceiling, MaxRows: cleanupBatch,
		})
		if err != nil {
			if ctx.Err() != nil {
				log.Printf("search-drain cleanup: stopped at the deadline after %d entries; the next run continues", total)
				return 0
			}
			log.Printf("search-drain cleanup: reap ineligible entries after id %d (%d so far): %v", cursor, total, err)
			return 1
		}
		total += step.Reaped
		if step.LastID == 0 {
			log.Printf("search-drain cleanup done: reaped=%d", total)
			return 0
		}
		cursor = step.LastID
	}
}
