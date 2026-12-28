//go:build integration

package jobdedup

import (
	"context"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

// The whole run over a real change feed: it ends, it keeps its place, and the next run goes on from there.
func TestPromoteCopiesOverTheChangeFeed(t *testing.T) {
	pool := testdb.Pool(t)
	q := db.New(pool)
	ctx := context.Background()
	ids := map[string]int64{}
	for _, ext := range []string{"original", "copy"} {
		row, err := q.UpsertJob(ctx, db.UpsertJobParams{
			Source: "mojedelo", ExternalID: ext, URL: "https://example.test/" + ext, PublicSlug: ext,
			Title: "Kuhar", Company: "Sovita", CompanySlug: "sovita", Description: "Kuhanje.", Category: "other",
		})
		if err != nil {
			t.Fatalf("insert %s: %v", ext, err)
		}
		ids[ext] = row.ID
	}
	for _, sql := range []string{
		`UPDATE jobs SET duplicate_of_fuzzy = (SELECT id FROM jobs WHERE external_id = 'original') WHERE external_id = 'copy'`,
		`UPDATE jobs SET closed_at = now(), closed_reason = 'unseen' WHERE external_id = 'original'`,
	} {
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}

	now := time.Now().Add(time.Minute) // past the database's clock
	st, err := PromoteCopies(ctx, q, now)
	if err != nil {
		t.Fatal(err)
	}
	if st.Promoted != 1 {
		t.Errorf("promoted %d, want the copy", st.Promoted)
	}
	owner, err := q.GetJobDuplicateOwner(ctx, ids["copy"])
	if err != nil || owner != ids["copy"] {
		t.Errorf("the copy belongs to %d (%v), want it its own original %d", owner, err, ids["copy"])
	}

	again, err := PromoteCopies(ctx, q, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if want := now.Truncate(time.Microsecond).Add(-promoteOverlap); again.Moved != 0 || !again.Since.Equal(want) {
		t.Errorf("the next run moved %d from %s, want nothing from %s", again.Moved, again.Since, want)
	}
}
