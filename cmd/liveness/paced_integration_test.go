//go:build integration

package main

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/job/liveness"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

// The probe-memory write and read order hold against the real schema: a run stamps the rows it
// answered, and the next run's SELECT ranks them behind the never-probed rest, so with a pool
// twice the budget two runs read disjoint rows.
func TestPacedProbeMemorySurvivesTheSelect(t *testing.T) {
	ctx := t.Context()
	pool := testdb.Pool(t)
	q := db.New(pool)
	for i := range 10 {
		tag := string(rune('a' + i))
		if _, err := pool.Exec(ctx, `INSERT INTO jobs (source,external_id,url,title,public_slug)
			VALUES ('dice',$1,'https://www.dice.com/job-detail/'||$1,'T'||$1,'dice-probe-memory-'||$1)`, tag); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `UPDATE job_activity SET last_seen_at = now()-interval '3 days'
		WHERE job_id IN (SELECT id FROM jobs WHERE public_slug LIKE 'dice-probe-memory-%')`); err != nil {
		t.Fatal(err)
	}
	cutoff := time.Now().Add(-staleCutoff)
	p := pacedPass{source: "dice", interval: time.Millisecond, maxPerRun: 4, oldestFirst: true}
	run := func() []int64 {
		_, rows, err := selectProbeCandidates(ctx, q, probeScope{source: "dice"}, classifiedProviderKeys(), probeDespiteRegistered, cutoff)
		if err != nil || len(rows) != 10 {
			t.Fatalf("select: rows=%d err=%v", len(rows), err)
		}
		var read []int64
		p.check = func(_ context.Context, c candidate) pacedVerdict {
			read = append(read, c.id)
			return pacedVerdict{verdict: liveness.Live}
		}
		var st stats
		var cands []candidate
		for _, r := range rows {
			cands = append(cands, staleCandidate(r, cutoff))
		}
		// The SELECT has no ORDER BY, so the heap's order must not be what makes this pass:
		// reverse it, and only the sort can pick the never-probed rows.
		slices.Reverse(cands)
		st.applyPaced(ctx, q, cands, p)
		return read
	}
	first := run()
	if len(first) != 4 {
		t.Fatalf("run 1 read %d rows, want 4", len(first))
	}
	second := run()
	for _, id := range first {
		for _, again := range second {
			if id == again {
				t.Fatalf("run 2 re-read %d: probe memory did not survive the SELECT", id)
			}
		}
	}
}
