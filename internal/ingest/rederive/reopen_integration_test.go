//go:build integration

package rederive

import (
	"testing"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

// A reopened posting comes back with today's facets and its own company; one past its stored
// deadline stays closed and is not re-derived.
func TestReopenReDerivesWhatItReopens(t *testing.T) {
	ctx := t.Context()
	pool := testdb.Pool(t)
	const setup = `INSERT INTO jobs (source, external_id, url, title, public_slug, company, company_slug, closed_at, closed_reason, application_deadline)
		VALUES ('lever', $1, 'https://jobs.lever.co/acme/' || $1, 'Contract Backend Engineer (Outside IR35)', $1, 'Acme Ltd', 'acme-merged', now(), 'unseen', $2::text::date)`
	for id, deadline := range map[string]any{"listed-again": nil, "past-deadline": "2020-01-01"} {
		if _, err := pool.Exec(ctx, setup, id, deadline); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `UPDATE job_activity SET liveness_strikes = 1`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM search_outbox`); err != nil {
		t.Fatal(err)
	}

	for id, want := range map[string]struct {
		open       bool
		engagement int
		queued     int
	}{
		"listed-again":  {open: true, engagement: 1, queued: 1},
		"past-deadline": {},
	} {
		touched, err := Reopen(ctx, pool, db.TouchJobParams{Source: "lever", ExternalID: id})
		if err != nil {
			t.Fatalf("Reopen(%s): %v", id, err)
		}
		if touched.Reopened != want.open {
			t.Errorf("Reopen(%s).Reopened = %t, want %t", id, touched.Reopened, want.open)
		}
		var open bool
		var engagement, queued, strikes int
		var company string
		if err := pool.QueryRow(ctx, `SELECT j.closed_at IS NULL, cardinality(j.engagement), j.company_slug, a.liveness_strikes,
				(SELECT count(*) FROM search_outbox o WHERE o.job_id = j.id)
			FROM jobs j JOIN job_activity a ON a.job_id = j.id WHERE j.external_id = $1`, id).
			Scan(&open, &engagement, &company, &strikes, &queued); err != nil {
			t.Fatal(err)
		}
		if open != want.open || engagement != want.engagement || queued != want.queued {
			t.Errorf("%s: open=%t engagement=%d queued=%d, want %+v", id, open, engagement, queued, want)
		}
		if company != "acme-merged" {
			t.Errorf("%s: company slug = %q, want the stored one: only backfill-derive may move it", id, company)
		}
		if want.open && strikes != 0 {
			t.Errorf("%s: strikes = %d, want 0 after a reopen", id, strikes)
		}
	}
}
