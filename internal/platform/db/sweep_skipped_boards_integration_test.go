//go:build integration

package db

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/strelov1/freehire/internal/platform/externalid"
)

// A board the run did not read (skipped in quiet pause or failure cooldown, or left to another
// shard) was not looked at, so its rows' age since last seen says nothing about them: the
// company- and source-scoped closes must leave them open even when another board of the same
// company was crawled. The two boards here share one company slug; only "acme-quiet" is unread.
func TestUnseenSweepsLeaveUnreadBoardsAlone(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	cutoff := pgTimestamptz(time.Now().Add(-48 * time.Hour))

	seed := func(externalID string) int64 {
		t.Helper()
		row, err := ingestUpsert(ctx, q, ingestParams(externalID, "Engineer "+externalID))
		if err != nil {
			t.Fatalf("upsert %s: %v", externalID, err)
		}
		ageJob(t, pool, row.ID, 60*time.Hour)
		return row.ID
	}
	open := func(id int64) bool {
		t.Helper()
		j, err := q.GetJob(ctx, id)
		if err != nil {
			t.Fatalf("get %d: %v", id, err)
		}
		return !j.ClosedAt.Valid
	}
	prefixes, patterns := externalid.SplitBoards([]string{"acme-quiet"})

	// Company scope.
	truncate(t, pool)
	crawled, quiet := seed("acme:1"), seed("acme-quiet:1")
	if _, err := q.CloseUnseenJobs(ctx, CloseUnseenJobsParams{Source: "greenhouse", Cutoff: cutoff, CompanySlugs: []string{"acme"}, SkippedBoardPrefixes: prefixes, SkippedBoardPatterns: patterns}); err != nil {
		t.Fatalf("CloseUnseenJobs: %v", err)
	}
	if open(crawled) || !open(quiet) {
		t.Errorf("company scope: crawled board open=%v (want false), skipped board open=%v (want true)", open(crawled), open(quiet))
	}
	ids, err := q.UnseenJobIDs(ctx, UnseenJobIDsParams{Source: "greenhouse", Cutoff: cutoff, CompanySlugs: []string{"acme"}, SkippedBoardPrefixes: prefixes, SkippedBoardPatterns: patterns})
	if err != nil || len(ids) != 0 {
		t.Errorf("UnseenJobIDs = (%v, %v), want none: the skipped board's row is not a candidate", ids, err)
	}

	// Source scope.
	truncate(t, pool)
	crawled, quiet = seed("acme:2"), seed("acme-quiet:2")
	if ids, err := q.UnseenJobIDsBySource(ctx, UnseenJobIDsBySourceParams{Source: "greenhouse", Cutoff: cutoff, SkippedBoardPrefixes: prefixes, SkippedBoardPatterns: patterns}); err != nil || len(ids) != 1 || ids[0] != crawled {
		t.Errorf("UnseenJobIDsBySource = (%v, %v), want [%d]", ids, err, crawled)
	}
	if _, err := q.CloseUnseenJobsBySource(ctx, CloseUnseenJobsBySourceParams{Source: "greenhouse", Cutoff: cutoff, SkippedBoardPrefixes: prefixes, SkippedBoardPatterns: patterns}); err != nil {
		t.Fatalf("CloseUnseenJobsBySource: %v", err)
	}
	if open(crawled) || !open(quiet) {
		t.Errorf("source scope: crawled board open=%v (want false), skipped board open=%v (want true)", open(crawled), open(quiet))
	}

	// No skipped boards at all must still close. A NULL array here would make the whole
	// NOT (prefix = ANY(NULL) OR ...) NULL and silently close nothing, run after run.
	truncate(t, pool)
	seed("acme:3")
	seed("acme-quiet:3")
	if n, err := q.CloseUnseenJobs(ctx, CloseUnseenJobsParams{Source: "greenhouse", Cutoff: cutoff, CompanySlugs: []string{"acme"}}); err != nil || n != 2 {
		t.Errorf("CloseUnseenJobs with no skipped boards = (%d, %v), want (2, nil)", n, err)
	}
	if n, err := q.CloseUnseenJobsBySource(ctx, CloseUnseenJobsBySourceParams{Source: "greenhouse", Cutoff: cutoff}); err != nil || n != 0 {
		t.Errorf("CloseUnseenJobsBySource after the company close = (%d, %v), want (0, nil)", n, err)
	}
}

