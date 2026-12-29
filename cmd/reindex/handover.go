package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/config"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/pgconv"
	"github.com/strelov1/freehire/internal/search/search"
)

// loadedHistory is the place in PostgreSQL's acknowledgement log a full load started from.
type loadedHistory struct {
	source string
	seq    int64
}

// readLoadedHistory must run before the catalogue is read: the loaded SearchDB
// index holds everything acknowledged up to here, and the drain replays the
// rest. It is empty outside SearchDB mode.
func readLoadedHistory(ctx context.Context, pool *pgxpool.Pool) (h loadedHistory, err error) {
	if !search.SearchDBEnabled() {
		return h, nil
	}
	err = pool.QueryRow(ctx, "SELECT source, high_water FROM searchdb_origin WHERE singleton").Scan(&h.source, &h.seq)
	return h, err
}

// rebuildJobs picks how the jobs index is rebuilt. SearchDB's is never swapped
// in here: the drain holds the writer lock, so it alone can bring the new index
// up to date and publish it with nothing acknowledged in between. A standby's is
// published here (standby.go).
func rebuildJobs(client *search.Client, cfg config.Settings, history loadedHistory, standby bool) rebuilder {
	rebuild := client.NewFacetRebuild()
	if !search.SearchDBEnabled() {
		return rebuild
	}
	return &drainPublished{Rebuild: rebuild, endpoint: cfg.MeiliURL, key: cfg.MeiliKey, history: history, standby: standby}
}

// drainPublished is a SearchDB rebuild the next drain run publishes, or on a
// standby this run.
type drainPublished struct {
	*search.Rebuild
	endpoint, key string
	history       loadedHistory
	empty         search.JobsPosition // of the index this run fills
	standby       bool
}

// Prepare notes which index it made. A restart of the engine deletes that one,
// and another reindex could then put its own in the same place.
func (r *drainPublished) Prepare(ctx context.Context) error {
	err := r.Rebuild.Prepare(ctx)
	if err == nil {
		r.empty, err = search.ReadJobsPosition(ctx, r.endpoint, r.key, search.RebuiltJobs)
	}
	return err
}

// Promote records on the new index where the history stood before the scan. The
// drain replays from there.
func (r *drainPublished) Promote(ctx context.Context) error {
	if err := r.Wait(ctx); err != nil {
		return err
	}
	saved, err := search.SaveJobsPosition(ctx, r.endpoint, r.key, search.RebuiltJobs,
		search.JobsCheckpoint{From: r.empty, Source: r.history.source, Seq: r.history.seq})
	if err == nil {
		return r.publish(ctx, saved)
	}
	// Only the reply may be lost, and an error here costs the whole load. Nobody
	// else gives this index a source, and the drain may already have published it.
	for _, uid := range []string{search.RebuiltJobs, search.LiveJobs} {
		now, readErr := search.ReadJobsPosition(ctx, r.endpoint, r.key, uid)
		if readErr == nil && now.Instance == r.empty.Instance && now.Source != "" {
			if uid == search.RebuiltJobs {
				return r.publish(ctx, now)
			}
			return nil
		}
	}
	return fmt.Errorf("save the position of the rebuilt index: %w", err)
}

// publish leaves the writer's rebuild to its drain.
func (r *drainPublished) publish(ctx context.Context, saved search.JobsPosition) error {
	if !r.standby {
		return nil
	}
	return publishStandby(ctx, r.endpoint, r.key, saved)
}

// handOverToDrain settles what the drain still owes after a full load, and
// returns the exit code.
func handOverToDrain(ctx context.Context, q *db.Queries, startedAt time.Time) int {
	// The SearchDB drain records each queued ID for replay after a rollback, so
	// its queue stays.
	if search.SearchDBEnabled() {
		log.Print("reindex: the rebuilt index is not published yet: the next search-drain run catches it up and publishes it")
		return 0
	}

	// Best-effort: the reindex already succeeded, so a purge failure just leaves those rows for the next cycle.
	if n, err := q.DeleteSearchOutboxCreatedBefore(ctx, pgconv.Instant(startedAt)); err != nil {
		log.Printf("reindex: purge stale search_outbox entries: %v", err)
	} else if n > 0 {
		log.Printf("reindex: purged %d stale search_outbox entries queued before this run", n)
	}
	return 0
}
