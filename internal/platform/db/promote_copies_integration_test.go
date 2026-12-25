//go:build integration

// Integration tests for PromoteCopiesOfClosedJobs: when the original of a duplicate group closes, its open
// copies get a new original at once instead of waiting, listed nowhere, for a marker pass.
// Run with: go test -tags=integration ./internal/platform/db/
package db

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// promotable empties the catalogue and the change feed and inserts one posting per external id, oldest first.
func promotable(t *testing.T, exts ...string) (*pgxpool.Pool, *Queries) {
	t.Helper()
	pool := startPostgres(t)
	q := New(pool)
	truncate(t, pool)
	// No foreign key ties the feed to jobs, and truncate restarts the ids: an earlier test's closings would
	// name this one's postings.
	if _, err := pool.Exec(context.Background(), `TRUNCATE job_changes`); err != nil {
		t.Fatalf("truncate job_changes: %v", err)
	}
	for _, ext := range exts {
		mustUpsert(t, q, withRoleFP(jobWithCompany(ext, "Staff Engineer", "acme"), "fp-"+ext))
	}
	return pool, q
}

func closeFor(t *testing.T, pool *pgxpool.Pool, ext, reason string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`UPDATE jobs SET closed_at = now(), closed_reason = $2 WHERE external_id = $1`, ext, reason); err != nil {
		t.Fatalf("close %s: %v", ext, err)
	}
}

func markCopy(t *testing.T, pool *pgxpool.Pool, ext, column, original string) {
	t.Helper()
	id, _ := dupOf(t, pool, original)
	setOwned(t, pool, ext, column, id)
}

// lastHour asks for everything the test closed.
func lastHour() PromoteCopiesOfClosedJobsParams {
	now := time.Now().Truncate(time.Microsecond)
	return PromoteCopiesOfClosedJobsParams{
		Since:      pgtype.Timestamptz{Time: now.Add(-time.Hour), Valid: true},
		Until:      pgtype.Timestamptz{Time: now.Add(time.Minute), Valid: true},
		MaxEntries: 1000,
	}
}

func promote(t *testing.T, q *Queries, arg PromoteCopiesOfClosedJobsParams) PromoteCopiesOfClosedJobsRow {
	t.Helper()
	// It must never wait for another transaction's rows.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	r, err := q.PromoteCopiesOfClosedJobs(ctx, arg)
	if err != nil {
		t.Fatalf("PromoteCopiesOfClosedJobs: %v", err)
	}
	return r
}

// assertPromoted reads the last hour and checks how many copies were promoted and moved.
func assertPromoted(t *testing.T, q *Queries, promoted, moved int64) {
	t.Helper()
	if r := promote(t, q, lastHour()); r.Promoted != promoted || r.Moved != moved {
		t.Errorf("promoted %d and moved %d, want %d and %d", r.Promoted, r.Moved, promoted, moved)
	}
}

func TestPromoteCopies_TheOldestExactCopyTakesTheGroup(t *testing.T) {
	// The similar copy is older than both exact ones, and an exact copy still goes first.
	pool, q := promotable(t, "original", "similar", "exact-1", "exact-2")
	markCopy(t, pool, "similar", "duplicate_of_fuzzy", "original")
	markCopy(t, pool, "exact-1", "duplicate_of_role", "original")
	markCopy(t, pool, "exact-1", "duplicate_of_fuzzy", "original") // both passes named it
	markCopy(t, pool, "exact-2", "duplicate_of_role", "original")
	closeFor(t, pool, "original", "unseen")
	clearQueues(t, pool)

	assertPromoted(t, q, 1, 3)

	for ext, want := range map[string]string{"exact-1": "", "exact-2": "exact-1", "similar": "exact-1"} {
		if got := dupExt(t, pool, ext); got != want {
			t.Errorf("%s is a copy of %q, want %q", ext, got, want)
		}
	}
	// Each marker stays with the pass that owns it, or that pass could never release it.
	heir, _ := dupOf(t, pool, "exact-1")
	if _, role, fuzzy, _ := ownedMarkers(t, pool, "exact-2"); role != heir || fuzzy != -1 {
		t.Errorf("exact-2 markers: role=%d fuzzy=%d, want role=%d alone", role, fuzzy, heir)
	}
	if _, role, fuzzy, _ := ownedMarkers(t, pool, "similar"); role != -1 || fuzzy != heir {
		t.Errorf("similar markers: role=%d fuzzy=%d, want fuzzy=%d alone", role, fuzzy, heir)
	}
	if ids := queued(t, pool, "search_outbox"); len(ids) != 1 || !ids[heir] {
		t.Errorf("queued for search: %v, want only the new original %d", ids, heir)
	}
	assertPromoted(t, q, 0, 0) // a second read of the same closings
}

