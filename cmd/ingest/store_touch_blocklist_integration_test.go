//go:build integration

package main

import (
	"context"
	"testing"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

// touchBlocked seeds a posting, applies setup (if any) to its row, blocks its company and touches it.
// It returns the row's closed_reason afterwards ("" while open) and the run's tally summary.
func touchBlocked(t *testing.T, externalID, setup string) (closedReason, summary string) {
	t.Helper()
	pool := testdb.Pool(t)
	ctx := context.Background()
	store := newDBStore(pool, 1, nil, newWriteTally(), defaultSeenPolicy())
	seedEnriched(t, pool, store, externalID)
	if setup != "" {
		if _, err := pool.Exec(ctx, setup+` WHERE external_id = $1`, externalID); err != nil {
			t.Fatal(err)
		}
	}
	var slug string
	if err := pool.QueryRow(ctx, `SELECT company_slug FROM jobs WHERE external_id = $1`, externalID).Scan(&slug); err != nil {
		t.Fatal(err)
	}
	// A fresh tally after seeding, so the summary holds only the touch.
	tally := newWriteTally()
	store.tally = tally
	store.blocked = newCompanyBlocklist([]db.ListIngestCompanyBlocklistRow{{CompanySlug: slug}})

	if _, err := store.Touch(ctx, "himalayas", externalID, nil); err != nil {
		t.Fatalf("Touch: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT CASE WHEN closed_at IS NULL THEN '' ELSE closed_reason END FROM jobs WHERE external_id = $1`, externalID).Scan(&closedReason); err != nil {
		t.Fatal(err)
	}
	return closedReason, tally.summary()
}

// A re-listing does not reopen a closed posting of a blocklisted company.
func TestTouch_ClosedPostingOfBlockedCompanyStaysClosed(t *testing.T) {
	reason, summary := touchBlocked(t, "act:touch-blocked",
		`UPDATE jobs SET closed_at = now() - interval '2 days', closed_reason = 'moderated'`)
	// Still the original takedown: a reopen followed by a re-close would read feed_removed.
	if reason != "moderated" {
		t.Errorf("closed_reason = %q, want the original takedown %q kept", reason, "moderated")
	}
	if want := "himalayas blocked=1"; summary != want {
		t.Errorf("tally = %q, want %q", summary, want)
	}
}

// An open posting of a blocklisted company is closed by its next touch, so blocking a company
// takes its re-listed postings down without a manual delete.
func TestTouch_OpenPostingOfBlockedCompanyIsClosed(t *testing.T) {
	reason, summary := touchBlocked(t, "act:touch-blocked-open", "")
	if reason == "" {
		t.Error("blocked company's open posting is still open after the touch")
	}
	if want := "himalayas blocked=1"; summary != want {
		t.Errorf("tally = %q, want %q", summary, want)
	}
}
