//go:build integration

package jobremoval

import (
	"context"
	"errors"
	"testing"

	"github.com/strelov1/freehire/internal/identity/billing"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

// recordingPurger records what it purged; with err set it purges nothing.
type recordingPurger struct {
	slugs []string
	err   error
}

func (p *recordingPurger) PurgeJob(_ context.Context, slug string) error {
	if p.err != nil {
		return p.err
	}
	p.slugs = append(p.slugs, slug)
	return nil
}

func TestRemovePaidJobHidesThePostingOnceAndForGood(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	q := db.New(pool)
	var jobID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO jobs (source, external_id, url, title, company, company_slug, public_slug)
		 VALUES ('greenhouse', 'r1', 'https://example.test/r1', 'Engineer', 'Acme', 'acme', 'engineer-acme-abcd1234')
		 RETURNING id`).Scan(&jobID); err != nil {
		t.Fatal(err)
	}
	purger := &recordingPurger{}
	svc := New(q, purger)

	got, err := svc.Resolve(ctx, "https://freehire.me/jobs/engineer-acme-abcd1234")
	if err != nil || got.ID != jobID || got.Title != "Engineer" || got.Company != "Acme" {
		t.Fatalf("resolve: %+v %v", got, err)
	}
	// A renamed slug still resolves by its shortcode.
	if got, err := svc.Resolve(ctx, "old-title-abcd1234"); err != nil || got.ID != jobID {
		t.Fatalf("resolve by shortcode: %+v %v", got, err)
	}

	r := billing.Removal{SessionID: "cs_1", PaymentIntentID: "pi_1", JobID: jobID, AmountCents: 10000, PayerEmail: "hr@acme.example"}
	for range 2 { // the webhook and the reconciler both apply it
		if err := svc.RemovePaidJob(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	if len(purger.slugs) != 1 || purger.slugs[0] != "engineer-acme-abcd1234" {
		t.Fatalf("purged %v, want the slug once", purger.slugs)
	}
	var reason string
	var removals, queued int
	if err := pool.QueryRow(ctx, `SELECT closed_reason,
		(SELECT count(*) FROM job_removals WHERE job_id = $1 AND payer_email = 'hr@acme.example'),
		(SELECT count(*) FROM search_delete_outbox WHERE job_id = $1)
		FROM jobs WHERE id = $1`, jobID).Scan(&reason, &removals, &queued); err != nil {
		t.Fatal(err)
	}
	if reason != "employer_deleted" || removals != 1 || queued != 1 {
		t.Fatalf("closed_reason %q, removals %d, queued %d", reason, removals, queued)
	}
	if _, err := svc.Resolve(ctx, "engineer-acme-abcd1234"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a removed posting must not resolve: %v", err)
	}

	// The source lists it again: neither ingest write path may reopen it.
	touch, err := q.TouchJob(ctx, db.TouchJobParams{Source: "greenhouse", ExternalID: "r1", AllowReopen: true})
	if err != nil {
		t.Fatal(err)
	}
	if touch.Reopened || touch.Deferred {
		t.Fatalf("touch: %+v", touch)
	}
	up, err := q.UpsertJob(ctx, db.UpsertJobParams{Source: "greenhouse", ExternalID: "r1", URL: "https://example.test/r1",
		Title: "Engineer", Company: "Acme", PublicSlug: "engineer-acme-abcd1234", CompanySlug: "acme", Description: "Relisted."})
	if err != nil {
		t.Fatal(err)
	}
	if !up.ClosedAt.Valid {
		t.Fatal("a re-ingest reopened a paid removal")
	}
	if err := pool.QueryRow(ctx, `SELECT closed_reason FROM jobs WHERE id = $1 AND closed_at IS NOT NULL`, jobID).Scan(&reason); err != nil || reason != "employer_deleted" {
		t.Fatalf("after touch: %q %v", reason, err)
	}
}

// A moderator confirms a scam, here one already closed: its page goes too. While the edge still
// serves a cached copy the removal is an error, and the same call finishes it.
func TestRemoveHidesAClosedPosting(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	var jobID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO jobs (source, external_id, url, title, public_slug, closed_at, closed_reason)
		 VALUES ('greenhouse', 'r2', 'https://example.test/r2', 'Engineer', 'engineer-acme-abcd5678', '2026-12-09', 'moderated')
		 RETURNING id`).Scan(&jobID); err != nil {
		t.Fatal(err)
	}
	purger := &recordingPurger{err: errors.New("the edge is down")}
	svc := New(db.New(pool), purger)
	if _, err := svc.Resolve(ctx, "engineer-acme-abcd5678"); err != nil {
		t.Fatalf("a closed posting still has a page: %v", err)
	}
	if err := svc.Remove(ctx, jobID); !errors.Is(err, purger.err) {
		t.Errorf("error = %v, want the failed purge", err)
	}
	purger.err = nil
	if err := svc.Remove(ctx, jobID); err != nil {
		t.Fatal(err)
	}
	if len(purger.slugs) != 1 || purger.slugs[0] != "engineer-acme-abcd5678" {
		t.Errorf("purged %v, want the slug once", purger.slugs)
	}
	if _, err := svc.Resolve(ctx, "engineer-acme-abcd5678"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a removed posting must not resolve: %v", err)
	}
	var closedOn string
	if err := pool.QueryRow(ctx, `SELECT closed_at::date::text FROM jobs WHERE id = $1`, jobID).Scan(&closedOn); err != nil || closedOn != "2026-12-09" {
		t.Errorf("closed_at = %q (%v), want the day it first closed", closedOn, err)
	}
}

// Re-posting the same URL by hand (UpsertManualJob, the moderator and employer path) reopens an
// employer's own delete, but never a paid removal.
func TestRepostingTheSameURLKeepsAPaidRemovalClosed(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	q := db.New(pool)
	var user int64
	if err := pool.QueryRow(ctx, `INSERT INTO users (email) VALUES ('mod@example.test') RETURNING id`).Scan(&user); err != nil {
		t.Fatal(err)
	}
	repost := func(url, slug string) (id int64, closed bool, reason string) {
		t.Helper()
		id, err := q.UpsertManualJob(ctx, db.UpsertManualJobParams{Source: "manual", ExternalID: url, URL: url,
			Title: "Engineer", Company: "Acme", CompanySlug: "acme", Description: "Posted by hand.", PublicSlug: slug,
			CreatedBy: user, UpdatedBy: user})
		if err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, `SELECT closed_at IS NOT NULL, closed_reason FROM jobs WHERE id = $1`, id).Scan(&closed, &reason); err != nil {
			t.Fatal(err)
		}
		return id, closed, reason
	}
	paid, _, _ := repost("https://example.test/paid", "engineer-acme-paid0001")
	own, _, _ := repost("https://example.test/own", "engineer-acme-own00001")
	if err := New(q, nil).RemovePaidJob(ctx, billing.Removal{SessionID: "cs_m", PaymentIntentID: "pi_m", JobID: paid, AmountCents: 10000}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE jobs SET closed_at = now(), closed_reason = 'employer_deleted' WHERE id = $1`, own); err != nil {
		t.Fatal(err)
	}

	if _, closed, reason := repost("https://example.test/paid", "engineer-acme-paid0001"); !closed || reason != "employer_deleted" {
		t.Fatalf("a re-post reopened a paid removal: closed %v, %q", closed, reason)
	}
	if _, closed, reason := repost("https://example.test/own", "engineer-acme-own00001"); closed || reason != "" {
		t.Fatalf("a re-post must reopen an employer's own delete: closed %v, %q", closed, reason)
	}
}
