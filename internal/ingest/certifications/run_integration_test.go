//go:build integration

package certifications

import (
	"context"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

// A programme whose source renames its id keeps its one row and its URL, instead of
// colliding with its own slug and stopping every later run.
func TestRunFollowsARenamedExternalID(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	q := db.New(pool)
	// A new id in the same source, then the programme moving to another source.
	for _, at := range []struct{ source, id string }{{"s", "old-id"}, {"s", "new-id"}, {"other", "its-id"}} {
		rep, err := Run(ctx, q, fakeCounter{}, []Source{
			fakeSource{name: at.source, certs: []Certification{{ExternalID: at.id, Slug: "a", Name: at.id, Category: CategoryOther}}},
		})
		if err != nil || len(rep.Failed) != 0 {
			t.Fatalf("%+v: %v %+v", at, err, rep)
		}
		var rows int
		var source, externalID string
		if err := pool.QueryRow(ctx, `SELECT count(*), max(source), max(external_id) FROM certifications`).Scan(&rows, &source, &externalID); err != nil {
			t.Fatal(err)
		}
		if rows != 1 || source != at.source || externalID != at.id {
			t.Errorf("%+v: %d rows, %q %q", at, rows, source, externalID)
		}
	}
}

// A source that stops listing a programme closes it after three days, not after one missed
// daily run.
func TestRunClosesWhatIsUnseenForThreeDays(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	q := db.New(pool)
	listed := func(slugs ...string) []Source {
		certs := certs(slugs...)
		for i := range certs {
			certs[i].Category = CategoryOther
		}
		return []Source{fakeSource{name: "s", certs: certs}}
	}
	if _, err := Run(ctx, q, fakeCounter{}, listed("kept-a", "kept-b", "two-days", "four-days")); err != nil {
		t.Fatal(err)
	}
	for slug, days := range map[string]int{"two-days": 2, "four-days": 4} {
		if _, err := pool.Exec(ctx,
			`UPDATE certifications SET last_seen_at = now() - make_interval(days => $2) WHERE slug = $1`,
			slug, days); err != nil {
			t.Fatal(err)
		}
	}

	rep, err := Run(ctx, q, fakeCounter{}, listed("kept-a", "kept-b"))
	if err != nil || len(rep.Failed) != 0 {
		t.Fatalf("%v %+v", err, rep)
	}
	rows, err := pool.Query(ctx, `SELECT slug FROM certifications WHERE closed_at IS NOT NULL`)
	if err != nil {
		t.Fatal(err)
	}
	closed, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(closed, []string{"four-days"}) {
		t.Errorf("closed %v, want only four-days", closed)
	}
}
