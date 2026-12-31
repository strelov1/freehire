package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/pgerr"
	"github.com/strelov1/freehire/internal/search/search"
)

type auditSearchDBDocument struct {
	ID          int64      `json:"id"`
	UpdatedAt   *time.Time `json:"updated_at"`
	IsClosed    bool       `json:"is_closed"`
	IsDuplicate bool       `json:"is_duplicate"`
}

// Walk Postgres by ID and the index independently by offset. The latter
// catches orphans even if their source rows predate the acknowledgement log.
// A changing scan may revisit or miss an ID, so both walks repeat.
func auditSearchDB(ctx context.Context, pool *pgxpool.Pool, endpoint, key string, after, offset int64, limit int) (next, nextOffset int64, repair []int64, err error) {
	const route = "/indexes/jobs/drain-audit"
	if limit < 1 || limit > 256 {
		return 0, 0, nil, fmt.Errorf("invalid SearchDB audit page size %d", limit)
	}
	rows, err := pool.Query(ctx, "SELECT id FROM jobs WHERE id > $1 ORDER BY id LIMIT $2", after, limit)
	if err != nil {
		return 0, 0, nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return 0, 0, nil, err
	}
	if len(ids) == limit {
		next = ids[len(ids)-1]
	}
	fields := []string{"id", "updated_at", "is_closed", "is_duplicate"}
	fetch := func(body map[string]any) ([]auditSearchDBDocument, error) {
		body["fields"] = fields
		body["limit"] = limit
		var reply struct{ Results []auditSearchDBDocument }
		if err := search.SearchDBRequest(ctx, endpoint, key, "POST", route, body, &reply); err != nil {
			return nil, err
		}
		if reply.Results == nil || len(reply.Results) > limit {
			return nil, fmt.Errorf("invalid SearchDB audit page")
		}
		return reply.Results, nil
	}
	docs := make(map[int64]auditSearchDBDocument)
	for _, id := range ids {
		docs[id] = auditSearchDBDocument{}
	}
	if len(ids) > 0 {
		forward, err := fetch(map[string]any{"ids": ids})
		if err != nil {
			return 0, 0, nil, err
		}
		for _, doc := range forward {
			if v, ok := docs[doc.ID]; !ok || v.ID != 0 {
				return 0, 0, nil, fmt.Errorf("unexpected audit ID")
			}
			docs[doc.ID] = doc
		}
	}
	page, err := fetch(map[string]any{"offset": offset})
	if err != nil {
		return 0, 0, nil, err
	}
	if len(page) == limit {
		nextOffset = offset + int64(len(page))
	}
	for _, doc := range page {
		if doc.ID <= 0 {
			return 0, 0, nil, fmt.Errorf("invalid audit ID")
		}
		if _, ok := docs[doc.ID]; !ok {
			ids = append(ids, doc.ID)
		}
		docs[doc.ID] = doc
	}
	// Like PrepareSearchDeletions, distinguish retained closed rows from missing ones.
	jobsByID, err := auditedJobs(ctx, pool, ids, true)
	if err != nil {
		return 0, 0, nil, err
	}
	now := time.Now()
	for _, id := range ids {
		wrong, err := needsRepair(ctx, pool, jobsByID[id], docs[id], now)
		if err != nil {
			return 0, 0, nil, err
		}
		if wrong {
			repair = append(repair, id)
		}
	}
	return next, nextOffset, repair, nil
}

// auditedJob is what an audit compares: the flags, and only as much of the
// description as search.Withheld needs.
type auditedJob struct {
	db.Job
	Unread bool // the description, which has 'long' in its place
}

// auditedJobs reads the rows an audit compares, with the employer_deleted ones
// jobs_read hides only if removed is set. The source, last-seen time and
// description are for search.Withheld, which asks if there is any text. The
// size of a long description is known without reading it: a page of them costs
// seconds, and a damaged one would fail the audit. A visible document as old as
// its row was built from this text, so it has some.
func auditedJobs(ctx context.Context, pool *pgxpool.Pool, ids []int64, removed bool) (map[int64]auditedJob, error) {
	rows, err := pool.Query(ctx, `
		SELECT id, is_private, closed_at, duplicate_of, updated_at, source, last_seen_at,
			CASE WHEN octet_length(description) < 2000 THEN description ELSE 'long' END AS description,
			octet_length(description) >= 2000 AS unread
		FROM jobs_read_all WHERE id = ANY($1::bigint[]) AND ($2 OR closed_reason <> 'employer_deleted')`, ids, removed)
	if err != nil {
		return nil, fmt.Errorf("query SearchDB audit jobs: %w", err)
	}
	jobs, err := pgx.CollectRows(rows, pgx.RowToStructByNameLax[auditedJob])
	if err != nil {
		return nil, fmt.Errorf("read SearchDB audit jobs: %w", err)
	}
	byID := make(map[int64]auditedJob, len(jobs))
	for _, job := range jobs {
		byID[job.ID] = job
	}
	return byID, nil
}

// needsRepair reports whether doc disagrees with the row of job, reading a long
// description only to settle a document search rightly hides.
func needsRepair(ctx context.Context, pool *pgxpool.Pool, job auditedJob, doc auditSearchDBDocument, now time.Time) (bool, error) {
	if !searchDBAuditNeedsRepair(job.Job, doc, now) {
		return false, nil
	}
	// Search is right not to show a posting whose long description is all
	// markup, and queueing it would change nothing on any pass.
	if hidden := doc.ID == 0 || doc.IsClosed || doc.IsDuplicate; !job.Unread || !hidden {
		return true, nil
	}
	err := pool.QueryRow(ctx, "SELECT description FROM jobs_read_all WHERE id=$1", job.ID).Scan(&job.Description)
	switch {
	case err == nil:
		return searchDBAuditNeedsRepair(job.Job, doc, now), nil
	case pgerr.IsDataCorrupted(err) || errors.Is(err, pgx.ErrNoRows):
		// The queue reports a damaged description as a dead letter.
		return true, nil
	}
	return false, fmt.Errorf("read SearchDB audit description: %w", err)
}

func searchDBAuditNeedsRepair(job db.Job, doc auditSearchDBDocument, now time.Time) bool {
	found := doc.ID != 0
	if job.ID == 0 || job.IsPrivate {
		return found
	}
	if search.Withheld(job, now, unseenWindows) {
		return found && !doc.IsClosed && !doc.IsDuplicate
	}
	closed := job.ClosedAt.Valid
	duplicate := job.DuplicateOf.Valid
	if !found {
		return !closed && !duplicate
	}
	if closed || duplicate {
		return (closed && !doc.IsClosed) || (duplicate && !doc.IsDuplicate)
	}
	if doc.IsClosed || doc.IsDuplicate {
		return true
	}

	// jobview emits RFC3339 timestamps with whole-second precision.
	if !job.UpdatedAt.Valid {
		return doc.UpdatedAt != nil
	}
	return doc.UpdatedAt == nil || !doc.UpdatedAt.Equal(job.UpdatedAt.Time.Truncate(time.Second))
}
