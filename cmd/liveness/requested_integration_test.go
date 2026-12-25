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
	// A pending request is not rewritten.
	if _, err := pool.Exec(ctx, `UPDATE liveness_probe_requests SET requested_at = now() - interval '1 hour' WHERE job_id = $1`, c); err != nil {
		t.Fatal(err)
	}
	if err := q.RequestLivenessProbe(ctx, c); err != nil {
		t.Fatal(err)
	}
	var age float64
	if err := pool.QueryRow(ctx, `SELECT extract(epoch FROM now() - requested_at) FROM liveness_probe_requests WHERE job_id=$1`, c).Scan(&age); err != nil || age < 3000 {
		t.Fatalf("pending request rewritten: age=%v err=%v", age, err)
	}

	// Claim takes the oldest first, capped, and leases them without marking them probed.
	ids, err := q.ClaimLivenessProbeRequests(ctx, 1)
	if err != nil || len(ids) != 1 || ids[0] != c {
		t.Fatalf("claim = %v err=%v, want [%d]", ids, err, c)
	}
	if !probedAt(c) {
		t.Fatal("a claim alone marked the row probed")
	}
	rest, err := q.ClaimLivenessProbeRequests(ctx, 500)
	if err != nil || len(rest) != 2 {
		t.Fatalf("second claim = %v err=%v", rest, err)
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
