//go:build integration

package main

import (
	"slices"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/testdb"
)

// A damaged row never becomes readable: the standby's own checks compare it by
// its flags, or no boundary is attested and no handoff can happen.
func TestIntegration_StandbyChecksReadAroundADamagedRow(t *testing.T) {
	pool := testdb.Pool(t)
	closed, open := liveJob(t, pool, "closed"), liveJob(t, pool, "open")
	testdb.Exec(t, pool, "UPDATE jobs SET closed_at=now() WHERE id=$1", closed)
	testdb.Exec(t, pool, "INSERT INTO marker_pass_cursors (pass, after_company) VALUES ($1, $2)",
		timeCrossingsPass, time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano))
	engine := newFakeSearchDB(t, loaded(0))
	held := inSync(t, pool)
	engine.audit = func(q auditRequest) []auditSearchDBDocument {
		docs := held(q)
		for i := range docs {
			docs[i].IsClosed = false // the standby has not applied the closure
		}
		return docs
	}
	// The audit reads jobs_read_all. Break the actual long description in
	// this disposable database while leaving its length and flags readable.
	testdb.Exec(t, pool, `UPDATE jobs SET description=(
		SELECT string_agg(md5(n::text), ' ') FROM generate_series(1,400) n) WHERE id=$1`, closed)
	damageDescriptions(t, pool, closed)
	f := &follower{pool: pool, route: engine.url, key: "test", release: "b"}

	wrong, err := f.mismatched(t.Context(), []int64{closed, open})
	if err != nil || !slices.Equal(wrong, []int64{closed}) {
		t.Fatalf("mismatched: %v, %v", wrong, err)
	}
	// The audit's repairs pass the same way.
	left, err := f.awaitingCrossing(t.Context(), []int64{closed, open})
	if err != nil || !slices.Equal(left, []int64{closed, open}) {
		t.Fatalf("awaiting a crossing: %v, %v", left, err)
	}
}
