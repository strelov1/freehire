package main

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/db"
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
	rows, err := pool.Query(ctx, "SELECT id FROM jobs WHERE id > $1 AND $1 >= 0 ORDER BY id LIMIT $2", after, limit)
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
	var page []auditSearchDBDocument
	if offset >= 0 {
		page, err = fetch(map[string]any{"offset": offset})
		if err != nil {
			return 0, 0, nil, err
		}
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
	// jobs_read hides employer_deleted postings. Like PrepareSearchDeletions,
	// distinguish retained closed rows from missing ones. Include the source,
	// last-seen time and description for search.Withheld.
	rows, err = pool.Query(ctx, `
		SELECT id, is_private, closed_at, duplicate_of, updated_at, source, last_seen_at, description
		FROM jobs_read_all WHERE id = ANY($1::bigint[])`, ids)
	if err != nil {
		return 0, 0, nil, fmt.Errorf("query SearchDB audit jobs: %w", err)
	}
	jobs, err := pgx.CollectRows(rows, pgx.RowToStructByNameLax[db.Job])
	if err != nil {
		return 0, 0, nil, fmt.Errorf("read SearchDB audit jobs: %w", err)
	}
	jobsByID := make(map[int64]db.Job, len(jobs))
	for _, job := range jobs {
		jobsByID[job.ID] = job
	}
	now := time.Now()
	for _, id := range ids {
		if searchDBAuditNeedsRepair(jobsByID[id], docs[id], now) {
			repair = append(repair, id)
		}
	}
	return next, nextOffset, repair, nil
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
