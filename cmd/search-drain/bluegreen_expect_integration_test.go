//go:build integration

package main

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/search/rollout"
	"github.com/strelov1/freehire/internal/search/search"
)

func (b *blueGreen) expectAnsweredBy(release string) {
	b.t.Helper()
	b.eventually(15*time.Second, "reads answered by "+release, func() string {
		resp, data, err := b.gatewayRequest(http.MethodPost, "/indexes/jobs/search", searchBody(""), nil)
		if err != nil {
			return err.Error()
		}
		if resp.StatusCode != http.StatusOK {
			return fmt.Sprintf("%d %s", resp.StatusCode, data)
		}
		if got := resp.Header.Get(rollout.ReleaseHeader); got != release {
			return "answered by " + got
		}
		return ""
	})
}

// expectGeneration waits for the cache generation of the epoch and share; the
// route revision and hidden jobs follow them.
func (b *blueGreen) expectGeneration(want string) {
	b.t.Helper()
	b.t.Setenv("FREEHIRE_SEARCHDB_ROLLOUT", b.gatewayURL+"/rollout")
	b.t.Setenv("MEILI_MASTER_KEY", b.gatewayKey)
	b.eventually(10*time.Second, "cache generation "+want, func() string {
		generation, known := search.RolloutGeneration(b.ctx)
		if !known || !strings.HasPrefix(generation, want+".") {
			return fmt.Sprintf("%q known=%t", generation, known)
		}
		return ""
	})
}

func (b *blueGreen) engineWrite(e *engineProc, path, body, fence string) int {
	b.t.Helper()
	req, err := http.NewRequestWithContext(b.ctx, http.MethodPost, e.url()+path, strings.NewReader(body)) //nolint:gosec // the test's own engine
	b.ok(err)
	req.Header.Set("Authorization", "Bearer "+e.key)
	req.Header.Set("Content-Type", "application/json")
	if fence != "" {
		req.Header.Set(rollout.FenceHeader, fence)
	}
	resp, err := http.DefaultClient.Do(req) //nolint:gosec // the test's own engine
	b.ok(err)
	_ = resp.Body.Close()
	return resp.StatusCode
}

// expectUnsupportedRefused sends writes that could not reach the standby.
func (b *blueGreen) expectUnsupportedRefused(a *engineProc) {
	b.t.Helper()
	before, err := b.listing(a)
	b.ok(err)
	for _, write := range []struct{ method, path, body string }{
		{http.MethodPatch, "/indexes/jobs/settings", `{}`},
		{http.MethodPost, "/indexes/jobs/documents/delete", `{"filter":"id > 0"}`},
		{http.MethodDelete, "/indexes/jobs", ""},
		{http.MethodPost, "/indexes", `{"uid":"jobs_rebuild","primaryKey":"id"}`},
		{http.MethodPost, "/swap-indexes", `[{"indexes":["jobs","jobs_rebuild"]}]`},
		{http.MethodPost, "/indexes/jobs_rebuild/begin", `{}`},
		{http.MethodPost, "/indexes/jobs/documents", `[{"id":999999,"title":"Direct"}]`},
		{http.MethodPost, "/indexes/companies/documents", `[{"slug":"co-1"}]`},
		{http.MethodPost, "/indexes/jobs/documents/edit", `{"filter":"id > 0","function":"doc.title = \"x\""}`},
	} {
		if status := b.gatewayStatus(write.method, write.path, write.body, nil); status != http.StatusConflict {
			b.t.Fatalf("%s %s during an upgrade returned %d", write.method, write.path, status)
		}
	}
	after, err := b.listing(a)
	b.ok(err)
	if !maps.Equal(before, after) {
		b.t.Fatal("a refused write changed the writer")
	}
}

