//go:build integration

package db

import (
	"context"
	"slices"
	"testing"
	"time"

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
	unread := []string{externalid.BoardKey("acme-quiet")}

	// Company scope.
	truncate(t, pool)
	crawled, quiet := seed("acme:1"), seed("acme-quiet:1")
	if _, err := q.CloseUnseenJobs(ctx, CloseUnseenJobsParams{Source: "greenhouse", Cutoff: cutoff, CompanySlugs: []string{"acme"}, UnreadBoards: unread}); err != nil {
		t.Fatalf("CloseUnseenJobs: %v", err)
	}
	if open(crawled) || !open(quiet) {
		t.Errorf("company scope: crawled board open=%v (want false), skipped board open=%v (want true)", open(crawled), open(quiet))
	}
	ids, err := q.UnseenJobIDs(ctx, UnseenJobIDsParams{Source: "greenhouse", Cutoff: cutoff, CompanySlugs: []string{"acme"}, UnreadBoards: unread})
	if err != nil || len(ids) != 0 {
		t.Errorf("UnseenJobIDs = (%v, %v), want none: the skipped board's row is not a candidate", ids, err)
	}

	// Source scope.
	truncate(t, pool)
	crawled, quiet = seed("acme:2"), seed("acme-quiet:2")
	if ids, err := q.UnseenJobIDsBySource(ctx, UnseenJobIDsBySourceParams{Source: "greenhouse", Cutoff: cutoff, UnreadBoards: unread}); err != nil || len(ids) != 1 || ids[0] != crawled {
		t.Errorf("UnseenJobIDsBySource = (%v, %v), want [%d]", ids, err, crawled)
	}
	if _, err := q.CloseUnseenJobsBySource(ctx, CloseUnseenJobsBySourceParams{Source: "greenhouse", Cutoff: cutoff, UnreadBoards: unread}); err != nil {
		t.Fatalf("CloseUnseenJobsBySource: %v", err)
	}
	if open(crawled) || !open(quiet) {
		t.Errorf("source scope: crawled board open=%v (want false), skipped board open=%v (want true)", open(crawled), open(quiet))
	}

	// No unread boards at all must still close. A NULL array here would make
	// NOT (key = ANY(NULL)) NULL and silently close nothing, run after run.
	truncate(t, pool)
	seed("acme:3")
	seed("acme-quiet:3")
	if n, err := q.CloseUnseenJobs(ctx, CloseUnseenJobsParams{Source: "greenhouse", Cutoff: cutoff, CompanySlugs: []string{"acme"}}); err != nil || n != 2 {
		t.Errorf("CloseUnseenJobs with no unread boards = (%d, %v), want (2, nil)", n, err)
	}
	if n, err := q.CloseUnseenJobsBySource(ctx, CloseUnseenJobsBySourceParams{Source: "greenhouse", Cutoff: cutoff}); err != nil || n != 0 {
		t.Errorf("CloseUnseenJobsBySource after the company close = (%d, %v), want (0, nil)", n, err)
	}
}

// A board is left out by its key, the text before the first ':' (externalid.BoardKey), matched
// with `=` instead of a LIKE pattern so a list of thousands of boards stays one hash lookup a row.
// Every row of a board must carry its board's key whatever the board's name or the id after the
// colon, and no row of another board may: "Capital_One" is a literal there, not "Capital" + any
// character + "One", and a board whose name extends another's is not that other board.
func TestUnreadBoardKeyMatchesExactlyTheRowsOfTheBoard(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	cutoff := pgTimestamptz(time.Now().Add(-48 * time.Hour))

	for _, board := range []string{"Capital_One", "a%b", "acme"} {
		truncate(t, pool)
		boards := []string{"Capital_One", "CapitalXOne", "a%b", "axxb", "acme", "acme-eu", "acmeco"}
		ids := make(map[string]int64, len(boards))
		for _, b := range boards {
			row, err := ingestUpsert(ctx, q, ingestParams(externalid.Namespace(b, "7:8"), "Engineer"))
			if err != nil {
				t.Fatalf("upsert %s: %v", b, err)
			}
			ageJob(t, pool, row.ID, 60*time.Hour)
			ids[b] = row.ID
		}
		got, err := q.UnseenJobIDsBySource(ctx, UnseenJobIDsBySourceParams{Source: "greenhouse", Cutoff: cutoff, UnreadBoards: []string{externalid.BoardKey(board)}})
		if err != nil {
			t.Fatalf("UnseenJobIDsBySource: %v", err)
		}
		var want []int64
		for _, b := range boards {
			if b != board {
				want = append(want, ids[b])
			}
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("leaving %q out: candidates = %v, want every other board's row %v", board, got, want)
		}
	}
}
