package main

import (
	"context"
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

// handOverToDrain settles what the drain still owes after a full load, and
// returns the exit code.
func handOverToDrain(ctx context.Context, cfg config.Settings, q *db.Queries, history loadedHistory, startedAt time.Time) int {
	// The SearchDB drain records each queued ID for replay after a rollback, so
	// its queue stays. It gets the position instead, and reads stay closed until
	// it has replayed from there.
	if search.SearchDBEnabled() {
		from, err := search.ReadJobsPosition(ctx, cfg.MeiliURL, cfg.MeiliKey)
		if err == nil {
			_, err = search.SaveJobsPosition(ctx, cfg.MeiliURL, cfg.MeiliKey,
				search.JobsCheckpoint{From: from, Source: history.source, Seq: history.seq})
		}
		if err != nil {
			log.Printf("reindex: the index is loaded but its position is not saved: %v; run: search-drain -loaded-at=%d", err, history.seq)
			return 1
		}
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
