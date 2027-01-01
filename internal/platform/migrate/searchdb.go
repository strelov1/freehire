package migrate

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/pgerr"
)

// 0360 is immutable. Its CREATE TRIGGER statements take jobs before search_outbox,
// but a refresh miss holds search_outbox when the same transaction upserts jobs.
// Wait briefly on the busy outbox alone. Writers also exist in the opposite order,
// so never queue for a second table while holding the first. Keep all four locks
// through CREATE TRIGGER and the version insert, or release them before sleeping.
func beginMigration(ctx context.Context, conn *pgxpool.Conn, version string) (pgx.Tx, error) {
	if version != "0360_searchdb_bluegreen.sql" {
		return conn.Begin(ctx)
	}

	// Allow a long crawl sweep to finish without blocking writes for its duration.
	const attempts = 91
	for attempt := 1; ; attempt++ {
		tx, err := conn.Begin(ctx)
		if err != nil {
			return nil, err
		}
		_, err = tx.Exec(ctx, `
			SET LOCAL lock_timeout = '250ms';
			LOCK TABLE public.search_outbox IN SHARE ROW EXCLUSIVE MODE;
			LOCK TABLE public.jobs, public.search_delete_outbox, public.searchdb_acked
				IN SHARE ROW EXCLUSIVE MODE NOWAIT;
			SET LOCAL lock_timeout = '`+lockTimeout+`'`)
		if err == nil {
			return tx, nil
		}
		if rollbackErr := tx.Rollback(ctx); rollbackErr != nil {
			return nil, fmt.Errorf("rollback after %w: %w", err, rollbackErr)
		}
		if attempt >= attempts || (!pgerr.IsLockNotAvailable(err) && !pgerr.IsDeadlock(err)) {
			return nil, fmt.Errorf("lock trigger tables (attempt %d): %w", attempt, err)
		}
		if attempt == 1 || attempt%15 == 0 {
			log.Printf("migrate: %s waiting for trigger tables (attempt %d/%d): %v", version, attempt, attempts, err)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}
