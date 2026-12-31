//go:build integration

package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"math"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/testdb"
	"github.com/strelov1/freehire/internal/search/rollout"
	"github.com/strelov1/freehire/internal/search/search"
)

const openFilter = "NOT is_closed = true AND NOT is_duplicate = true"

// gate lets a test step pass on a handful of observations.
var gate = []string{"-min-requests", "3", "-min-aligned", "3", "-min-dwell", "0s", "-max-latency-ratio", "100", "-max-p99", "30s"}

func gated(args ...string) []string { return append(args, gate...) }

// TestSearchDBBlueGreen runs A -> B -> A with two live engines, the rollout
// gateway, the coordinator and both drains as separate processes against a
// disposable PostgreSQL, under read traffic and source changes. It takes the
// binaries from the environment (docs/agents/workers/searchdb.md).
func TestSearchDBBlueGreen(t *testing.T) {
	engineBin, rolloutBin := os.Getenv("FREEHIRE_NATIVE_BIN"), os.Getenv("FREEHIRE_ROLLOUT_BIN")
	drainBin, reindexBin := os.Getenv("FREEHIRE_DRAIN_BIN"), os.Getenv("FREEHIRE_REINDEX_BIN")
	if engineBin == "" || rolloutBin == "" || drainBin == "" || reindexBin == "" {
		t.Skip("set the FREEHIRE_{NATIVE,ROLLOUT,DRAIN,REINDEX}_BIN binaries")
	}
	t.Setenv("FREEHIRE_SEARCHDB", "1")
	t.Setenv("FREEHIRE_NATIVE_ADDR", "")
	t.Setenv("FREEHIRE_SEARCHDB_RELEASE", "")
	ctx := t.Context()
	b := &blueGreen{t: t, ctx: ctx, dir: t.TempDir(), rolloutBin: rolloutBin, drainBin: drainBin, reindexBin: reindexBin,
		tracked: map[int64]bool{}}
	// SEARCHDB_BLUEGREEN_JOBS rehearses the same scenario on a larger catalog.
	// The test needs 30 jobs of its own; the rest only add size.
	if total := os.Getenv("SEARCHDB_BLUEGREEN_JOBS"); total != "" {
		n, err := strconv.Atoi(total)
		b.ok(err)
		b.bulk = max(n-30, 0)
		b.slack = time.Duration(b.bulk) * 2 * time.Millisecond
	}
	t.Cleanup(b.dumpLogs)
	b.pool = testdb.Pool(t)
	b.schema()

	a := b.engine("a", engineBin, rand.Text())
	bee := b.engine("b", engineBin, rand.Text())
	b.oldKey = rand.Text()
	b.manifest = b.writeManifest("manifest.json", map[string]*engineProc{"a": a, "b": bee}, nil)
	b.gatewayKey = rand.Text()
	b.env = append(os.Environ(),
		"DATABASE_URL="+b.pool.Config().ConnString(), "FREEHIRE_SEARCHDB=1", "FREEHIRE_NATIVE_ADDR=",
		"FREEHIRE_SEARCHDB_ROLLBACK=", "FREEHIRE_SEARCHDB_ONLINE=", "FACETD_URL=", "REDIS_URL=",
		// A wave takes longer against a larger index.
		"SEARCH_DRAIN_CALL_TIMEOUT_SECONDS="+strconv.Itoa(10+b.bulk/10000), "SEARCH_DRAIN_LEASE_SECONDS=10",
		"REINDEX_MIN_FREE_GB=0",
		"BG_KEY_A="+a.key, "BG_KEY_B="+bee.key, "BG_KEY_OLD="+b.oldKey)

	// Single server, as before the upgrade: the drain writes A directly.
	clientA := search.NewClient(a.url(), a.key)
	b.ok(clientA.EnsureIndex(ctx))
	for i := range 6 {
		b.exec("INSERT INTO companies (slug, name, job_count) VALUES ($1, $2, 5)", fmt.Sprintf("co-%d", i), fmt.Sprintf("Company %d", i))
	}
	for i := range 30 {
		b.addJob(fmt.Sprintf("seed-%02d", i), fmt.Sprintf("Engineer %02d", i), fmt.Sprintf("co-%d", i%6))
	}
	b.addBulk()
	started := time.Now()
	// The first load of a server: nothing was acknowledged before it.
	b.drainOnce("", a.url(), a.key, "-loaded-at=0")
	b.measure("A loaded", started, a)
	b.rebuildCompanies(a.url(), a.key)
	b.rebuildSuggestions(a.url(), a.key)
	b.expectListed("single server", a)

	// Compatibility is checked before anything changes.
	out := b.coordinate(0, "check", "-from", "a", "-to", "b")
	if !strings.Contains(out, "a features") || strings.Contains(out, "FAIL") {
		t.Fatalf("check of equal releases:\n%s", out)
	}
	b.checkIncompatible(a, bee)

	b.coordinate(0, "init", "-writer", "a")
	b.startGateway()
	b.addJob("idle", "Idle Engineer", "co-1")
	b.drainOnce("a", b.gatewayURL, b.gatewayKey)
	// Until prepare the gateway sends no fence: producers still writing to A
	// directly keep working.
	if status := b.engineWrite(a, "/indexes/jobs/documents", `[]`, ""); status != http.StatusAccepted {
		t.Fatalf("an idle gateway fenced A: %d", status)
	}
	b.coordinate(0, "prepare", "-candidate", "b")

	writerA := b.follow("a")
	followerB := b.follow("b")
	started = time.Now()
	b.standbyBuild("b")
	b.measure("B built", started, a, bee)
	b.eventually(30*time.Second, "B attests its first boundary", func() string {
		target := b.target("b")
		if !target.Built || target.AttestedEpoch != 1 || target.Error != "" {
			return fmt.Sprintf("%+v", target)
		}
		return ""
	})
	b.measure("B attested", started, a, bee)
	b.eventually(30*time.Second, "B completes a full audit", func() string {
		if target := b.target("b"); target.AuditPasses < 1 {
			return fmt.Sprintf("%+v", target)
		}
		return ""
	})
	b.measure("B audited", started, a, bee)
	writerA = b.expectAgedOutKept(a, bee, writerA)
	b.expectExpiryFollowed(a, bee)
	// Companies and suggestions are rebuilt on both; B must not be older.
	b.rebuildCompanies(b.gatewayURL, b.gatewayKey)
	b.expectRefused("share", "companies are older", "share", "0")
	b.rebuildCompanies(b.gatewayURL+"/r/b", b.gatewayKey)
	b.rebuildSuggestions(b.gatewayURL+"/r/b", b.gatewayKey)
	b.expectListed("standby after build", bee)
	b.expectObservationsSurviveRestart()

	b.traffic = b.startTraffic()
	defer b.traffic.stop()
	b.share(0)
	removals := b.mutate("canary", 1)
	b.settle("b", "a")
	b.traffic.gone(removals...)
	b.expectListed("after canary changes", a, bee)
	// A producer's direct write reaches the writer and marks only the standby.
	patch := fmt.Sprintf(`[{"id":%d,"title":"Engineer 05"}]`, b.pick("seed-05"))
	if status := b.gatewayStatus(http.MethodPost, "/indexes/jobs/documents?skipCreation=true", patch,
		map[string]string{rollout.ReleaseHeader: "a"}); status != http.StatusAccepted {
		t.Fatalf("direct patch during a canary: %d", status)
	}
	b.settle("b", "a")
	b.expectNoMarks("a")
	b.expectBoundaryWaitsForMarks(a, bee)
	for _, share := range []int{1, 10, 50, 100} {
		b.share(share)
	}
	b.expectAnsweredBy("b")
	// A maintenance pass reads back from the writer even at 100%.
	for header, want := range map[string]string{"": "b", "writer": "a"} {
		resp, data, err := b.gatewayRequest(http.MethodPost, "/indexes/jobs/documents/fetch", `{"limit":1}`,
			map[string]string{rollout.ReadHeader: header})
		b.ok(err)
		if resp.StatusCode != http.StatusOK || resp.Header.Get(rollout.ReleaseHeader) != want {
			t.Fatalf("fetch with read %q: %d from %q %s", header, resp.StatusCode, resp.Header.Get(rollout.ReleaseHeader), data)
		}
	}

	// B fails under canary load: reads return to A and the share is withdrawn.
	bee.kill()
	b.eventually(15*time.Second, "the failed candidate is withdrawn", func() string {
		state := b.state()
		if state.Share != 0 || !strings.HasPrefix(state.Note, "withdrawn") {
			return fmt.Sprintf("%+v", state)
		}
		return ""
	})
	b.expectAnsweredBy("a")
	bee.restart()
	b.settle("b", "a")
	// A withdrawn release takes no reads until `share 0` starts observation over.
	b.expectRefused("after withdrawal", "withdrawn from reads", "share", gated("1")...)
	for _, share := range []int{0, 1, 10, 50, 100} {
		b.share(share)
	}

	// A removal the standby has not applied yet never shows from it.
	followerB.stop(syscall.SIGTERM)
	removed := b.closeJob(b.pick("seed-07"))
	b.eventually(5*time.Second, "A applies the removal", func() string { return b.stillListed(a, removed) })
	// Search for the job by its title, so it would be on the first page.
	if release, ids := b.gatewaySearch("Engineer 07"); release != "b" || slices.Contains(ids, removed) {
		t.Fatalf("pending removal: answered by %s with %v", release, ids)
	}
	if ids := b.nativeSearch("Engineer 07"); slices.Contains(ids, removed) {
		t.Fatalf("native read showed a pending removal: %v", ids)
	}
	followerB = b.follow("b")
	b.settle("b", "a")
	b.traffic.gone(removed)

	b.expectUnsupportedRefused(a)
	b.expectBrokenSkipped()
	b.expectFollowerReconnects()

	// An old timer without the rollout cannot take over the queues.
	writerA.stop(syscall.SIGTERM)
	b.addJob("lonely", "Lonely Engineer", "co-1")
	old := b.command(b.drainBin, b.producerEnv("", b.gatewayURL, b.gatewayKey))
	if code, log := old(); code == 0 || !strings.Contains(log, "search queues belong to SearchDB release a") {
		t.Fatalf("an unaware drain was not refused (%d):\n%s", code, log)
	}
	writerA = b.follow("a")
	b.settle("b", "a")
	b.expectListed("after guarded claim", a, bee)

	// A handoff that cannot reconcile aborts and keeps A, in a new epoch.
	b.observed()
	b.expectRefused("backlog", "changes queued", "promote",
		gated("-to", "b", "-expected-epoch", "1", "-max-queued", "-1")...)
	followerB.stop(syscall.SIGTERM)
	// Without a clean audit, promotion refuses before it pauses anything.
	b.exec("UPDATE searchdb_target SET audit_last_found=1 WHERE release='b'")
	b.expectRefused("unaudited", "no clean full audit", "promote", gated("-to", "b", "-expected-epoch", "1")...)
	if state := b.state(); state.Epoch != 1 || state.Phase != rollout.Canary || state.Share != 100 {
		t.Fatalf("a refused promotion changed %+v", state)
	}
	b.exec("UPDATE searchdb_target SET audit_last_found=0 WHERE release='b'")
	b.addJob("during-pause", "Paused Engineer", "co-2")
	b.expectRefused("promote", "did not reconcile", "promote", gated("-to", "b", "-expected-epoch", "1", "-timeout", "3s")...)
	if state := b.state(); state.Writer != "a" || state.Epoch != 2 || state.Phase != rollout.Canary || state.Share != 0 {
		t.Fatalf("after abort %+v", state)
	}
	b.expectRefused("stale epoch", "epoch is 2, not 1", "promote", "-to", "b", "-expected-epoch", "1")
	followerB = b.follow("b")
	b.settle("b", "a")
	for _, share := range []int{1, 10, 50, 100} {
		b.share(share)
	}

	// A coordinator killed mid-handoff leaves writes paused and reads served;
	// rerunning the same command finishes it.
	b.observed()
	followerB.stop(syscall.SIGTERM)
	interrupted := b.startCoordinator("promote", gated("-to", "b", "-expected-epoch", "2", "-timeout", b.wait(time.Minute))...)
	b.eventually(15*time.Second, "handoff pauses writes", func() string {
		if state := b.state(); state.Phase != rollout.Promoting {
			return state.Phase
		}
		return ""
	})
	interrupted.stop(syscall.SIGKILL)
	if status := b.gatewayStatus(http.MethodPost, "/indexes/jobs/documents", `[{"id":1}]`, nil); status != http.StatusServiceUnavailable {
		t.Fatalf("write during an interrupted handoff returned %d", status)
	}
	if _, ids := b.gatewaySearch(""); len(ids) == 0 {
		t.Fatal("reads stopped during an interrupted handoff")
	}
	followerB = b.follow("b")
	b.eventually(30*time.Second, "B attests during the pause", func() string {
		if target := b.target("b"); target.AttestedEpoch != 2 || target.AuditPasses < 1 {
			return fmt.Sprintf("%+v", target)
		}
		return ""
	})
	t.Log(b.coordinate(0, "promote", gated("-to", "b", "-expected-epoch", "2", "-timeout", b.wait(time.Minute))...))
	if state := b.state(); state.Writer != "b" || state.Candidate != "a" || state.Epoch != 3 || state.Share != 0 {
		t.Fatalf("after promote %+v", state)
	}
	if out := b.coordinate(0, "promote", "-to", "b", "-expected-epoch", "2"); !strings.Contains(out, "already done") {
		t.Fatalf("rerun of a finished promote:\n%s", out)
	}
	b.expectGeneration("3.0")

	// The first writes into B, then everything the standby A must follow.
	removals = b.mutate("after-promote", 2)
	b.settle("a", "b")
	b.traffic.gone(removals...)
	b.expectListed("after promotion", a, bee)
	b.expectNoMarks("b")
	b.expectAnsweredBy("b")
	stale := rollout.WriterToken(2, math.MaxUint32)
	if status := b.engineWrite(a, "/indexes/jobs/documents", `[{"id":1}]`, strconv.FormatUint(stale, 10)); status != http.StatusConflict {
		t.Fatalf("a replaced writer's late write to A returned %d", status)
	}
	if status := b.engineWrite(a, "/indexes/jobs/documents", `[{"id":1}]`, ""); status != http.StatusConflict {
		t.Fatalf("an unfenced write to A returned %d", status)
	}
	if status := b.gatewayStatus(http.MethodPost, "/indexes/jobs/documents/delete-batch", `[1]`,
		map[string]string{rollout.ReleaseHeader: "a", rollout.EpochHeader: "2"}); status != http.StatusConflict {
		t.Fatalf("a producer of epoch 2 wrote through the gateway: %d", status)
	}

	// B hangs after promotion: reads return to the fresh A within an attempt,
	// and rollback abandons the writes stuck on B instead of waiting them out.
	b.ok(bee.process.cmd.Process.Signal(syscall.SIGSTOP))
	b.expectAnsweredBy("a")
	// After a few timeouts reads ask A first instead of each waiting out an
	// attempt on the hung writer; only an occasional probe waits.
	for range 3 {
		b.gatewaySearch("")
	}
	slow := 0
	for range 5 {
		start := time.Now()
		b.gatewaySearch("")
		if time.Since(start) > time.Second {
			slow++
		}
	}
	if slow > 1 {
		t.Fatalf("%d of 5 reads waited on the hung writer", slow)
	}
	removals = b.mutate("while-b-hangs", 3)
	b.eventually(20*time.Second, "A follows while B hangs", func() string { return b.listingDiff(a) })
	b.traffic.gone(removals...)
	// B's drain is stuck holding claims. FreeHire stretches the lease of an
	// indexing wave past a minute, so only the handoff can free these rows.
	b.claimAs("b")
	b.expectRefused("wrong release", "standby is", "rollback", "-to", "b", "-expected-epoch", "3")
	started = time.Now()
	rolled := b.coordinate(0, "rollback", "-to", "a", "-expected-epoch", "3", "-timeout", b.wait(time.Minute))
	t.Log(rolled)
	t.Logf("rollback from a hung writer took %s", time.Since(started).Round(time.Millisecond))
	bee.kill()
	if !strings.Contains(rolled, "could not be fenced") {
		t.Fatalf("rollback did not warn about the unreachable release:\n%s", rolled)
	}
	if state := b.state(); state.Writer != "a" || state.Candidate != "b" || state.Epoch != 4 {
		t.Fatalf("after rollback %+v", state)
	}
	b.expectGeneration("4.0")
	b.eventually(30*time.Second, "A drains the queues it took back", func() string {
		if n := b.count("SELECT (SELECT count(*) FROM search_outbox) + (SELECT count(*) FROM search_delete_outbox)"); n != 0 {
			var rows string
			b.ok(b.pool.QueryRow(b.ctx, `SELECT COALESCE(json_agg(q)::text,'') FROM (
				SELECT 'u' AS queue, job_id, attempts, claimed_at, failed_at, last_error FROM search_outbox
				UNION ALL SELECT 'd', job_id, attempts, claimed_at, failed_at, last_error FROM search_delete_outbox) q`).Scan(&rows))
			return fmt.Sprintf("%d queued %s", n, rows)
		}
		return b.listingDiff(a)
	})
	removals = b.mutate("after-rollback", 4)
	b.eventually(30*time.Second, "A writes after rollback", func() string { return b.listingDiff(a) })
	b.traffic.gone(removals...)

	// The failed release comes back empty, is rebuilt and follows again.
	bee.reset()
	started = time.Now()
	b.standbyBuild("b")
	b.measure("B rebuilt after losing its state", started, a, bee)
	b.eventually(30*time.Second, "the rebuilt B attests", func() string {
		if target := b.target("b"); target.AttestedEpoch != 4 || target.Error != "" || !target.Built {
			return fmt.Sprintf("%+v", target)
		}
		return ""
	})
	b.settle("b", "a")
	b.expectListed("rebuilt standby", a, bee)
	if built := b.target("b").CompaniesBuiltAt; built != nil {
		t.Fatalf("B lost its state but keeps companies built at %s", built)
	}

	// The ordinary way back, from a healthy B: it stays built and follows A.
	b.rebuildCompanies(b.gatewayURL+"/r/b", b.gatewayKey)
	b.rebuildSuggestions(b.gatewayURL+"/r/b", b.gatewayKey)
	for _, share := range []int{0, 1, 10, 50, 100} {
		b.share(share)
	}
	b.eventually(30*time.Second, "the rebuilt B passes a full audit", func() string {
		if target := b.target("b"); target.AuditPasses < 1 || target.AuditLastFound != 0 {
			return fmt.Sprintf("%+v", target)
		}
		return ""
	})
	b.observed()
	// A long unrelated transaction, like the nightly view roll-up, holds up
	// neither handoff.
	unrelated, err := b.pool.Begin(b.ctx)
	b.ok(err)
	defer unrelated.Rollback(context.Background())
	_, err = unrelated.Exec(b.ctx, "SELECT pg_current_xact_id()")
	b.ok(err)
	t.Log(b.coordinate(0, "promote", gated("-to", "b", "-expected-epoch", "4", "-timeout", b.wait(time.Minute))...))
	removals = b.mutate("into-b-again", 5)
	b.settle("a", "b")
	b.traffic.gone(removals...)
	b.expectListed("after the second promotion", a, bee)
	started = time.Now()
	t.Log(b.coordinate(0, "rollback", "-to", "a", "-expected-epoch", "5", "-timeout", b.wait(time.Minute)))
	t.Logf("rollback from a healthy writer took %s", time.Since(started).Round(time.Millisecond))
	b.eventually(30*time.Second, "B follows again without a rebuild", func() string {
		if target := b.target("b"); !target.Built || target.AttestedEpoch != 6 || target.Error != "" {
			return fmt.Sprintf("%+v", target)
		}
		return ""
	})
	removals = b.mutate("after-second-rollback", 6)
	b.settle("b", "a")
	b.traffic.gone(removals...)
	b.expectListed("after the healthy rollback", a, bee)
	b.ok(unrelated.Rollback(b.ctx))

	b.traffic.stop()
	b.traffic.report()

	b.coordinate(0, "finish", "-expected-epoch", "6")
	followerB.stop(syscall.SIGTERM)
	// The writer's drain and the gateway finish the removals of deleted jobs.
	b.eventually(30*time.Second, "hidden jobs are confirmed", func() string {
		if n := b.count("SELECT count(*) FROM searchdb_hidden WHERE NOT applied"); n != 0 {
			return fmt.Sprintf("%d pending", n)
		}
		return ""
	})
	writerA.stop(syscall.SIGTERM)
	b.coordinate(0, "detach")
	// The gateway, still running, takes no more writes, so it cannot fence A again.
	if status := b.gatewayStatus(http.MethodPost, "/indexes/jobs/documents", `[]`, nil); status != http.StatusServiceUnavailable {
		t.Fatalf("write through the gateway after detach: %d", status)
	}
	if status := b.engineWrite(a, "/indexes/jobs/documents", `[]`, ""); status != http.StatusAccepted {
		t.Fatalf("detached A still refuses unfenced writes: %d", status)
	}
	// Single server again, and an acknowledgement of a lost epoch is refused.
	final := b.addJob("final", "Final Engineer", "co-3")
	b.drainOnce("", a.url(), a.key)
	b.expectListed("single server again", a)
	b.expectStaleAckRefused(a, final)
}
