package rederive

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/job/job"
	"github.com/strelov1/freehire/internal/platform/db"
)

// Reopen reopens a closed posting and re-derives it in the same transaction. A touch writes no
// content, so a posting closed under an older dictionary would otherwise come back with that
// dictionary's facets, and backfill-derive reaches closed rows only within its closed-within
// window. One transaction because the reopen is a one-shot signal: a re-derive that failed after
// a committed reopen would never be retried. The row is locked by the touch, so the derive reads
// the version it writes over. The company slug and fingerprint stay as stored: moving them needs
// the companies reconcile only backfill-derive runs. The row is requeued with a re-stamp,
// superseding the touch's own entry.
func Reopen(ctx context.Context, pool *pgxpool.Pool, params db.TouchJobParams) (db.TouchJobRow, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return db.TouchJobRow{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	qtx := db.New(tx)
	params.AllowReopen = true
	touched, err := qtx.TouchJob(ctx, params)
	if err != nil {
		return db.TouchJobRow{}, err
	}
	if err := job.Observe(ctx, tx, touched.ID, false, touched.ResetStrikes); err != nil {
		return db.TouchJobRow{}, err
	}
	if touched.Reopened {
		j, err := qtx.GetJob(ctx, touched.ID)
		if err != nil {
			return db.TouchJobRow{}, err
		}
		derived, _, _ := Row(j, nil)
		derived.CompanySlug, derived.RoleFingerprint = j.CompanySlug, j.RoleFingerprint
		if FacetsDiffer(derived, j) {
			if err := qtx.UpdateJobDerived(ctx, derived); err != nil {
				return db.TouchJobRow{}, err
			}
		}
		// Re-stamp after writing the final facets. Touch also re-arms its entry;
		// this keeps the re-derived row's search publication explicit in this transaction.
		if err := qtx.RequeueSearchOutbox(ctx, touched.ID); err != nil {
			return db.TouchJobRow{}, err
		}
	}
	return touched, tx.Commit(ctx)
}
