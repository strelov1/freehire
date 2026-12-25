package searchdrain

import (
	"context"
	"fmt"
	"log"
)

// Drain alternates deletion and indexing waves with independent per-queue budgets.
// A short indexing claim ends its pass so incoming trickles accumulate. Removals
// are checked before every indexing wave, including after a short removal claim.
//
// While the engine works on one pair of waves, Drain reads and hands over the next pair, and only
// then waits for the first. The engine is thus never idle for a read, and it merges the parts of a
// wave that reach it while it is busy into one pass over the index, where an idle one takes the
// first part alone. Everything is read and handed over by one goroutine, so the engine and facetd
// get the waves in the order their rows were read, and a removal cannot be undone by an older
// document of the same job.
func Drain(ctx context.Context, indexing Runner, removals DeletionRunner, opt RunOptions) (Stats, DeletionStats, error) {
	if opt.BatchSize < 1 {
		return Stats{}, DeletionStats{}, fmt.Errorf("search-drain: batch size must be positive")
	}
	index := &run{store: indexing.Store, indexer: indexing.Indexer, opt: opt}
	remove := &deletionRun{store: removals.Store, deleter: removals.Deleter, opt: opt}
	err := drain(ctx, index, remove, opt)
	return index.stats, remove.stats, err
}

func drain(ctx context.Context, index *run, remove *deletionRun, opt RunOptions) error {
	// unsettled are the waves handed to the engine and not waited for yet, oldest first.
	var unsettled []func()
	settle := func(waves int) {
		if waves == 0 {
			return
		}
		for _, wave := range unsettled[:waves] {
			wave()
		}
		unsettled = unsettled[waves:]
		log.Printf("search-drain: progress indexed=%d deleted=%d failed=%d dead=%d",
			index.stats.Indexed, remove.stats.Deleted, index.stats.Failed+remove.stats.Failed,
			index.stats.DeadLettered+remove.stats.DeadLettered)
	}
	// However the run ends, what the engine already holds is completed.
	defer func() { settle(len(unsettled)) }()

	indexDone, deleteDone := false, false
	for !indexDone || !deleteDone {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Checked between waves: a backlog can make one run last hours, and a rebuild reaching its
		// bulk load must stop this run. Queued entries stay queued.
		if opt.Stop != nil && opt.Stop() {
			log.Printf("search-drain: paused, claiming no more after %d to index and %d to delete",
				index.stats.Claimed, remove.stats.Claimed)
			return nil
		}
		previous := len(unsettled)
		if size := waveSize(opt, remove.stats.Claimed); size > 0 {
			entries, err := remove.claim(ctx, size, opt.LeaseSeconds)
			if err != nil {
				return fmt.Errorf("claim deletions: %w", err)
			}
			unsettled = append(unsettled, remove.submit(ctx, entries))
			deleteDone = len(entries) < size || waveSize(opt, remove.stats.Claimed) == 0
		}
		if !indexDone {
			size := waveSize(opt, index.stats.Claimed)
			entries, err := index.claim(ctx, size, opt.LeaseSeconds)
			if err != nil {
				return fmt.Errorf("claim: %w", err)
			}
			unsettled = append(unsettled, index.submit(ctx, entries))
			indexDone = len(entries) < size || waveSize(opt, index.stats.Claimed) == 0
		}
		settle(previous)
	}
	return nil
}

// waveSize is how many entries the next wave of a queue may claim: a batch, or what is left of the
// queue's budget.
func waveSize(opt RunOptions, claimed int) int {
	if opt.MaxPerRun <= 0 {
		return opt.BatchSize
	}
	return min(opt.BatchSize, opt.MaxPerRun-claimed)
}
