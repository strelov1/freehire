//go:build integration

package main

import (
	"context"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
	"github.com/strelov1/freehire/internal/platform/worker"
)

func TestRequestedRunClaimsYieldsAndFinishes(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	q := db.New(pool)

	// Nothing queued: the run ends cleanly without probing.
	if _, code, ok := claimRequested(ctx, pool, q); ok || code != 0 {
		t.Fatalf("empty queue: ok=%v code=%d, want false 0", ok, code)
	}

	var a, b int64
	for _, p := range []struct {
		name string
		id   *int64
	}{{"run-a", &a}, {"run-b", &b}} {
		if err := pool.QueryRow(ctx, `INSERT INTO jobs (source,external_id,url,title,public_slug)
			VALUES ('linkedin',$1,'https://example.invalid/'||$1,$1,$1) RETURNING id`, p.name).Scan(p.id); err != nil {
			t.Fatal(err)
		}
		if err := q.RequestLivenessProbe(ctx, *p.id); err != nil {
			t.Fatal(err)
		}
	}

	// A full run holds its lock: the requested run yields without claiming (and without
	// calling the nil release TryLock hands back when it does not take the lock).
	assertYieldsToFullRun(t, ctx, pool, q)

	claimed, code, ok := claimRequested(ctx, pool, q)
	slices.Sort(claimed)
	if !ok || code != 0 || !slices.Equal(claimed, []int64{a, b}) {
		t.Fatalf("claim = %v ok=%v code=%d, want [%d %d]", claimed, ok, code, a, b)
	}

	// b was never reached by its pass: it goes back to pending; a starts its cooldown.
	var st stats
	st.skip([]candidate{{id: b}})
	finishRequested(ctx, q, claimed, &st)
	if st.failed.Load() != 0 {
		t.Fatal("finish counted a failure")
	}
	var aPending, bPending bool
	if err := pool.QueryRow(ctx, `SELECT
		(SELECT probed_at IS NULL FROM liveness_probe_requests WHERE job_id=$1),
		(SELECT probed_at IS NULL AND claimed_at IS NULL FROM liveness_probe_requests WHERE job_id=$2)`, a, b).Scan(&aPending, &bPending); err != nil {
		t.Fatal(err)
	}
	if aPending || !bPending {
		t.Fatalf("after finish: a pending=%v (want false), b pending=%v (want true)", aPending, bPending)
	}
}

// assertYieldsToFullRun holds the full run's lock while a requested run tries to claim, and
// releases it however the assertions end, so a failure cannot leave the pool unable to close.
func assertYieldsToFullRun(t *testing.T, ctx context.Context, pool *pgxpool.Pool, q *db.Queries) {
	t.Helper()
	releaseFull, ok, err := worker.TryLock(ctx, pool, worker.LivenessLockKey)
	if err != nil || !ok {
		t.Fatalf("take full-run lock: ok=%v err=%v", ok, err)
	}
	defer releaseFull()
	if _, code, ok := claimRequested(ctx, pool, q); ok || code != 0 {
		t.Fatalf("full run active: ok=%v code=%d, want false 0", ok, code)
	}
	var leased int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM liveness_probe_requests WHERE claimed_at IS NOT NULL`).Scan(&leased); err != nil || leased != 0 {
		t.Fatalf("a yielding run leased %d rows (err %v)", leased, err)
	}
}
