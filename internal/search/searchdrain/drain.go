package searchdrain

import (
	"cmp"
	"context"
	"fmt"
	"log"
	"slices"
	"time"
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
	// A stop can come during the last wait, after the loop is through.
	return index.stats, remove.stats, cmp.Or(err, ctx.Err())
}

func drain(ctx context.Context, index *run, remove *deletionRun, opt RunOptions) error {
	paused := func() bool { return opt.Stop != nil && opt.Stop() }
	// unsettled are the waves handed to the engine and not waited for yet, oldest first.
	var unsettled []unsettledWave
	settleOldest := func(waves int) {
		if waves == 0 {
			return
		}
		var retries []func()
		for i := 0; i < waves; i++ {
			if retry := unsettled[i].settle(); retry != nil {
				retries = append(retries, retry)
				waves = len(unsettled) // a retry comes after every wave handed over
			}
		}
		// Delete also lets go of the settled waves: each still holds its documents.
		unsettled = slices.Delete(unsettled, 0, waves)
		for _, retry := range retries {
			if paused() {
				log.Print("search-drain: paused, leaving what the engine rejected claimed for lease-expiry retry")
				break
			}
			retry()
		}
		log.Printf("search-drain: progress indexed=%d deleted=%d failed=%d dead=%d",
			index.stats.Indexed, remove.stats.Deleted, index.stats.Failed+remove.stats.Failed,
			index.stats.DeadLettered+remove.stats.DeadLettered)
	}
	// However the run ends, what the engine already holds is completed.
	defer func() { settleOldest(len(unsettled)) }()

	indexDone, deleteDone := false, false
	for !indexDone || !deleteDone {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Checked between waves: a backlog can make one run last hours, and a rebuild reaching its
		// bulk load must stop this run. Queued entries stay queued.
		if paused() {
			log.Printf("search-drain: paused, claiming no more after %d to index and %d to delete",
				index.stats.Claimed, remove.stats.Claimed)
			return nil
		}
		previous := len(unsettled)
		if size := waveSize(opt, remove.stats.Claimed); size > 0 {
			start := time.Now()
			entries, err := remove.claim(ctx, size, leaseSeconds(opt, unsettled))
			if err != nil {
				return fmt.Errorf("claim deletions: %w", err)
			}
			unsettled = append(unsettled, unsettledWave{start, remove.submit(ctx, entries)})
			deleteDone = len(entries) < size || waveSize(opt, remove.stats.Claimed) == 0
		}
		if !indexDone {
			size := waveSize(opt, index.stats.Claimed)
			start := time.Now()
			entries, err := index.claim(ctx, size, leaseSeconds(opt, unsettled))
			if err != nil {
				return fmt.Errorf("claim: %w", err)
			}
			unsettled = append(unsettled, unsettledWave{start, index.submit(ctx, entries)})
			indexDone = len(entries) < size || waveSize(opt, index.stats.Claimed) == 0
		}
		settleOldest(previous)
	}
	return nil
}

// unsettledWave is a wave the engine was handed.
type unsettledWave struct {
	claimed time.Time // just before its claim
	settle  settle
}

// leaseSeconds is the lease the next claim goes by: the configured one, or longer when the oldest
// unsettled wave was claimed before that. Such a wave waits for the reads and the engine tasks of
// its neighbours, and a claim past its lease would take it a second time. The minute covers the
// claim's own way to the database.
func leaseSeconds(opt RunOptions, unsettled []unsettledWave) int {
	if len(unsettled) == 0 {
		return opt.LeaseSeconds
	}
	return max(opt.LeaseSeconds, int((time.Since(unsettled[0].claimed) + time.Minute).Seconds()))
}

// settle waits for a wave the engine was handed and completes it. If the engine rejected the wave,
// retry reads its jobs again and sends them in smaller parts. Run it only once every wave handed
// over so far is settled: settling also writes to facetd, where a removal prepared before the retry
// read its jobs would land after it.
type settle func() (retry func())

// now settles a wave that no other wave was handed over after, and retries it at once if rejected.
func (s settle) now() {
	if retry := s(); retry != nil {
		retry()
	}
}

// handOver gives a wave to the engine through submit and returns the wait for it. Each has the
// whole timeout to itself, because the drain reads other waves in between. ended is why the context
// ended under the one that failed, if it did: such a wave is abandoned, not at fault.
func handOver(ctx context.Context, timeout time.Duration, submit func(context.Context) (Wait, error)) (await func() (ended, err error)) {
	callCtx, cancel := callContext(ctx, timeout)
	defer cancel()
	wait, err := submit(callCtx)
	ended := callCtx.Err()
	return func() (error, error) {
		if err != nil {
			return cmp.Or(ended, ctx.Err()), err // the run may have been stopped since
		}
		callCtx, cancel := callContext(ctx, timeout)
		defer cancel()
		err := wait(callCtx)
		return callCtx.Err(), err
	}
}

// callContext bounds one call to timeout; 0 is no bound.
func callContext(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if timeout <= 0 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, timeout)
}

// waveSize is how many entries the next wave of a queue may claim: a batch, or what is left of the
// queue's budget.
func waveSize(opt RunOptions, claimed int) int {
	if opt.MaxPerRun <= 0 {
		return opt.BatchSize
	}
	return min(opt.BatchSize, opt.MaxPerRun-claimed)
}