// expectExpiryFollowed runs the writer's freshness expiry as the maintenance
// pass does, a month ahead so that every posting is due, and waits for the
// standby to repeat it.
func (b *blueGreen) expectExpiryFollowed(a, bee *engineProc) {
	b.t.Helper()
	count := func(e *engineProc, class string) int64 {
		var reply struct{ EstimatedTotalHits int64 }
		body := map[string]any{"filter": search.Eq("reality.class", class) + " AND " + openFilter, "limit": 0}
		b.ok(search.SearchDBRequest(b.ctx, e.url(), e.key, http.MethodPost, "/indexes/jobs/search", body, &reply))
		return reply.EstimatedTotalHits
	}
	due := count(a, "fresh")
	if standby := count(bee, "fresh"); due == 0 || standby != due {
		b.t.Fatalf("before expiry: %d fresh on the writer, %d on the standby", due, standby)
	}
	wantA, wantB := count(a, "stale")+due, count(bee, "stale")+due
	reads := b.startTraffic()
	defer reads.stop()
	at := time.Now().Add(30 * 24 * time.Hour)
	started := time.Now()
	b.t.Setenv("FREEHIRE_SEARCHDB_RELEASE", "a")
	expired, err := search.NewClient(b.gatewayURL, b.gatewayKey).ExpireFresh(b.ctx, at)
	b.t.Setenv("FREEHIRE_SEARCHDB_RELEASE", "")
	b.ok(err)
	b.t.Logf("writer expired %d postings in %s", expired, time.Since(started).Round(time.Millisecond))
	if fresh, stale := count(a, "fresh"), count(a, "stale"); expired != due || fresh != 0 || stale != wantA {
		b.t.Fatalf("writer expired %d of %d, %d fresh and %d stale, want 0 and %d", expired, due, fresh, stale, wantA)
	}
	b.ok(db.New(b.pool).SetMarkerPassCursor(b.ctx, db.SetMarkerPassCursorParams{
		Pass: search.FreshExpiryPass, AfterCompany: at.UTC().Format(time.RFC3339Nano),
	}))
	b.eventually(30*time.Second, "the standby repeats the expiry", func() string {
		if n := count(bee, "fresh"); n != 0 {
			return fmt.Sprintf("%d fresh", n)
		}
		if n := count(bee, "stale"); n != wantB {
			return fmt.Sprintf("%d stale, want %d", n, wantB)
		}
		return ""
	})
	reads.stop()
	reads.report()
	if len(reads.latency) == 0 {
		b.t.Fatal("no reads completed during expiry")
	}
}

// expectStaleAckRefused completes a claim as a writer whose role is gone.
func (b *blueGreen) expectStaleAckRefused(a *engineProc, id int64) {
	b.t.Helper()
	enqueue(b.t, b.pool, id)
	recovery, err := beginRecovery(b.ctx, b.pool, a.url(), a.key, search.NewClient(a.url(), a.key), -1, replayOptions())
	b.ok(err)
	defer recovery.close()
	recovery.role = writerRole{release: "b", epoch: 3}
	store := newDBStore(b.pool)
	store.recovery = recovery
	claimed, err := store.Claim(b.ctx, 10, 180)
	b.ok(err)
	rows, err := store.Jobs(b.ctx, []int64{id})
	b.ok(err)
	if len(claimed) != 1 || len(rows) != 1 {
		b.t.Fatalf("claim %d", len(claimed))
	}
	claimed[0].JobUpdatedAt = rows[0].UpdatedAt.Time
	err = store.Complete(b.ctx, claimed)
	if err == nil || !strings.Contains(err.Error(), "writer role moved") {
		b.t.Fatalf("stale acknowledgement: %v", err)
	}
	if n := b.count("SELECT count(*) FROM search_outbox WHERE job_id=$1", id); n != 1 {
		b.t.Fatal("the refused acknowledgement dropped its entry")
	}
}

