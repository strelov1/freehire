//go:build integration

package certifications

import (
	"context"
	"testing"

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