// A board's rows are the external_ids that start with "board:". The statements leave a skipped
// board out by comparing the row's own prefixes (up to its first ':' and up to its second) with
// the board's prefix in a hashed array, so a list of thousands of boards stays a lookup a row.
// That must leave out exactly what the LIKE pattern of externalid.BoardPattern leaves out, which
// is what the statements did before and still do for a name the prefixes cannot hold: whatever the
// name (LIKE syntax in it, ':' in it, one board's name starting another's) and whatever follows it
// in the id (a ':', nothing). "cid" and "cid:site", "t:s" and "t:s:x" are one name starting
// another's. Every board below is left out alone, and some together, through all four statements.
func TestSkippedBoardsLeaveOutExactlyTheRowsOfTheirPatterns(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	cutoff := pgTimestamptz(time.Now().Add(-48 * time.Hour))
	truncate(t, pool)

	boards := []string{
		"acme", "acme-eu", "acmeco", "Capital_One", "CapitalXOne", "a%b", "axxb", // no ':'
		"cid", "cid:site", "cid:site2", "cid:other", "x:", ":y", // one ':', and a name another starts with
		"t:s", "t:s:x", "t:s:y", "t:s:x:z", // two or more
	}
	var externalIDs []string
	for _, board := range boards {
		for _, id := range []string{"7", "7:8", "", "s:x:9"} {
			externalIDs = append(externalIDs, externalid.Namespace(board, id))
		}
	}
	// A row with no board in it, one with an empty board, and a board's name alone.
	externalIDs = append(externalIDs, "plain", ":boardless", "acme", "cid:site")
	slices.Sort(externalIDs)
	for _, externalID := range slices.Compact(externalIDs) {
		row, err := ingestUpsert(ctx, q, ingestParams(externalID, "Engineer"))
		if err != nil {
			t.Fatalf("upsert %q: %v", externalID, err)
		}
		ageJob(t, pool, row.ID, 60*time.Hour)
	}

	// sorted unwraps a query's result.
	sorted := func(ids []int64, err error) []int64 {
		t.Helper()
		if err != nil {
			t.Fatalf("query: %v", err)
		}
		slices.Sort(ids)
		return ids
	}
	// closedBy runs a close in a transaction it rolls back, and returns the ids it closed.
	closedBy := func(closeUnseen func(*Queries) error) []int64 {
		t.Helper()
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if err := closeUnseen(New(tx)); err != nil {
			t.Fatalf("close: %v", err)
		}
		rows, err := tx.Query(ctx, "SELECT id FROM jobs WHERE closed_at IS NOT NULL")
		if err != nil {
			t.Fatalf("read closed: %v", err)
		}
		return sorted(pgx.CollectRows(rows, pgx.RowTo[int64]))
	}

	check := func(left ...string) {
		t.Helper()
		// What the statements took before: the rows no LIKE pattern of a left-out board matches.
		patterns := make([]string, len(left))
		for i, board := range left {
			patterns[i] = externalid.BoardPattern(board)
		}
		rows, err := pool.Query(ctx, "SELECT id FROM jobs WHERE NOT (external_id LIKE ANY($1::text[]))", patterns)
		if err != nil {
			t.Fatalf("LIKE reference: %v", err)
		}
		want := sorted(pgx.CollectRows(rows, pgx.RowTo[int64]))

		prefixes, likes := externalid.SplitBoards(left)
		got := map[string][]int64{
			"UnseenJobIDsBySource": sorted(q.UnseenJobIDsBySource(ctx, UnseenJobIDsBySourceParams{Source: "greenhouse", Cutoff: cutoff, SkippedBoardPrefixes: prefixes, SkippedBoardPatterns: likes})),
			"UnseenJobIDs":         sorted(q.UnseenJobIDs(ctx, UnseenJobIDsParams{Source: "greenhouse", Cutoff: cutoff, CompanySlugs: []string{"acme"}, SkippedBoardPrefixes: prefixes, SkippedBoardPatterns: likes})),
			"CloseUnseenJobsBySource": closedBy(func(tq *Queries) error {
				_, err := tq.CloseUnseenJobsBySource(ctx, CloseUnseenJobsBySourceParams{Source: "greenhouse", Cutoff: cutoff, SkippedBoardPrefixes: prefixes, SkippedBoardPatterns: likes})
				return err
			}),
			"CloseUnseenJobs": closedBy(func(tq *Queries) error {
				_, err := tq.CloseUnseenJobs(ctx, CloseUnseenJobsParams{Source: "greenhouse", Cutoff: cutoff, CompanySlugs: []string{"acme"}, SkippedBoardPrefixes: prefixes, SkippedBoardPatterns: likes})
				return err
			}),
		}
		for statement, ids := range got {
			if !slices.Equal(ids, want) {
				t.Errorf("%s leaving %q out: ids = %v, want %v", statement, left, ids, want)
			}
		}
	}

	check()
	check(boards...)
	for _, board := range boards {
		check(board)
	}
	// Several at once, mixing the shapes: the prefixes of all of them share one array.
	check("acme", "cid:site", "t:s:x")
	check("cid", "cid:site")
	check("cid:site", "cid:site2", "cid:other")
	check("t:s", "t:s:x", "t:s:y", "t:s:x:z")
	check("Capital_One", "a%b", "x:", ":y")
}

// An employer's boards share the first half of their names (adp's are "cid:ccId"). Leaving one out
// must not shield its sibling, or a board in a quiet pause keeps the postings of every board of
// its employer open past the window.
func TestSkippedBoardDoesNotShieldItsSibling(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	cutoff := pgTimestamptz(time.Now().Add(-48 * time.Hour))
	truncate(t, pool)

	seed := func(externalID string) int64 {
		row, err := ingestUpsert(ctx, q, ingestParams(externalID, "Engineer"))
		if err != nil {
			t.Fatalf("upsert %s: %v", externalID, err)
		}
		ageJob(t, pool, row.ID, 60*time.Hour)
		return row.ID
	}
	read, paused := seed("cid:ccA:1"), seed("cid:ccB:1")

	prefixes, patterns := externalid.SplitBoards([]string{"cid:ccB"})
	ids, err := q.UnseenJobIDs(ctx, UnseenJobIDsParams{Source: "greenhouse", Cutoff: cutoff, CompanySlugs: []string{"acme"}, SkippedBoardPrefixes: prefixes, SkippedBoardPatterns: patterns})
	if err != nil || len(ids) != 1 || ids[0] != read {
		t.Errorf("UnseenJobIDs = (%v, %v), want only the read sibling %d, not the paused board's %d", ids, err, read, paused)
	}
}