// expectAgedOutKept ages a posting out of search after the writer's last
// time-crossings pass. The standby must not drop it on its own, ahead of the
// writer; once the writer's own audit hides it, the standby follows. It returns
// the writer's restarted drain.
func (b *blueGreen) expectAgedOutKept(a, bee *engineProc, writer *child) *child {
	b.t.Helper()
	aging := seedJob(b.t, b.pool, "aging", "Aging Engineer", "co-5", "fp-aging", []string{"Lisbon"}, nil)
	b.exec("UPDATE jobs SET source='greenhouse' WHERE id=$1", aging)
	enqueue(b.t, b.pool, aging)
	b.tracked[aging] = true
	b.settle("b", "a")
	// The writer's drain audit hides aged-out postings as it sweeps them, so it
	// is stopped while the standby is watched on its own.
	writer.stop(syscall.SIGTERM)
	b.exec("INSERT INTO marker_pass_cursors (pass, after_company) VALUES ('search-time-crossings', $1)",
		time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano))
	b.exec("UPDATE job_activity SET last_seen_at=now() - interval '14 days 30 minutes' WHERE job_id=$1", aging)
	passes := b.target("b").AuditPasses
	b.eventually(30*time.Second, "B audits past the aged posting", func() string {
		if target := b.target("b"); target.AuditPasses < passes+2 || target.AuditLastFound != 0 {
			return fmt.Sprintf("%+v", target)
		}
		return ""
	})
	b.expectListed("aged out, the writer's pass still due", a, bee)

	writer = b.follow("a")
	b.eventually(60*time.Second, "the writer hides the aged posting and B follows", func() string {
		if listed := b.stillListed(a, aging); listed != "" {
			return "a: " + listed
		}
		if listed := b.stillListed(bee, aging); listed != "" {
			return "b: " + listed
		}
		return ""
	})
	// Seen again, it returns to both. The crawl's own touch queues it, as in
	// production.
	b.exec("DELETE FROM marker_pass_cursors WHERE pass='search-time-crossings'")
	// Not before the drain has let go of the removal: a touch that re-stamps a
	// held entry can leave it queued past the wait below.
	b.eventually(30*time.Second, "the writer's queues are empty", func() string {
		if n := b.count("SELECT (SELECT count(*) FROM search_outbox) + (SELECT count(*) FROM search_delete_outbox)"); n != 0 {
			return fmt.Sprintf("%d queued", n)
		}
		return ""
	})
	_, err := db.New(b.pool).TouchOpenJob(b.ctx, db.TouchOpenJobParams{
		Source: "greenhouse", ExternalID: "aging",
		WithheldIfSeenBefore: pgtype.Timestamptz{Time: time.Now().Add(-search.UnseenWindow), Valid: true},
	})
	b.ok(err)
	b.settle("b", "a")
	b.expectListed("the aged posting seen again", a, bee)
	return writer
}

// expectObservationsSurviveRestart: a restarted gateway continues the step's
// observations instead of starting from nothing.
func (b *blueGreen) expectObservationsSurviveRestart() {
	b.t.Helper()
	observed := func() int {
		return b.count("SELECT COALESCE((stats->>'requests')::int, 0) FROM searchdb_rollout")
	}
	for range 60 {
		b.gatewaySearch("Engineer")
	}
	b.eventually(10*time.Second, "observations are stored", func() string {
		if n := observed(); n < 50 {
			return fmt.Sprint(n)
		}
		return ""
	})
	before := observed()
	b.gateway.stop(syscall.SIGTERM)
	b.startGateway()
	b.expectAnsweredBy("a")
	// B may be unfit for a moment, so read until the stored count moves. It
	// grows from where it was; a lost history shows as a small one.
	b.eventually(10*time.Second, "observations continue after a restart", func() string {
		b.gatewaySearch("Engineer")
		switch n := observed(); {
		case n < before:
			b.t.Fatalf("a restart lost the observations: %d, before %d", n, before)
		case n == before:
			return "nothing stored since the restart"
		}
		return ""
	})
}

