//go:build integration

package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/strelov1/freehire/internal/search/rollout"
)

const writeCIPending = "SELECT job_id FROM searchdb_hidden WHERE NOT applied"

func TestWriteCIHiddenListIsCompleteOrRefused(t *testing.T) {
	r := writeCINew(t)
	r.exec("INSERT INTO searchdb_hidden (job_id, revision, applied) VALUES (7, 1, false), (3, 2, false), (5, 3, true)")
	ids, err := r.g.hidden(r.ctx)
	if err != nil || len(ids) != 2 || ids[0] != 3 || ids[1] != 7 {
		t.Fatalf("hidden = %v, %v", ids, err)
	}
	r.exec("INSERT INTO searchdb_hidden (job_id, revision) SELECT n, n FROM generate_series(100, 100 + $1::int) n", maxHidden)
	if _, err := r.g.hidden(r.ctx); !errors.Is(err, errHidden) {
		t.Fatalf("over the engine's limit: %v", err)
	}
	gone, cancel := context.WithCancel(r.ctx)
	cancel()
	if _, err := r.g.hidden(gone); !errors.Is(err, errHidden) {
		t.Fatalf("without the database: %v", err)
	}
}

func TestWriteCIReadRunsAgainWhileJobsAreHidden(t *testing.T) {
	r := writeCINew(t)
	reads := 0
	hiding := func() error {
		reads++
		r.g.rehidden.Add(1)
		return nil
	}
	if err := r.g.unhidden(true, hiding); !errors.Is(err, errHidden) || reads != 3 {
		t.Fatalf("jobs read: %d reads, %v", reads, err)
	}
	reads = 0
	if err := r.g.unhidden(false, hiding); err != nil || reads != 1 {
		t.Fatalf("other read: %d reads, %v", reads, err)
	}
	broken := errors.New("broken")
	if err := r.g.unhidden(true, func() error { return broken }); !errors.Is(err, broken) {
		t.Fatalf("failed read: %v", err)
	}
}

func TestWriteCIWhichReadsAndReleasesShowJobs(t *testing.T) {
	for _, tc := range []struct {
		method, path, body string
		want               bool
	}{
		{"POST", "/multi-search", `{"queries":[{"indexUid":"companies"},{"indexUid":"jobs"}]}`, true},
		{"POST", "/multi-search", `{"queries":[{"indexUid":"companies"}]}`, false},
		{"POST", "/indexes/jobs/search", "{}", true},
		{"POST", "/indexes/jobs_rebuild/documents/fetch", "{}", true},
		{"POST", "/indexes/companies/search", "{}", false},
		{"POST", "/indexes/jobs/drain-audit", "{}", false},
		{"GET", "/indexes/jobs/search", "", false},
	} {
		if got := readsJobs(tc.method, tc.path, []byte(tc.body)); got != tc.want {
			t.Errorf("readsJobs(%s %s %s) = %v", tc.method, tc.path, tc.body, got)
		}
	}

	r := writeCINew(t)
	r.route(rollout.Canary, false)
	answers := func(release string, want bool) {
		t.Helper()
		if got, err := r.g.answers(r.ctx, release); err != nil || got != want {
			t.Fatalf("answers(%s) = %v, %v", release, got, err)
		}
	}
	answers("a", true)
	answers("b", false)
	r.exec("UPDATE searchdb_target SET built=true WHERE release='b'")
	answers("b", true) // the view lags the build
	r.exec("DELETE FROM searchdb_rollout")
	r.g.view.Store(nil)
	if _, err := r.g.answers(r.ctx, "a"); !errors.Is(err, rollout.ErrNotInstalled) {
		t.Fatalf("without a route: %v", err)
	}
}

