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
	// Every tenth row has a title the rules file; every seventh closed before the window.
	if _, err := pool.Exec(ctx, `INSERT INTO jobs (source, external_id, url, title, public_slug, company, company_slug, description, closed_at, closed_reason)
		SELECT 'greenhouse', 'acme:' || g, 'https://example.test/' || g, CASE WHEN g % 10 = 0 THEN 'Accountant' ELSE 'Zzyzx ' || g END,
			'slug-' || g, 'Acme', 'acme', 'Body ' || g, CASE WHEN g % 7 = 0 THEN now() - interval '30 days' END, CASE WHEN g % 7 = 0 THEN 'unseen' ELSE '' END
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
	var filed, stale int
	if err := pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE category = 'finance'), count(*) FILTER (WHERE category = '' AND title = 'Accountant' AND closed_at IS NULL)
		FROM jobs`).Scan(&filed, &stale); err != nil {
		t.Fatal(err)
	}
	if filed == 0 || stale != 0 || filed != pass.Scanned || pass.Updated != pass.Scanned {
		t.Errorf("pass %+v filed %d accountants and left %d; want every open one filed and nothing else read", pass, filed, stale)
	}
}
