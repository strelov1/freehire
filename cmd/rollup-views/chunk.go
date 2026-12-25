package main

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/db"
)

// applyChunkRows is how many rows one statement writes. A file's chunks share a transaction,
// so it only bounds the size of a statement. A var only so tests can shrink it.
var applyChunkRows = 20_000

// viewDeltas is how much this run moved each job's total, for the index write at the end of
// the run (pushViewCounts). Package state is fine for a run-once worker.
var viewDeltas = map[int64]int64{}

// errAlreadyApplied reports a file another run has applied.
var errAlreadyApplied = errors.New("view log file already applied")

// viewRow is one (day, job) pair's views in one file. The nginx pass fills total and page, the
// agent pass fills agent.
type viewRow struct {
	jobID              int64
	day                pgtype.Date
	total, page, agent int32
}

// views is what the row adds to the job's total.
func (r viewRow) views() int64 { return int64(r.total) + int64(r.agent) }

// compareRows orders rows by job id, then day: neighbours share index pages, and it is the
// order a file left half applied resumes in (see resumeAfterCursor).
func compareRows(a, b viewRow) int {
	return cmp.Or(cmp.Compare(a.jobID, b.jobID), a.day.Time.Compare(b.day.Time))
}

// applyFile adds one file's rows, sorted by compareRows, and marks the file processed. It
// returns the views added, or errAlreadyApplied.
//
// One transaction, so whoever reads the day finds the whole file or none of it: the social digest
// once ranked a day that was a third applied. It can run for minutes because it locks no `jobs`
// row, which is what ingest waits on; this worker is the only writer of the tables it does lock.
func applyFile(ctx context.Context, pool *pgxpool.Pool, sig int64, name string, rows []viewRow) (int, error) {
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		claimed, err := q.MarkViewLogFileProcessed(ctx, db.MarkViewLogFileProcessedParams{Signature: sig, Filename: name})
		if err != nil {
			return err
		}
		if claimed == 0 {
			return errAlreadyApplied
		}
		if rows, err = resumeAfterCursor(ctx, q, sig, rows); err != nil {
			return err
		}
		for chunk := range slices.Chunk(rows, applyChunkRows) {
			if err := q.ApplyViews(ctx, applyParams(chunk)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	applied := 0
	for _, r := range rows {
		applied += int(r.views())
		viewDeltas[r.jobID] += r.views()
	}
	return applied, nil
}

// resumeAfterCursor drops the rows an earlier version of this worker already applied: it
// committed a file in chunks and kept the last key in view_log_cursors.
// shortcut: remove it with that table once every file on the host was applied by this version
// (logs live 14 days).
func resumeAfterCursor(ctx context.Context, q *db.Queries, sig int64, rows []viewRow) ([]viewRow, error) {
	cur, err := q.GetViewLogCursor(ctx, sig)
	if errors.Is(err, pgx.ErrNoRows) {
		return rows, nil
	}
	if err != nil {
		return nil, err
	}
	next, found := slices.BinarySearchFunc(rows, viewRow{jobID: cur.JobID, day: cur.Day}, compareRows)
	if found {
		next++
	}
	return rows[next:], nil
}

func applyParams(rows []viewRow) db.ApplyViewsParams {
	var p db.ApplyViewsParams
	for _, r := range rows {
		p.Days = append(p.Days, r.day)
		p.JobIds = append(p.JobIds, r.jobID)
		p.Uniques = append(p.Uniques, r.total)
		p.PageUniques = append(p.PageUniques, r.page)
		p.AgentUniques = append(p.AgentUniques, r.agent)
	}
	return p
}

// fillViewCounts totals job_daily_views into job_view_counts when that is empty. It must come
// before any apply: one applied row would make the table look filled.
func fillViewCounts(ctx context.Context, pool *pgxpool.Pool) (int64, error) {
	return withLocal(ctx, pool, "work_mem = '1GB'", func(q *db.Queries) (int64, error) {
		return q.FillJobViewCounts(ctx)
	})
}

// withLocal runs one query in a transaction under one SET LOCAL setting.
func withLocal[T any](ctx context.Context, pool *pgxpool.Pool, setting string, query func(*db.Queries) (T, error)) (T, error) {
	var result T
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL "+setting); err != nil {
			return err
		}
		var err error
		result, err = query(db.New(tx))
		return err
	})
	return result, err
}