// A hidden job stops being excluded only when no release that may answer holds
// it and nothing queued can add it again.
func TestWriteCIHiddenJobIsConfirmedOnlyOnceGone(t *testing.T) {
	r := writeCINew(t)
	r.route(rollout.Idle, false)
	stuck, gone, rebuilding, failed := r.job("stuck"), r.job("gone"), r.job("rebuilding"), r.job("failed")
	r.exec("UPDATE jobs SET is_private=true WHERE source='writeci'")
	r.exec("DELETE FROM search_delete_outbox WHERE job_id <> $1", failed)
	r.exec("UPDATE search_delete_outbox SET failed_at=now(), attempts=9 WHERE job_id=$1", failed)
	// A write that waited for this job to turn public hid it after.
	shown := r.job("shown")
	r.exec("INSERT INTO searchdb_hidden (job_id, revision) VALUES ($1, 41)", shown)

	// Without a view no engine is asked, yet a public job is let through.
	view := r.g.view.Swap(nil)
	r.must(r.g.confirmHidden(r.ctx))
	r.wantIDs("SELECT job_id FROM searchdb_hidden", stuck, gone, rebuilding, failed)
	r.wantTrue("revisions > 0 FROM searchdb_hidden_total") // folded, not forgotten
	r.g.view.Store(view)

	r.a.set(func(e *writeCIEngine) { e.held = map[string][]int64{"jobs": {stuck}, "jobs_rebuild": {}} })
	r.b.set(func(e *writeCIEngine) { e.held = map[string][]int64{"jobs_rebuild": {rebuilding}} })
	r.must(r.g.confirmHidden(r.ctx))
	r.wantIDs(writeCIPending, stuck, rebuilding, failed)
	r.wantIDs("SELECT job_id FROM search_delete_outbox", stuck, failed)
	r.wantTrue("bool_and(failed_at IS NULL AND attempts = 0) FROM search_delete_outbox")

	// An engine that cannot say keeps every job excluded.
	r.exec("DELETE FROM search_delete_outbox")
	const fetch = "/indexes/jobs/documents/fetch"
	for _, broken := range []struct {
		status     int
		body, want string
	}{{500, "down", "status 500"}, {200, "not json", "a: jobs"}} {
		r.a.fail(fetch, broken.status, broken.body)
		if err := r.g.confirmHidden(r.ctx); err == nil || !strings.Contains(err.Error(), broken.want) {
			t.Fatalf("engine answering %d %q: %v", broken.status, broken.body, err)
		}
	}
	r.a.on(func(http.ResponseWriter, *http.Request) bool { panic(http.ErrAbortHandler) })
	if err := r.g.confirmHidden(r.ctx); err == nil {
		t.Fatal("an unreachable engine confirmed a removal")
	}
	if _, err := r.g.holds(r.ctx, "zz", "jobs", []int64{stuck}); err == nil {
		t.Fatal("an unknown release answered")
	}
	r.wantIDs("SELECT job_id FROM searchdb_hidden", stuck, rebuilding, failed)

	for _, table := range []string{"searchdb_hidden_total", "searchdb_hidden"} {
		r.exec("ALTER TABLE " + table + " RENAME TO writeci_away")
		if err := r.g.confirmHidden(r.ctx); err == nil {
			t.Fatalf("confirmed without %s", table)
		}
		r.exec("ALTER TABLE writeci_away RENAME TO " + table)
	}
}

// lost records a write that a gateway process left behind.
func (r *writeCIRig) lost(release string, n int64, token uint64, ids ...int64) {
	r.t.Helper()
	r.exec("INSERT INTO searchdb_writes (gateway, n, release, token, job_ids) VALUES ('gone', $1, $2, $3, $4)",
		n, release, int64(token), ids) //nolint:gosec // a small epoch
}

func (r *writeCIRig) fenceOff() error {
	var barriers sync.WaitGroup
	err := r.g.fenceOff(r.ctx, &barriers)
	barriers.Wait()
	return err
}

const writeCILeft = "SELECT n FROM searchdb_writes"

// A lost write is fenced off before its jobs are written or removed again.
func TestWriteCIBarrierResolvesTheWritersLostWrite(t *testing.T) {
	r := writeCINew(t)
	r.route(rollout.Idle, true)
	open, closed, private := r.job("open"), r.job("closed"), r.job("private")
	r.exec("UPDATE jobs SET closed_at=now() WHERE id=$1", closed)
	r.exec("UPDATE jobs SET is_private=true WHERE id=$1", private)
	r.exec("UPDATE searchdb_hidden SET applied=true")
	r.exec("DELETE FROM search_delete_outbox")
	r.exec("DELETE FROM search_outbox")
	r.lost("a", 1, rollout.WriterToken(writeCIEpoch, 1), open, closed, private)

	r.must(r.fenceOff())
	fences := r.a.sent("/fence")
	want := `{"token":` + writeCIToken(rollout.WriterToken(writeCIEpoch, 2)) + `}`
	if len(fences) != 1 || strings.TrimSpace(fences[0].body) != want {
		t.Fatalf("fences = %v, want %s", fences, want)
	}
	r.wantTrue("write_generation = 2 FROM searchdb_rollout")
	r.wantIDs(writeCILeft)
	r.wantIDs("SELECT job_id FROM search_outbox", open)
	r.wantIDs("SELECT job_id FROM search_delete_outbox", closed, private)
	r.wantIDs(writeCIPending, private)
}

