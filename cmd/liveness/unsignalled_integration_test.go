//go:build integration

package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

// A telegram posting that relays a LinkedIn job is closed by LinkedIn's closed marker; one that
// relays an Ashby page is closed with its native twin; a t.me post is never probed and only the
// age rule closes it.
func TestTelegramLinkedInPostingClosesOnTheClosedMarker(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	q := db.New(pool)
	seed := func(name, url string, ageDays int) int64 {
		t.Helper()
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO jobs (source,external_id,url,title,public_slug,posted_at)
			VALUES ('telegram',$1,$2,$1,$1,now()-make_interval(days => $3)) RETURNING id`, name, url, ageDays).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	linkedin := seed("tg-linkedin", "https://www.linkedin.com/jobs/view/123/", 10)
	post := seed("tg-post", "https://t.me/jobs/7", 50)

	rows, err := q.SelectOrphanLivenessCandidates(ctx, classifiedProviderKeys())
	if err != nil {
		t.Fatal(err)
	}
	paced := map[string][]candidate{}
	if orphans, _ := routeUnsignalled(rows, paced); len(orphans) != 0 || len(paced["linkedin"]) != 1 || paced["linkedin"][0].id != linkedin {
		t.Fatalf("routing: orphans=%+v paced=%+v", orphans, paced)
	}
	closed := `<section class="top-card-layout"><h1 class="top-card-layout__title">Engineer</h1><a class="topcard__org-name-link">Acme</a>
<figcaption class="closed-job__flavor--closed">No longer accepting applications</figcaption></section><div class="show-more-less-html__markup">Build APIs.</div>`
	client := &http.Client{Transport: linkedInTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(closed)), Header: make(http.Header), Request: r}, nil
	})}
	pass := linkedInPass(client, false)
	pass.interval = time.Millisecond
	var st stats
	for range closeThreshold { // two consecutive runs
		st.applyPacedPasses(ctx, q, map[string][]candidate{"linkedin": {paced["linkedin"][0]}}, []pacedPass{pass})
	}
	var reason string
	if err := pool.QueryRow(ctx, `SELECT closed_reason FROM jobs WHERE id=$1 AND closed_at IS NOT NULL`, linkedin).Scan(&reason); err != nil || reason != "probe_expired" {
		t.Fatalf("telegram linkedin posting not probe-closed: reason=%q err=%v", reason, err)
	}

	// A telegram post that relays an Ashby page is not probed (its host is SPA-shelled), but
	// its native twin being closed on evidence closes the relay with it. The twin is found by
	// the (source, external_id) the relay's url names, so the native row carries the id the
	// ingest pipeline stores (externalid.Namespace); a twin still open leaves the relay alone.
	ashbyURL := "https://jobs.ashbyhq.com/acme/62661b07-ac6b-4283-ae38-6c3255c47bd4"
	liveURL := "https://jobs.ashbyhq.com/acme/11111111-1111-4111-8111-111111111111"
	const insertTwin = `INSERT INTO jobs (source,external_id,url,title,public_slug,posted_at,closed_at,closed_reason)
		VALUES ('ashby',$2,$1,'Engineer',$2,now(),%s,%s)`
	if _, err := pool.Exec(ctx, fmt.Sprintf(insertTwin, "now()", "'unseen'"), ashbyURL, "acme:62661b07-ac6b-4283-ae38-6c3255c47bd4"); err != nil {
		t.Fatal(err)
	}
	// An OPEN native twin: its relay must not close on it.
	if _, err := pool.Exec(ctx, fmt.Sprintf(insertTwin, "NULL", "''"), liveURL, "acme:11111111-1111-4111-8111-111111111111"); err != nil {
		t.Fatal(err)
	}
	// Older than the age cutoff: the twin pass runs BEFORE the age rule, so the evidence
	// close wins and the reason is twin_closed, not the guess's expired.
	relayed := seed("tg-ashby", ashbyURL+"?utm_source=telegram", 50)
	relayedLive := seed("tg-ashby-live", liveURL+"/senior-engineer", 10)
	rows, err = q.SelectOrphanLivenessCandidates(ctx, classifiedProviderKeys())
	if err != nil {
		t.Fatal(err)
	}
	// (The LinkedIn row above is closed by now, so it is no longer a candidate at all.)
	if orphans, routed := routeUnsignalled(rows, map[string][]candidate{}); len(orphans) != 0 || routed != 0 {
		t.Fatalf("an Ashby relay must not be probed: orphans=%+v routed=%d", orphans, routed)
	}
	if err := closeRelaysOfClosedTwins(ctx, pool, q, unsignalledSources); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT closed_reason FROM jobs WHERE id=$1 AND closed_at IS NOT NULL`, relayed).Scan(&reason); err != nil || reason != "twin_closed" {
		t.Fatalf("relay of a closed native twin not closed: reason=%q err=%v", reason, err)
	}
	if isClosed(t, pool, relayedLive) {
		t.Fatal("a relay whose native twin is not closed must stay open")
	}

	if n, err := q.CloseStaleUnsignalledJobs(ctx, db.CloseStaleUnsignalledJobsParams{Sources: unsignalledSources,
		Cutoff: pgtype.Timestamptz{Time: time.Now().Add(-expiryWindow), Valid: true}}); err != nil || n != 1 {
		t.Fatalf("age rule: count=%d err=%v", n, err)
	}
	if err := pool.QueryRow(ctx, `SELECT closed_reason FROM jobs WHERE id=$1`, post).Scan(&reason); err != nil || reason != "expired" {
		t.Fatalf("t.me posting: reason=%q err=%v", reason, err)
	}
}

func isClosed(t *testing.T, pool *pgxpool.Pool, id int64) bool {
	t.Helper()
	var closed bool
	if err := pool.QueryRow(context.Background(), `SELECT closed_at IS NOT NULL FROM jobs WHERE id=$1`, id).Scan(&closed); err != nil {
		t.Fatal(err)
	}
	return closed
}
