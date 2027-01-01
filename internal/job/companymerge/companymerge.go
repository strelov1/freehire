// Package companymerge is the write side of retiring one company slug into another, shared by
// cmd/merge-companies and a moderator's approval (internal/job/companyrelation) so the
// interruptible procedure cannot drift. See docs/agents/company-identity.md for the step order.
package companymerge

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/job/jobdedup"
	"github.com/strelov1/freehire/internal/platform/db"
)

// Chunk is how many job rows one re-key moves; each chunk is a transaction on the hottest table.
const Chunk = 500

// Retire records that alias now redirects to canonical, and carries the alias's subsidiaries
// over to the canon. It must run BEFORE the jobs move: a run killed in between then leaves a
// redirect to a short count, not a slug with no jobs and no record of where they went.
//
// A recorded merge of alias stays as it is (the canon freezes at first merge). foldedKey is the
// ALIAS's own fold of its name, which is the key ingest will look its other spellings up by.
func Retire(ctx context.Context, q *db.Queries, alias, canonical, foldedKey, reason string) error {
	if _, err := q.InsertCompanySlugAlias(ctx, db.InsertCompanySlugAliasParams{
		AliasSlug:     alias,
		CanonicalSlug: canonical,
		FoldedKey:     foldedKey,
		Reason:        reason,
	}); err != nil {
		return err
	}
	// One level is the rule: the alias's own parent link, and any link that would point the
	// canon at itself, are dropped.
	if err := q.RepointCompanyParentsOnMerge(ctx, db.RepointCompanyParentsOnMergeParams{
		CanonicalSlug: canonical,
		AliasSlug:     alias,
	}); err != nil {
		return err
	}
	return q.DeleteCompanyParentLinksOf(ctx, alias)
}

// RekeyFunc moves up to chunk of alias's jobs onto canonical and reports how many it moved.
type RekeyFunc func(ctx context.Context, alias, canonical string, chunk int) (int64, error)

// Rekey is the RekeyFunc over the real queries.
func Rekey(pool *pgxpool.Pool) RekeyFunc {
	return func(ctx context.Context, alias, canonical string, chunk int) (int64, error) {
		return moveChunk(ctx, pool, canonical, func(q *db.Queries) ([]int64, error) {
			return q.RekeyCompanySlugChunk(ctx, db.RekeyCompanySlugChunkParams{
				CanonicalSlug: canonical,
				AliasSlug:     alias,
				ChunkSize:     int32(chunk), //nolint:gosec // chunk is Chunk (500), far below MaxInt32
			})
		})
	}
}

// moveChunk runs move and gives the rows it returns the role fingerprint of their new page, in one
// transaction: a re-run selects rows by the old slug, so it never comes back to one that moved.
func moveChunk(ctx context.Context, pool *pgxpool.Pool, canonical string, move func(*db.Queries) ([]int64, error)) (int64, error) {
	var ids []int64
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) (err error) {
		q := db.New(tx)
		if ids, err = move(q); err != nil {
			return err
		}
		return jobdedup.RefreshFingerprints(ctx, q, canonical, ids)
	})
	if err != nil {
		return 0, err
	}
	return int64(len(ids)), nil
}

// RekeyRenaming is the RekeyFunc for a moderator's approval: the moved rows also take name (the
// canon's display name) and the open, canonical, public ones are queued for search. A rule-made
// merge (Rekey) leaves jobs.company alone and queues nothing.
func RekeyRenaming(pool *pgxpool.Pool, name string) RekeyFunc {
	return func(ctx context.Context, alias, canonical string, chunk int) (int64, error) {
		return moveChunk(ctx, pool, canonical, func(q *db.Queries) ([]int64, error) {
			return q.RekeyAndRenameCompanySlugChunk(ctx, db.RekeyAndRenameCompanySlugChunkParams{
				CanonicalSlug: canonical,
				AliasSlug:     alias,
				Name:          name,
				ChunkSize:     int32(chunk), //nolint:gosec // chunk is Chunk (500), far below MaxInt32
			})
		})
	}
}

// MoveJobs drains alias's jobs onto canonical, a chunk at a time. Moved rows leave the set,
// so a re-run moves nothing and a stopped run resumes. It stops between chunks when ctx ends;
// what moved is committed.
func MoveJobs(ctx context.Context, rekey RekeyFunc, alias, canonical string, chunk int) (int64, error) {
	var moved int64
	for {
		n, err := rekey(ctx, alias, canonical, chunk)
		if err != nil {
			return moved, fmt.Errorf("re-key %s -> %s: %w", alias, canonical, err)
		}
		if n == 0 {
			return moved, nil
		}
		moved += n
		if err := ctx.Err(); err != nil {
			return moved, err
		}
	}
}

// Reconcile gives each canonical slug that holds jobs a companies row, then removes the row
// of each retired slug no job carries (until then GET /companies/<retired> answers 200, not
// 301). Both statements are scoped to the alias registry, so the next run heals a killed one.
func Reconcile(ctx context.Context, q *db.Queries) (created, removed int64, err error) {
	if created, err = q.InsertMissingCanonicalCompanies(ctx); err != nil {
		return 0, 0, fmt.Errorf("insert canonical companies: %w", err)
	}
	if removed, err = q.DeleteOrphanAliasCompanies(ctx); err != nil {
		return created, 0, fmt.Errorf("delete retired companies: %w", err)
	}
	return created, removed, nil
}
