package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/ingest/rederive"
	"github.com/strelov1/freehire/internal/platform/db"
)

func (w *scanWindow) configureSearch(flag string, pool *pgxpool.Pool) error {
	switch flag {
	case "", "0":
		return nil
	case "1":
		if w.maxRows < 1 || w.maxRows > 10_000 || w.titlesOnly {
			return errors.New("BACKFILL_DERIVE_SEARCH=1 requires BACKFILL_DERIVE_MAX between 1 and 10000 and BACKFILL_DERIVE_TITLES_ONLY unset")
		}
		w.search = pool
		return nil
	default:
		return errors.New("BACKFILL_DERIVE_SEARCH must be 0 or 1")
	}
}

// updateAndQueue writes one job's facets and queues its search update in the same transaction.
// The reader can run a page ahead of the workers, so the row is read again under a lock: a
// crawl since then must not get the facets of its old content back.
//
// The company slug and fingerprint stay as stored, as in rederive.Reopen: moving a posting to
// another company or role changes other rows too, and only the normal mode does that.
func updateAndQueue(ctx context.Context, pool *pgxpool.Pool, id int64) (bool, error) {
	var updated bool
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL lock_timeout = '5s'"); err != nil {
			return err
		}
		q := db.New(tx)
		if _, err := q.LockJobNoKey(ctx, id); err != nil {
			return err
		}
		j, err := q.GetJob(ctx, id)
		if err != nil {
			return err
		}
		p, _, _ := rederive.Row(j, nil)
		p.CompanySlug, p.RoleFingerprint = j.CompanySlug, j.RoleFingerprint
		if !rederive.FacetsDiffer(p, j) {
			return nil
		}
		if err := q.UpdateJobDerived(ctx, p); err != nil {
			return err
		}
		updated = true
		if j.IsPrivate || j.ClosedAt.Valid || j.DuplicateOf.Valid {
			// Search does not show it, and a duplicate's geography queues its owner (0240).
			return nil
		}
		// A re-stamp, since a wave may already hold the entry with the old facets.
		return q.RequeueSearchOutbox(ctx, id)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil // deleted since the scan, and whoever did that queued the removal
	}
	if err != nil {
		return false, fmt.Errorf("update job %d and queue search: %w", id, err)
	}
	return updated, nil
}
