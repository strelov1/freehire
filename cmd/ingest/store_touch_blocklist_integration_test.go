//go:build integration

package main

import (
	"context"
	"testing"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

// touchBlocked seeds a posting, applies setup (if any) to its row, blocks its company and touches it.
// It returns whether the row is closed afterwards and the run's tally summary.
func touchBlocked(t *testing.T, externalID, setup string) (closed bool, summary string) {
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
	if err := pool.QueryRow(ctx, `SELECT closed_at IS NOT NULL FROM jobs WHERE external_id = $1`, externalID).Scan(&closed); err != nil {
		t.Fatal(err)
	}
	return closed, tally.summary()
}

// A re-listing does not reopen a closed posting of a blocklisted company.
func TestTouch_ClosedPostingOfBlockedCompanyStaysClosed(t *testing.T) {
	closed, summary := touchBlocked(t, "act:touch-blocked",
		`UPDATE jobs SET closed_at = now() - interval '2 days', closed_reason = 'moderated'`)
	if !closed {
		t.Error("blocked company's closed posting was reopened by the touch")
	}
	if want := "himalayas blocked=1"; summary != want {
		t.Errorf("tally = %q, want %q", summary, want)
	}
}

// An open posting of a blocklisted company is closed by its next touch, so blocking a company
// takes its re-listed postings down without a manual delete.
func TestTouch_OpenPostingOfBlockedCompanyIsClosed(t *testing.T) {
	closed, summary := touchBlocked(t, "act:touch-blocked-open", "")
	if !closed {
		t.Error("blocked company's open posting is still open after the touch")
	}
	if want := "himalayas blocked=1"; summary != want {
		t.Errorf("tally = %q, want %q", summary, want)
	}
}
