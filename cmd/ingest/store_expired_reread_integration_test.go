//go:build integration

package main

import (
	"context"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/ingest/pipeline"
	"github.com/strelov1/freehire/internal/ingest/sources"
	sweeppolicy "github.com/strelov1/freehire/internal/ingest/sweep"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

// republishedSource lists one posting whose deadline only its page states.
type republishedSource struct {
	deadline time.Time
	reads    *int
}

func (republishedSource) Provider() string { return "lever" }

func (s republishedSource) Fetch(ctx context.Context, e sources.CompanyEntry) ([]sources.Job, error) {
	return s.FetchNew(ctx, e, func(string) bool { return false })
}

func (s republishedSource) FetchNew(_ context.Context, _ sources.CompanyEntry, seen func(string) bool) ([]sources.Job, error) {
	j := sources.Job{ExternalID: "7", URL: "https://jobs.lever.co/acme/7", Title: "Go Engineer", Company: "Acme", Location: "Berlin, Germany"}
	if seen(j.ExternalID) {
		j.SeenRefresh = true
		return []sources.Job{j}, nil
	}
	*s.reads++
	j.Description = "<p>We are looking for a backend engineer to build services.</p>"
	j.ApplicationDeadline = &s.deadline
	return []sources.Job{j}, nil
}

// A vacancy republished under its old id a month after its deadline comes back: its page is read
// again, once on its day, and the new date on it reopens the posting.
func TestCrawlReopensAPostingRepublishedLongAfterItsDeadline(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	policy := defaultSeenPolicy()
	policy.expired = sweeppolicy.BodyRefresh{Cutoff: time.Now().Add(-24 * time.Hour), Slices: 1, Slot: 0} // today is its day
	store := newDBStore(pool, 1, newCrawledSet(), nil, policy)
	if err := store.Save(ctx, cheapPosting("acme:7", "Go Engineer")); err != nil {
		t.Fatal(err)
	}
	stored := loadJob(t, pool, "acme:7")
	today := time.Now().UTC().Truncate(24 * time.Hour)
	expired, republished := today.AddDate(0, 0, -30), today.AddDate(0, 0, 20)
	if _, err := pool.Exec(ctx, `UPDATE jobs SET application_deadline = $1::date, closed_at = now() - interval '29 days',
		closed_reason = 'expired' WHERE id = $2`, expired, stored.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM search_outbox WHERE job_id = $1`, stored.ID); err != nil {
		t.Fatal(err)
	}
	lastReadAWeekAgo := func() {
		t.Helper()
		if _, err := pool.Exec(ctx, `UPDATE job_activity SET hydrated_at = now() - interval '7 days' WHERE job_id = $1`, stored.ID); err != nil {
			t.Fatal(err)
		}
	}
	reads := 0
	crawl := func(deadline time.Time) {
		t.Helper()
		runner := pipeline.Runner{Store: store, Registry: map[string]sources.Source{"lever": republishedSource{deadline, &reads}}}
		if _, err := runner.Run(ctx, []sources.CompanyEntry{{Provider: "lever", Board: "acme", Company: "Acme"}}); err != nil {
			t.Fatal(err)
		}
	}

	// The page still states the old date: read once that day, and the posting stays closed.
	lastReadAWeekAgo()
	crawl(expired)
	crawl(expired)
	if got := loadJob(t, pool, "acme:7"); reads != 1 || !got.ClosedAt.Valid || got.ClosedReason != "expired" {
		t.Fatalf("unchanged page: reads = %d, closed = %v (%q), want 1 read and a posting still closed as expired", reads, got.ClosedAt.Valid, got.ClosedReason)
	}

	lastReadAWeekAgo()
	crawl(republished)
	got := loadJob(t, pool, "acme:7")
	if reads != 2 {
		t.Errorf("reads = %d, want the page read again a week later", reads)
	}
	if got.ClosedAt.Valid || !got.ApplicationDeadline.Time.Equal(republished) {
		t.Errorf("closed = %v, deadline = %v, want it open until %s", got.ClosedAt.Valid, got.ApplicationDeadline.Time, republished)
	}
	if n := searchOutboxCount(t, pool, stored.ID); n != 1 {
		t.Errorf("search queue holds %d entries, want the reopened posting in it", n)
	}
}