func TestWriteCIStandbyBarrier(t *testing.T) {
	r := writeCINew(t)
	r.route(rollout.Canary, true)
	id := r.job("open")
	epoch := rollout.EpochToken(writeCIEpoch)
	r.b.set(func(e *writeCIEngine) { e.caps.Fence = epoch | 9 })

	// Still running here, or already barred: left alone.
	n := r.g.begin()
	r.exec("INSERT INTO searchdb_writes (gateway, n, release, token, job_ids) VALUES ($1, $2, 'b', 1, $3)",
		r.g.id, n, []int64{id})
	r.must(r.fenceOff())
	r.wantIDs(writeCILeft, n)
	r.g.finished(n)
	if !r.g.claimBarrier("b") || r.g.claimBarrier("b") {
		t.Fatal("one barrier per release")
	}
	r.must(r.fenceOff())
	r.wantIDs(writeCILeft, n)
	r.g.releaseBarrier("b")

	r.must(r.fenceOff())
	r.wantIDs(writeCILeft)
	if fences := r.b.sent("/fence"); len(fences) != 1 || !strings.Contains(fences[0].body, writeCIToken(epoch|9)) {
		t.Fatalf("standby fences = %v", fences)
	}

	// A token the engine is not past, or an engine that cannot say: nothing is resolved.
	r.lost("b", 2, epoch|12, id)
	r.must(r.fenceOff())
	r.b.fail("/capabilities", 500, "down")
	r.must(r.fenceOff())
	r.wantIDs(writeCILeft, 2)
	if len(r.b.sent("/fence")) != 1 {
		t.Fatal("fenced below a lost write")
	}

	// The route moved on under the writer's barrier.
	stale := rollout.State{Writer: "a", Epoch: writeCIEpoch, WriteGeneration: 7}
	writes := []lostWrite{{gateway: "gone", n: 3, release: "a", token: int64(rollout.WriterToken(writeCIEpoch, 7))}} //nolint:gosec // epoch 3
	if err := r.g.fenceRelease(r.ctx, stale, "a", writes); err == nil || len(r.a.sent("/fence")) != 0 {
		t.Fatalf("stale barrier: %v", err)
	}
}

func TestWriteCILostWritesWithoutABarrier(t *testing.T) {
	r := writeCINew(t)
	r.route(rollout.Idle, false)
	id := r.job("open")
	r.lost("zz", 1, 5, id)
	r.lost("b", 2, 5, id)
	r.lost("a", 3, 5, id)
	// No release left to read "zz"; unfenced, a fence would refuse direct producers.
	r.must(r.fenceOff())
	r.wantIDs(writeCILeft, 2, 3)
	r.exec("UPDATE searchdb_rollout SET candidate=NULL")
	r.must(r.fenceOff())
	r.wantIDs(writeCILeft, 3)
	if len(r.a.sent("/fence"))+len(r.b.sent("/fence")) != 0 {
		t.Fatal("an unfenced route was fenced")
	}

	r.lost("zz", 4, 5, id)
	r.exec("ALTER TABLE search_outbox RENAME TO writeci_away")
	if err := r.fenceOff(); err == nil || !strings.Contains(err.Error(), "settle fenced writes") {
		t.Fatalf("unresolved write: %v", err)
	}
	r.exec("ALTER TABLE writeci_away RENAME TO search_outbox")
	r.wantIDs(writeCILeft, 3, 4)
	r.exec("DELETE FROM searchdb_rollout")
	if err := r.fenceOff(); !errors.Is(err, rollout.ErrNotInstalled) {
		t.Fatalf("without a route: %v", err)
	}
}
