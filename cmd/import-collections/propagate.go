package main

import (
	"context"
	"fmt"
	"log"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/pgerr"
	"github.com/strelov1/freehire/internal/platform/worker"
)

// propagateBatchSize bounds how many job rows one statement locks, so locks are held
// briefly and the run does not deadlock against live ingest writers.
const propagateBatchSize = 1000

// maxDeadlockRetries is how many times one batch is re-run after a deadlock abort. A batch
// that keeps losing is real contention and fails the run rather than spinning.
const maxDeadlockRetries = 5

// deadlockBackoff is the base pause before a retry, multiplied by the attempt.
var deadlockBackoff = time.Second

type collectionsCopier interface {
	CopyCompanyCollectionsToJobs(ctx context.Context, ids []int64) (int64, error)
}

// propagate copies the companies' collection sets onto the open postings that carry another
// one and queues those for search. Call it after companies.collections is written: opening
// the replica waits until it has replayed those writes.
//
// It looks for every outdated posting, not for those of the companies this run changed, so it
// also covers one that moved to another company, and what a run that died halfway left behind.
func propagate(ctx context.Context, pool *pgxpool.Pool) (int64, error) {
	analytics, err := worker.AnalyticsPool(ctx, pool)
	if err != nil {
		return 0, fmt.Errorf("analytics database: %w", err)
	}
	defer analytics.Close()
	ids, err := worker.RetryStandbyConflict(ctx, "ListJobsWithOutdatedCollections", func() ([]int64, error) {
		return db.New(analytics).ListJobsWithOutdatedCollections(ctx)
	})
	if err != nil {
		return 0, fmt.Errorf("list outdated jobs: %w", err)
	}
	log.Printf("import-collections: %d open jobs carry an outdated set", len(ids))
	return copyToJobs(ctx, db.New(pool), ids)
}

// copyToJobs updates the listed postings a batch at a time. Each batch is its own transaction,
// so a failure leaves the batches before it committed.
func copyToJobs(ctx context.Context, q collectionsCopier, ids []int64) (int64, error) {
	var total int64
	for batch := range slices.Chunk(ids, propagateBatchSize) {
		n, err := copyBatch(ctx, q, batch)
		if err != nil {
			return total, fmt.Errorf("batch from id %d (%d jobs already updated): %w", batch[0], total, err)
		}
		total += n
	}
	return total, nil
}

// copyBatch runs one batch, retrying it while it loses deadlocks.
func copyBatch(ctx context.Context, q collectionsCopier, batch []int64) (int64, error) {
	for attempt := 1; ; attempt++ {
		n, err := q.CopyCompanyCollectionsToJobs(ctx, batch)
		if err == nil || !pgerr.IsDeadlock(err) || attempt > maxDeadlockRetries {
			return n, err
		}
		log.Printf("import-collections: batch from id %d deadlocked (attempt %d), retrying", batch[0], attempt)
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-time.After(time.Duration(attempt) * deadlockBackoff):
		}
	}
}
