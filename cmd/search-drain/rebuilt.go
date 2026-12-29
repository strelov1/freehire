package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/search/search"
	"github.com/strelov1/freehire/internal/search/searchdrain"
)

// publishRebuilt handles the index a SearchDB reindex leaves beside the live one:
// it replays into it what was acknowledged since the scan began and puts it in
// the live one's place. The writer lock keeps new acknowledgements away.
//
// It returns only what must end the run. Any other failure is kept in
// rebuildErr, and the live index and the queues are worked on as usual. The
// position prepare saves then keeps the engine from finishing a publication
// whose reply got lost.
func (r *drainRecovery) publishRebuilt(ctx context.Context, pool *pgxpool.Pool, high int64, opt searchdrain.RunOptions) error {
	err := r.catchUpAndPublish(ctx, pool, high, opt)
	if err == nil {
		return nil
	}
	if errors.Is(err, errDrainPaused) || ctx.Err() != nil {
		return err
	}
	r.rebuildErr = fmt.Errorf("rebuilt index: %w", err)
	log.Printf("SearchDB rebuild not published: %v; the next run tries again, to give it up: DELETE /indexes/%s",
		err, search.RebuiltJobs)
	return nil
}

func (r *drainRecovery) catchUpAndPublish(ctx context.Context, pool *pgxpool.Pool, high int64, opt searchdrain.RunOptions) error {
	start, err := search.ReadJobsPosition(ctx, r.endpoint, r.key, search.RebuiltJobs)
	// No rebuilt index, or one still loading: reindex saves the source last.
	if errors.Is(err, search.ErrNoIndex) || (err == nil && start.Source == "") {
		return nil
	}
	if err != nil {
		return err
	}
	rebuilt := &drainRecovery{conn: r.conn, endpoint: r.endpoint, key: r.key, source: r.source,
		uid: search.RebuiltJobs, start: start, next: start.After, offset: start.Offset}
	if err := rebuilt.checkHistory(high); err != nil {
		return err
	}
	replay := newReplayer(search.NewClient(r.endpoint, r.key, search.WithJobsIndex(search.RebuiltJobs)), pool, opt)
	replayed, rejected, err := rebuilt.catchUp(ctx, replay, start.Seq, high, opt)
	if err != nil {
		return err
	}
	unsettled, refused, err := rebuilt.replayUnsettled(ctx, replay, opt)
	if err != nil {
		return fmt.Errorf("replay unsettled jobs: %w", err)
	}
	// The engine takes only a position saved after the last one of the live index.
	if err := rebuilt.save(ctx, high, false); err != nil {
		return err
	}
	live, err := search.PublishRebuiltJobs(ctx, r.endpoint, r.key, rebuilt.start)
	if err != nil {
		return err
	}
	log.Printf("SearchDB rebuild published: position=%d replay_ids=%d rejected_ids=%d",
		live.Seq, replayed+unsettled, rejected+refused)
	return nil
}

// replayUnsettled applies the queued jobs a run has already taken. It may have
// changed them in the live index and then failed to acknowledge that, so the log
// does not have them, and their leases may outlast this run. Without them a
// posting removed from the live index would be back in search once this one
// replaces it.
func (r *drainRecovery) replayUnsettled(ctx context.Context, replay replayer, opt searchdrain.RunOptions) (replayed, rejected int, err error) {
	rows, err := r.conn.Query(ctx, `
		SELECT job_id FROM search_outbox WHERE claimed_at IS NOT NULL OR attempts > 0
		UNION
		SELECT job_id FROM search_delete_outbox WHERE claimed_at IS NOT NULL OR attempts > 0`)
	if err != nil {
		return 0, 0, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return 0, 0, err
	}
	if len(ids) > 0 {
		log.Printf("SearchDB recovery: %s gets %d queued jobs that a run has already taken", r.uid, len(ids))
	}
	for page := range slices.Chunk(ids, opt.BatchSize) {
		if opt.Stop != nil && opt.Stop() {
			return replayed, rejected, errDrainPaused
		}
		// The refused ones stay in the queue with the attempts they have left.
		refused, err := r.replayPage(ctx, replay, page, opt.Stop)
		if err != nil {
			return replayed, rejected, err
		}
		replayed, rejected = replayed+len(page), rejected+len(refused)
	}
	return replayed, rejected, nil
}