func TestPromoteCopies_WithoutAnExactCopyTheOldestSimilarOneTakesTheGroup(t *testing.T) {
	pool, q := promotable(t, "original", "similar-1", "similar-2")
	markCopy(t, pool, "similar-1", "duplicate_of_fuzzy", "original")
	markCopy(t, pool, "similar-2", "duplicate_of_fuzzy", "original")
	closeFor(t, pool, "original", "expired")

	assertPromoted(t, q, 1, 2)

	for ext, want := range map[string]string{"similar-1": "", "similar-2": "similar-1"} {
		if got := dupExt(t, pool, ext); got != want {
			t.Errorf("%s is a copy of %q, want %q", ext, got, want)
		}
	}
}

// The only copy left has nobody to point at it, so no trigger queues it: the statement has to. An entry
// that already waits may have failed for good, or be in the hands of a drain that read the posting as a
// copy and will delete it by its id, so the copy gets a new one.
func TestPromoteCopies_ALoneCopyIsQueuedForSearch(t *testing.T) {
	pool, q := promotable(t, "original", "copy")
	markCopy(t, pool, "copy", "duplicate_of_role", "original")
	closeFor(t, pool, "original", "probe_expired")
	clearQueues(t, pool)
	ctx := context.Background()
	id, _ := dupOf(t, pool, "copy")
	var before, after int64
	if err := pool.QueryRow(ctx, `INSERT INTO search_outbox (job_id, job_posted_at, attempts, last_error, failed_at)
		VALUES ($1, now(), 5, 'engine refused it', now()) RETURNING id`, id).Scan(&before); err != nil {
		t.Fatalf("queue a failed entry: %v", err)
	}

	assertPromoted(t, q, 1, 1)

	if _, dup := dupOf(t, pool, "copy"); dup != -1 {
		t.Errorf("copy is still marked a copy of %d", dup)
	}
	if err := pool.QueryRow(ctx,
		`SELECT id FROM search_outbox WHERE job_id = $1 AND failed_at IS NULL AND attempts = 0`, id).Scan(&after); err != nil {
		t.Fatalf("no live entry for the promoted copy: %v", err)
	}
	if after == before {
		t.Error("the promoted copy kept its old entry, want a new one")
	}
}

// A drain that claimed the copy's entry and then read it as a copy takes it out of the index and deletes
// the entry it claimed. The promotion that came in between has to stay queued.
func TestPromoteCopies_ADrainInFlightDoesNotAcknowledgeThePromotion(t *testing.T) {
	pool, q := promotable(t, "original", "copy")
	ctx := context.Background()
	id, _ := dupOf(t, pool, "copy")
	clearQueues(t, pool)
	if err := q.EnqueueSearchOutbox(ctx, id); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	claimed, err := q.ClaimSearchOutboxBatch(ctx, ClaimSearchOutboxBatchParams{LeaseSeconds: 600, BatchSize: 10})
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claimed %v (%v), want the copy's entry", claimed, err)
	}
	markCopy(t, pool, "copy", "duplicate_of_role", "original")
	closeFor(t, pool, "original", "unseen")

	assertPromoted(t, q, 1, 1)
	if err := q.DeleteSearchOutboxEntries(ctx, []int64{claimed[0].ID}); err != nil {
		t.Fatalf("acknowledge: %v", err)
	}
	if !queued(t, pool, "search_outbox")[id] {
		t.Error("the promoted copy is no longer queued for search")
	}
}