// expectBoundaryWaitsForMarks: the standby attests past an uncommitted change
// only once it commits, and then holds it.
func (b *blueGreen) expectBoundaryWaitsForMarks(a, bee *engineProc) {
	b.t.Helper()
	marking, err := b.pool.Begin(b.ctx)
	b.ok(err)
	defer marking.Rollback(context.Background())
	id := b.pick("seed-08")
	_, err = db.New(marking).CloseJobByID(b.ctx, id)
	b.ok(err)
	var since time.Time
	b.ok(b.pool.QueryRow(b.ctx, "SELECT clock_timestamp()").Scan(&since))
	held := func() {
		b.t.Helper()
		target := b.target("b")
		if target.Error != "" {
			b.t.Fatalf("B failed while a change was open: %s", target.Error)
		}
		if at := target.BoundaryAt; at != nil && at.After(since) {
			b.t.Fatalf("B attested past an uncommitted change at %s", at)
		}
	}
	// Only B draws fence tokens here, one as each of its rounds starts. A third
	// new one means two whole rounds ran with the change open: the first may
	// only have finished a boundary taken earlier, the second took its own.
	tokens := func() int { return b.count("SELECT last_value FROM searchdb_fence_seq") }
	drawn := tokens()
	b.eventually(30*time.Second, "B runs rounds during the uncommitted change", func() string {
		held()
		if n := tokens() - drawn; n < 3 {
			return fmt.Sprintf("%d rounds started", n)
		}
		return ""
	})
	held()
	b.ok(marking.Commit(b.ctx))
	b.settle("b", "a")
	b.traffic.gone(id)
	b.expectListed("after the slow change", a, bee)
}

// expectNoMarks: the release receiving writes keeps no marks of its own.
func (b *blueGreen) expectNoMarks(writer string) {
	b.t.Helper()
	if n := b.count("SELECT count(*) FROM searchdb_dirty WHERE target=$1", writer); n != 0 {
		b.t.Fatalf("writer %s accumulated %d marks", writer, n)
	}
}

// expectBrokenSkipped queues a posting neither release can build: the follower
// moves past it instead of stalling.
func (b *blueGreen) expectBrokenSkipped() {
	b.t.Helper()
	broken := seedJob(b.t, b.pool, "broken", "Broken Engineer", "co-1", "fp-broken", []string{"Lisbon"}, nil)
	b.exec(`UPDATE jobs SET enrichment='{"summary":5}' WHERE id=$1`, broken)
	enqueue(b.t, b.pool, broken)
	var since time.Time
	b.ok(b.pool.QueryRow(b.ctx, "SELECT clock_timestamp()").Scan(&since))
	b.eventually(30*time.Second, "B moves past a posting it cannot build", func() string {
		target := b.target("b")
		marks := b.count("SELECT count(*) FROM searchdb_dirty WHERE target='b' AND job_id=$1", broken)
		if marks != 0 || target.Error != "" || target.BoundaryAt == nil || !target.BoundaryAt.After(since) {
			return fmt.Sprintf("%d marks, %+v", marks, target)
		}
		return ""
	})
	b.exec("DELETE FROM jobs WHERE id=$1", broken)
	b.settle("b", "a")
}

// expectFollowerReconnects ends the session holding the follow lock.
func (b *blueGreen) expectFollowerReconnects() {
	b.t.Helper()
	if n := b.count(`SELECT count(*) FILTER (WHERE pg_terminate_backend(l.pid)) FROM pg_locks l,
		(SELECT hashtextextended('freehire/searchdb-follow/b', 0) AS key) k
		WHERE l.locktype='advisory' AND l.granted AND l.objsubid=1
			AND l.database=(SELECT oid FROM pg_database WHERE datname=current_database())
			AND l.classid=((k.key >> 32) & 4294967295)::oid AND l.objid=(k.key & 4294967295)::oid`); n != 1 {
		b.t.Fatalf("ended %d follow-lock sessions", n)
	}
	b.addJob("reconnected", "Reconnected Engineer", "co-2")
	b.settle("b", "a")
}
