//go:build integration

package main

import (
	"slices"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/pgconv"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

// The block ranges have to cover the heap exactly once: a gap leaves stale rows behind and
// nothing reports it.
func TestTitlesOnly_CoversTheHeapOnPostgres(t *testing.T) {
	ctx := t.Context()
	pool := testdb.Pool(t)
	q := db.New(pool)
	// Every tenth row has a title the rules file. Some rows closed yesterday, inside the window,
	// and some a month ago, outside it.
	if _, err := pool.Exec(ctx, `INSERT INTO jobs (source, external_id, url, title, public_slug, company, company_slug, description, closed_at, closed_reason)
		SELECT 'greenhouse', 'acme:' || g, 'https://example.test/' || g, CASE WHEN g % 10 = 0 THEN 'Accountant' ELSE 'Zzyzx ' || g END,
			'slug-' || g, 'Acme', 'acme', 'Body ' || g,
			CASE WHEN g % 7 = 0 THEN now() - interval '30 days' WHEN g % 11 = 0 THEN now() - interval '1 day' END,
			CASE WHEN g % 7 = 0 OR g % 11 = 0 THEN 'unseen' ELSE '' END
		FROM generate_series(1, 2000) g`); err != nil {
		t.Fatal(err)
	}
	cutoff := time.Now().AddDate(0, 0, -7)

	blocks, err := q.CountJobBlocks(ctx)
	if err != nil || blocks < 3 {
		t.Fatalf("blocks = %d, %v; want several", blocks, err)
	}
	var got []int64
	for from := int64(0); from < blocks; from++ {
		rows, err := q.ListLiveJobTitlesInBlocks(ctx, db.ListLiveJobTitlesInBlocksParams{FromBlock: from, ToBlock: from + 1, ClosedSince: pgconv.Instant(cutoff)})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			got = append(got, r.ID)
		}
	}
	want, err := q.ListLiveJobIDsAfter(ctx, db.ListLiveJobIDsAfterParams{BatchSize: 5000, ClosedSince: pgconv.Instant(cutoff)})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("read %d rows block by block, want the %d live ones once each", len(got), len(want))
	}

	pass, _, err := derivePass(ctx, q, 2, scanWindow{closedSince: cutoff, titlesOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	var filed, live int
	if err := pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE category = 'finance'), count(*) FILTER (WHERE closed_at IS NULL OR closed_at >= $1)
		FROM jobs WHERE title = 'Accountant'`, cutoff).Scan(&filed, &live); err != nil {
		t.Fatal(err)
	}
	if filed != live || pass.Scanned != live || pass.Updated != live {
		t.Errorf("pass %+v filed %d accountants; want the %d live ones and nothing else read", pass, filed, live)
	}
}