// The role pass elects MIN(id) as well, so it finds nothing to change after a promotion.
func TestPromoteCopies_TheRolePassAgrees(t *testing.T) {
	pool, q := promotable(t)
	for _, ext := range []string{"first", "second", "third"} {
		mustUpsert(t, q, withRoleFP(jobWithCompany(ext, "Staff Engineer", "acme"), "fp-shared"))
	}
	recomputeDuplicates(t, q)
	closeFor(t, pool, "first", "unseen")
	assertPromoted(t, q, 1, 2)

	remarked, err := q.RecomputeRoleDuplicatesForCompanies(context.Background(), []string{"acme"})
	if err != nil {
		t.Fatalf("recompute: %v", err)
	}
	if remarked != 0 {
		t.Errorf("the role pass re-marked %d rows, want 0", remarked)
	}
}

func TestPromoteCopies_LeavesTheRestAlone(t *testing.T) {
	for _, tt := range []struct {
		name, marker, reason string
		then                 string // what happens after the original closed
	}{
		{name: "behind the employer's own posting", marker: "duplicate_of_aggregator", reason: "unseen"},
		{name: "a moderator closed the original", marker: "duplicate_of_role", reason: "moderated"},
		{name: "the original was removed for good", marker: "duplicate_of_role", reason: "employer_deleted"},
		{name: "the employer's own posting is listed", marker: "duplicate_of_role", reason: "ats_covered"},
		{name: "the original is open again", marker: "duplicate_of_role", reason: "unseen",
			then: `UPDATE jobs SET closed_at = NULL WHERE external_id = 'original'`},
		{name: "the copy is closed too", marker: "duplicate_of_role", reason: "unseen",
			then: `UPDATE jobs SET closed_at = now(), closed_reason = 'unseen' WHERE external_id = 'copy'`},
		{name: "the copy is private", marker: "duplicate_of_role", reason: "unseen",
			then: `UPDATE jobs SET is_private = true WHERE external_id = 'copy'`},
		{name: "it closed before the window", marker: "duplicate_of_role", reason: "unseen",
			then: `UPDATE job_changes SET at = at - interval '2 hours'`},
		{name: "it closed after the window", marker: "duplicate_of_role", reason: "unseen",
			then: `UPDATE job_changes SET at = at + interval '2 hours'`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			pool, q := promotable(t, "original", "copy")
			markCopy(t, pool, "copy", tt.marker, "original")
			closeFor(t, pool, "original", tt.reason)
			if tt.then != "" {
				if _, err := pool.Exec(context.Background(), tt.then); err != nil {
					t.Fatalf("%s: %v", tt.then, err)
				}
			}

			assertPromoted(t, q, 0, 0)
			if got := dupExt(t, pool, "copy"); got != "original" {
				t.Errorf("copy is a copy of %q, want it left at the original", got)
			}
		})
	}
}

// One copy is closing in a transaction that has not committed. Waiting for it could deadlock with a marker
// pass; moving the group without it would leave it an original of its own if it stayed open after all.
func TestPromoteCopies_ABusyGroupIsLeftToTheNextRead(t *testing.T) {
	pool, q := promotable(t, "original", "closing", "staying", "other-original", "other-copy")
	markCopy(t, pool, "closing", "duplicate_of_role", "original")
	markCopy(t, pool, "staying", "duplicate_of_role", "original")
	markCopy(t, pool, "other-copy", "duplicate_of_role", "other-original")
	closeFor(t, pool, "original", "unseen")
	closeFor(t, pool, "other-original", "unseen")

	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx,
		`UPDATE jobs SET closed_at = now(), closed_reason = 'unseen' WHERE external_id = 'closing'`); err != nil {
		t.Fatalf("close: %v", err)
	}

	assertPromoted(t, q, 1, 1)
	if got := dupExt(t, pool, "other-copy"); got != "" {
		t.Errorf("other-copy is a copy of %q, want it promoted", got)
	}
	if got := dupExt(t, pool, "staying"); got != "original" {
		t.Errorf("staying is a copy of %q, want its group left alone while a copy is busy", got)
	}

	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	assertPromoted(t, q, 1, 1)
	if got := dupExt(t, pool, "staying"); got != "" {
		t.Errorf("staying is a copy of %q, want it promoted", got)
	}
}

