//go:build integration

package main

import (
	"context"
	"log"
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/platform/testdb"
)

// A repair reopens a posting on its own page's word and on nothing else.
func TestRepairReopensOnlyWhatIsLiveOnItsOwnPage(t *testing.T) {
	ctx := t.Context()
	pool := testdb.Pool(t)
	seed := []struct {
		id, url, company, reason string
		deadline                 any
	}{
		{"101", "https://www.adzuna.de/details/101?utm_medium=api", "acme", "probe_expired", nil},
		{"102", "https://www.adzuna.co.uk/jobs/land/ad/102?utm_medium=api", "acme", "probe_expired", nil},
		{"103", "https://www.adzuna.com/details/103?utm_medium=api", "acme", "probe_expired", nil},
		{"104", "https://www.adzuna.de/details/104?utm_medium=api", "blocked-co", "probe_expired", nil},
		{"105", "https://www.adzuna.com/details/105?utm_medium=api", "acme", "unseen", nil},
		{"106", "https://www.adzuna.de/details/106?utm_medium=api", "blocked-later", "probe_expired", nil},
		{"107", "https://www.adzuna.de/details/107?utm_medium=api", "acme", "probe_expired", "2020-01-01"},
		{"108", "https://www.adzuna.de/details/108?utm_medium=api", "blocked-meanwhile", "probe_expired", nil},
	}
	for _, s := range seed {
		if _, err := pool.Exec(ctx, `INSERT INTO jobs (source, external_id, url, title, public_slug, company, company_slug, closed_at, closed_reason, application_deadline)
			VALUES ('adzuna', 'it-jobs:' || $1, $2, 'Backend Engineer', 'adz-' || $1, $3, $3, now(), $4, $5::text::date)`,
			s.id, s.url, s.company, s.reason, s.deadline); err != nil {
			t.Fatal(err)
		}
	}
	block := func(company string) {
		if _, err := pool.Exec(ctx, `INSERT INTO ingest_company_blocklist (company_slug, reason) VALUES ($1, 'fraud')`, company); err != nil {
			t.Fatal(err)
		}
	}
	block("blocked-co")
	if _, err := pool.Exec(ctx, `UPDATE job_activity SET last_seen_at = now() - interval '30 days', liveness_strikes = 1`); err != nil {
		t.Fatal(err)
	}

	var asked []string
	get := func(_ context.Context, pageURL string) (int, string, error) {
		page, _, _ := strings.Cut(pageURL, "?")
		asked = append(asked, page)
		switch {
		case strings.HasSuffix(page, "/108"):
			block("blocked-meanwhile")
			block("blocked-later")
		case strings.HasSuffix(page, "/102"):
			return 410, "", nil
		}
		return 200, "JobPosting", nil
	}
	var out strings.Builder
	log.SetOutput(&out)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	fix := repair{route: unpaced(), reason: "probe_expired", fromID: 1, beforeID: math.MaxInt64}
	if code := fix.run(ctx, pool, get); code != 0 {
		t.Fatalf("run() = %d, want 0", code)
	}
	if want := []string{"https://www.adzuna.de/details/108", "https://www.adzuna.de/details/107", "https://www.adzuna.co.uk/jobs/details/102", "https://www.adzuna.de/details/101"}; !slices.Equal(asked, want) {
		t.Errorf("asked %v, want %v: newest first, no verdict already read on its own page, no company blocked by then", asked, want)
	}
	if want := "reopened=1 still closed=3 unanswered=0"; !strings.Contains(out.String(), want) {
		t.Errorf("log = %q, want %q: a live posting past its own deadline, or of a company blocked during its probe, stays closed", out.String(), want)
	}

	rows, err := pool.Query(ctx, `SELECT j.public_slug FROM jobs j JOIN job_activity a ON a.job_id = j.id
		JOIN search_outbox o ON o.job_id = j.id
		WHERE j.closed_at IS NULL AND j.closed_reason = '' AND a.liveness_strikes = 0 AND a.last_seen_at > now() - interval '1 hour'`)
	if err != nil {
		t.Fatal(err)
	}
	var open []string
	for rows.Next() {
		var slug string
		if err := rows.Scan(&slug); err != nil {
			t.Fatal(err)
		}
		open = append(open, slug)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(open, []string{"adz-101"}) {
		t.Errorf("reopened, stamped and queued = %v, want only adz-101", open)
	}
}

// A short repair whose every posting is refused never reaches the silence limit, and must not
// look like one with nothing to do.
func TestRepairFailsWhenNoProbeGotAVerdict(t *testing.T) {
	pool := testdb.Pool(t)
	refuse := func(context.Context, string) (int, string, error) { return 403, "", nil }
	fix := repair{route: unpaced(), reason: "probe_expired", fromID: 1, beforeID: math.MaxInt64}
	if code := fix.run(t.Context(), pool, refuse); code != 0 {
		t.Errorf("run() with nothing to repair = %d, want 0", code)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO jobs (source, external_id, url, title, public_slug, company, company_slug, closed_at, closed_reason)
		VALUES ('adzuna', 'it-jobs:201', 'https://www.adzuna.de/details/201?utm_medium=api', 'Backend Engineer', 'adz-201', 'acme', 'acme', now(), 'probe_expired')`); err != nil {
		t.Fatal(err)
	}
	if code := fix.run(t.Context(), pool, refuse); code != 1 {
		t.Errorf("run() with its only posting refused = %d, want 1", code)
	}
}
