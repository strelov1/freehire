//go:build integration

package main

import (
	"context"
	"testing"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

func TestLivenessProbeRequestQueue(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	q := db.New(pool)
	seed := func(name string) int64 {
		t.Helper()
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO jobs (source,external_id,url,title,public_slug)
			VALUES ('linkedin',$1,'https://example.invalid/'||$1,$1,$1) RETURNING id`, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	probedAt := func(id int64) (pending bool) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT probed_at IS NULL FROM liveness_probe_requests WHERE job_id=$1`, id).Scan(&pending); err != nil {
			t.Fatal(err)
		}
		return pending
	}
	a, b, c := seed("req-a"), seed("req-b"), seed("req-c")

	for _, id := range []int64{a, b, c} {
		if err := q.RequestLivenessProbe(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	// Another view leaves a fresh pending request alone, and moves one older than an hour to the front.
	viewedAgain := func(id int64, minutesAgo int) (minutes float64) {
		t.Helper()
		if _, err := pool.Exec(ctx, `UPDATE liveness_probe_requests SET requested_at = now() - make_interval(mins => $2) WHERE job_id = $1`, id, minutesAgo); err != nil {
			t.Fatal(err)
		}
		if err := q.RequestLivenessProbe(ctx, id); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, `SELECT extract(epoch FROM now() - requested_at) / 60 FROM liveness_probe_requests WHERE job_id=$1`, id).Scan(&minutes); err != nil {
			t.Fatal(err)
		}
		return minutes
	}
	if age := viewedAgain(a, 30); age < 29 {
		t.Fatalf("a request pending for 30 minutes was rewritten: age=%v", age)
	}
	if age := viewedAgain(c, 90); age > 1 {
		t.Fatalf("a request pending for 90 minutes stayed behind: age=%v", age)
	}

	// Claim takes the newest first, capped, and leases them without marking them probed.
	ids, err := q.ClaimLivenessProbeRequests(ctx, 1)
	if err != nil || len(ids) != 1 || ids[0] != c {
		t.Fatalf("claim = %v err=%v, want [%d]", ids, err, c)
	}
	if !probedAt(c) {
		t.Fatal("a claim alone marked the row probed")
	}
	// A view of a leased posting does not hand it to a second run.
	viewedAgain(c, 90)
	if again, _ := q.ClaimLivenessProbeRequests(ctx, 1); len(again) != 1 || again[0] != b {
		t.Fatalf("claim after a view of the leased row = %v, want [%d]", again, b)
	}
	rest, err := q.ClaimLivenessProbeRequests(ctx, 500)
	if err != nil || len(rest) != 1 || rest[0] != a {
		t.Fatalf("last claim = %v err=%v, want [%d]", rest, err, a)
	}
	if again, _ := q.ClaimLivenessProbeRequests(ctx, 500); len(again) != 0 {
		t.Fatalf("leased rows were claimed again: %v", again)
	}

	// A run that died: its lease expires after an hour and the next run retakes the rows.
	if _, err := pool.Exec(ctx, `UPDATE liveness_probe_requests SET claimed_at = now() - interval '2 hours' WHERE job_id = $1`, c); err != nil {
		t.Fatal(err)
	}
	if again, _ := q.ClaimLivenessProbeRequests(ctx, 500); len(again) != 1 || again[0] != c {
		t.Fatalf("expired lease not retaken: %v", again)
	}

	// Finishing marks the judged rows probed and puts the unreached one straight back.
	if err := q.FinishLivenessProbeRequests(ctx, db.FinishLivenessProbeRequestsParams{Claimed: []int64{a, b, c}, Unreached: []int64{b}}); err != nil {
		t.Fatal(err)
	}
	if probedAt(a) || probedAt(c) || !probedAt(b) {
		t.Fatalf("after finish: a pending=%v b pending=%v c pending=%v", probedAt(a), probedAt(b), probedAt(c))
	}
	if again, _ := q.ClaimLivenessProbeRequests(ctx, 500); len(again) != 1 || again[0] != b {
		t.Fatalf("unreached row not back in the queue: %v", again)
	}

	// Recently probed: no change. 7 h ago: re-armed.
	if err := q.RequestLivenessProbe(ctx, a); err != nil {
		t.Fatal(err)
	}
	if probedAt(a) {
		t.Fatal("re-armed within 6 hours")
	}
	if _, err := pool.Exec(ctx, `UPDATE liveness_probe_requests SET probed_at = now() - interval '7 hours' WHERE job_id = $1`, a); err != nil {
		t.Fatal(err)
	}
	if err := q.RequestLivenessProbe(ctx, a); err != nil {
		t.Fatal(err)
	}
	if !probedAt(a) {
		t.Fatal("not re-armed after 7 hours")
	}
}