// A crawl refreshes an unchanged posting through its activity row alone, and moving the marker writes that
// row too.
func TestPromoteCopies_ACopyBeingRefreshedIsBusy(t *testing.T) {
	pool, q := promotable(t, "original", "copy")
	markCopy(t, pool, "copy", "duplicate_of_role", "original")
	closeFor(t, pool, "original", "unseen")

	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `UPDATE job_activity SET last_seen_at = now()
		WHERE job_id = (SELECT id FROM jobs WHERE external_id = 'copy')`); err != nil {
		t.Fatalf("refresh: %v", err)
	}

	if r := promote(t, q, lastHour()); r.Found != 1 || r.Moved != 0 {
		t.Errorf("found %d and moved %d, want the busy copy found and left alone", r.Found, r.Moved)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	assertPromoted(t, q, 1, 1)
}

// The next page begins after the last instant of this one, so what shares that instant belongs to it.
func TestPromoteCopies_APageTakesAllOfItsLastInstant(t *testing.T) {
	pool, q := promotable(t, "original-1", "copy-1", "original-2", "copy-2")
	markCopy(t, pool, "copy-1", "duplicate_of_role", "original-1")
	markCopy(t, pool, "copy-2", "duplicate_of_role", "original-2")
	if _, err := pool.Exec(context.Background(), `TRUNCATE job_changes`); err != nil {
		t.Fatalf("truncate job_changes: %v", err)
	}
	closeFor(t, pool, "original-1", "unseen")
	closeFor(t, pool, "original-2", "unseen")
	if _, err := pool.Exec(context.Background(), `UPDATE job_changes SET at = date_trunc('second', now())`); err != nil {
		t.Fatalf("give both closings one instant: %v", err)
	}

	arg := lastHour()
	arg.MaxEntries = 1
	if r := promote(t, q, arg); r.Promoted != 2 || !r.CoveredTo.Time.Before(arg.Until.Time) {
		t.Errorf("promoted %d up to %s, want both copies and the instant of the closings", r.Promoted, r.CoveredTo.Time)
	}
}

func TestPromoteCopies_ReadsOnePageAndSaysHowFarItGot(t *testing.T) {
	pool, q := promotable(t, "original-1", "copy-1", "original-2", "copy-2")
	markCopy(t, pool, "copy-1", "duplicate_of_role", "original-1")
	markCopy(t, pool, "copy-2", "duplicate_of_role", "original-2")
	if _, err := pool.Exec(context.Background(), `TRUNCATE job_changes`); err != nil {
		t.Fatalf("truncate job_changes: %v", err)
	}
	closeFor(t, pool, "original-1", "unseen")
	closeFor(t, pool, "original-2", "unseen")

	arg := lastHour()
	arg.MaxEntries = 1
	arg.Since = promote(t, q, arg).CoveredTo
	if one, two := dupExt(t, pool, "copy-1"), dupExt(t, pool, "copy-2"); one != "" || two != "original-2" {
		t.Errorf("after the first page the copies belong to %q and %q, want only copy-1 promoted", one, two)
	}
	arg.Since = promote(t, q, arg).CoveredTo
	if got := dupExt(t, pool, "copy-2"); got != "" {
		t.Errorf("after the second page copy-2 belongs to %q, want it promoted", got)
	}
	arg.MaxEntries = 1000
	if got := promote(t, q, arg).CoveredTo; !got.Time.Equal(arg.Until.Time) {
		t.Errorf("on the last page it got to %s, want the end asked for, %s", got.Time, arg.Until.Time)
	}
}
