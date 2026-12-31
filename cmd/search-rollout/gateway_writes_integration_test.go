//go:build integration

package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/search/rollout"
)

const (
	writeCIDocuments = "/indexes/jobs/documents"
	writeCIWait      = 20 * time.Second
)

func writeCIToken(token uint64) string { return strconv.FormatUint(token, 10) }

func TestWriteCIRefusedWritesReachNoEngine(t *testing.T) {
	r := writeCINew(t)
	r.want(r.send("POST", "/fence", "{}"), http.StatusForbidden, "only the coordinator")
	// Nothing installed yet.
	r.want(r.send("POST", writeCIDocuments, "[]"), http.StatusServiceUnavailable, "rollout unavailable")
	r.route(rollout.Canary, false)
	for _, tc := range []struct {
		set, path, body string
		header          []string
		status          int
		want            string
	}{
		{"detached=true", writeCIDocuments, "[]", nil, 503, "detached"},
		{"phase='promoting'", writeCIDocuments, "[]", nil, 503, "ownership is changing"},
		{"", writeCIDocuments, "[]", []string{rollout.EpochHeader, "soon"}, 409, "invalid writer epoch"},
		{"", writeCIDocuments, "[]", []string{rollout.EpochHeader, "2", rollout.ReleaseHeader, "a"}, 409, "no longer owns writes"},
		{"", "/dumps", "{}", nil, 409, "refused during a SearchDB upgrade"},
		{"", writeCIDocuments, "[{", []string{rollout.ReleaseHeader, "a"}, 409, "documents"},
		{"", writeCIDocuments, `[{"id":1}]`, nil, 409, "full documents from release"},
		{"", "/r/b/dumps", "{}", nil, 409, "stale_write"},
		{"", "/r/a/indexes", `{"uid":"jobs"}`, nil, 409, "use the default route"},
		{"", "/r/b/indexes", `{"uid":"jobs"}`, []string{rollout.FenceHeader, "7"}, 409, "another epoch"},
		{"", "/r/zz/indexes", `{"uid":"jobs"}`, nil, 404, "unknown release"},
	} {
		if tc.set != "" {
			r.exec("UPDATE searchdb_rollout SET " + tc.set)
		}
		r.want(r.send("POST", tc.path, tc.body, tc.header...), tc.status, tc.want)
		r.exec("UPDATE searchdb_rollout SET detached=false, phase='canary'")
	}
	if calls := append(r.a.sent(""), r.b.sent("")...); len(calls) != 0 {
		t.Fatalf("refused writes reached an engine: %v", calls)
	}
}

// A full write naming jobs that are not public hides them again before it is
// sent, and queues their removal once it is answered.
func TestWriteCIFullWriteNeverBringsBackAHiddenJob(t *testing.T) {
	r := writeCINew(t)
	r.route(rollout.Idle, false)
	open, closed, private := r.job("open"), r.job("closed"), r.job("private")
	const missing = 900001
	r.exec("UPDATE jobs SET closed_at=now() WHERE id=$1", closed)
	r.exec("UPDATE jobs SET is_private=true WHERE id=$1", private)
	// As after the removal was confirmed everywhere, with an older one given up.
	r.exec("UPDATE searchdb_hidden SET applied=true")
	r.exec("DELETE FROM search_delete_outbox")
	r.exec("INSERT INTO search_delete_outbox (job_id, attempts, failed_at, last_error) VALUES ($1, 9, now(), 'x')", closed)
	var hidden, recorded []int64
	r.a.on(func(http.ResponseWriter, *http.Request) bool {
		hidden = r.ids("SELECT job_id FROM searchdb_hidden WHERE NOT applied ORDER BY job_id")
		recorded = r.ids("SELECT unnest(job_ids) FROM searchdb_writes ORDER BY 1")
		return false
	})
	seen := r.g.rehidden.Load()

	w := r.send("POST", writeCIDocuments, writeCIDocs(open, closed, private, missing))
	r.want(w, http.StatusAccepted, fmt.Sprintf(`"taskUid":%d`, 5*rollout.TaskIDSpace))
	if !slices.Equal(hidden, []int64{private, missing}) || !slices.Equal(recorded, []int64{open, closed, private, missing}) {
		t.Fatalf("while sent: hidden %v, recorded %v", hidden, recorded)
	}
	if r.g.rehidden.Load() == seen {
		t.Fatal("reads under way were not told of the job hidden again")
	}
	r.wantIDs("SELECT unnest(job_ids) FROM searchdb_writes")
	r.wantIDs("SELECT job_id FROM search_delete_outbox", closed, private, missing)
	r.wantTrue("bool_and(failed_at IS NULL AND attempts = 0) FROM search_delete_outbox")
	sent := r.a.sent(writeCIDocuments)[0].header
	if sent.Get(rollout.UnfencedHeader) != writeCIToken(rollout.EpochToken(writeCIEpoch)) ||
		sent.Get(rollout.FenceHeader) != "" || sent.Get("Authorization") != "Bearer engine-a" {
		t.Fatalf("unfenced write headers = %v", sent)
	}
	// Idle, a write the gateway does not know is still the writer's.
	r.want(r.send("POST", "/dumps", "{}"), http.StatusAccepted, "taskUid")
}

// A barrier raises the writer's token without waiting for writes on their way:
// one refused as stale goes again, recorded under the new token.
func TestWriteCIStaleTokenIsSentAgain(t *testing.T) {
	r := writeCINew(t)
	r.route(rollout.Idle, true)
	id := r.job("open")
	var recorded []int64
	r.a.on(func(w http.ResponseWriter, _ *http.Request) bool {
		recorded = append(recorded, writeCIValue[int64](r, "SELECT token FROM searchdb_writes"))
		if len(recorded) > 1 {
			return false
		}
		writeCIValue[int64](r, "UPDATE searchdb_rollout SET write_generation=write_generation+1 RETURNING write_generation")
		writeCIReply(w, http.StatusConflict, map[string]string{"code": "stale_write"})
		return true
	})
	r.want(r.send("POST", writeCIDocuments, writeCIDocs(id)), http.StatusAccepted, "taskUid")
	calls := r.a.sent(writeCIDocuments)
	first, second := rollout.WriterToken(writeCIEpoch, 1), rollout.WriterToken(writeCIEpoch, 2)
	if len(calls) != 2 || calls[0].header.Get(rollout.FenceHeader) != writeCIToken(first) ||
		calls[1].header.Get(rollout.FenceHeader) != writeCIToken(second) ||
		!slices.Equal(recorded, []int64{int64(first), int64(second)}) { //nolint:gosec // epoch 3
		t.Fatalf("calls %v, recorded tokens %v", calls, recorded)
	}
	// The same generation: the refusal is the producer's to see.
	r.a.fail(writeCIDocuments, http.StatusConflict, `{"code":"other"}`)
	r.want(r.send("POST", writeCIDocuments, writeCIDocs(id)), http.StatusConflict, "other")
	if n := len(r.a.sent(writeCIDocuments)); n != 3 {
		t.Fatalf("%d calls, want one more", n)
	}
	r.wantIDs("SELECT unnest(job_ids) FROM searchdb_writes")
}

// While an upgrade runs, the standby is told to rebuild what the writer took,
// and the writer too when it may not hold the write.
func TestWriteCIActiveWritesAreMarked(t *testing.T) {
	r := writeCINew(t)
	r.route(rollout.Canary, true)
	first, second, third := r.job("first"), r.job("second"), r.job("third")
	r.exec("DELETE FROM searchdb_dirty")
	from := []string{rollout.ReleaseHeader, "a", rollout.EpochHeader, strconv.Itoa(writeCIEpoch)}
	const ofA = "SELECT job_id FROM searchdb_dirty WHERE target='a'"
	const ofB = "SELECT job_id FROM searchdb_dirty WHERE target='b'"

	r.want(r.send("POST", writeCIDocuments+"/delete-batch", fmt.Sprintf("[%d]", first), from...), 202, "taskUid")
	r.wantIDs(ofA)
	r.wantIDs(ofB, first)
	r.wantTrue("bool_and(removal) FROM searchdb_dirty WHERE target='b'")

	r.a.fail(writeCIDocuments, http.StatusInternalServerError, "broken")
	r.want(r.send("PUT", writeCIDocuments, writeCIDocs(second), from...), 500, "broken")
	r.wantIDs(ofA, second)
	r.wantIDs(ofB, first, second)
	r.wantIDs("SELECT unnest(job_ids) FROM searchdb_writes")

	// No answer at all: the record stays for a barrier.
	r.a.on(func(http.ResponseWriter, *http.Request) bool { panic(http.ErrAbortHandler) })
	r.want(r.send("POST", writeCIDocuments, writeCIDocs(third), from...), 502, "outcome unknown")
	r.wantIDs(ofA, second, third)
	r.wantIDs("SELECT unnest(job_ids) FROM searchdb_writes", third)
}

func TestWriteCIUnrecordedWriteIsNotSent(t *testing.T) {
	r := writeCINew(t)
	r.route(rollout.Idle, false)
	id := r.job("open")
	r.exec("ALTER TABLE searchdb_writes ADD CONSTRAINT writeci_full CHECK (false) NOT VALID")
	r.want(r.send("POST", writeCIDocuments, writeCIDocs(id)), 503, "rollout unavailable")
	if len(r.a.sent("")) != 0 || len(r.g.answered) != 1 {
		t.Fatalf("engine calls %d, records to settle %d", len(r.a.sent("")), len(r.g.answered))
	}
	r.g.settleAnswered(r.ctx)
	if len(r.g.answered) != 0 {
		t.Fatal("the record that never committed is still to settle")
	}
}

func TestWriteCIAnsweredRecordIsSettledLater(t *testing.T) {
	r := writeCINew(t)
	r.route(rollout.Idle, false)
	id := r.job("open")
	r.a.on(func(http.ResponseWriter, *http.Request) bool {
		if _, err := r.pool.Exec(r.ctx, "ALTER TABLE searchdb_writes RENAME TO writeci_away"); err != nil {
			t.Error(err)
		}
		return false
	})
	r.want(r.send("POST", writeCIDocuments, writeCIDocs(id)), 202, "taskUid")
	r.g.settleAnswered(r.ctx)
	if len(r.g.answered) != 1 {
		t.Fatalf("records to settle = %v, want the one that could not be dropped", r.g.answered)
	}
	r.exec("ALTER TABLE writeci_away RENAME TO searchdb_writes")
	r.g.settleAnswered(r.ctx)
	if len(r.g.answered) != 0 {
		t.Fatalf("records to settle = %v", r.g.answered)
	}
	r.wantIDs("SELECT unnest(job_ids) FROM searchdb_writes")
}

// A rollback asks writes to stop: a hung engine must not keep the write lock.
func TestWriteCIRollbackStopsAHungWrite(t *testing.T) {
	r := writeCINew(t)
	r.route(rollout.Canary, true)
	// A session of its own, reserved before the write: the one holding the shared
	// lock would be granted the exclusive one too.
	other, err := r.pool.Acquire(r.ctx)
	r.must(err)
	defer other.Release()
	lockFree := func() (free bool) {
		t.Helper()
		r.must(other.QueryRow(r.ctx, "SELECT pg_try_advisory_xact_lock(hashtextextended($1,0))",
			rollout.WriteLock).Scan(&free))
		return free
	}

	// abandon lets the engine go when the test fails before the gateway does.
	started, abandon := make(chan struct{}), make(chan struct{})
	r.a.on(func(_ http.ResponseWriter, req *http.Request) bool {
		close(started)
		select {
		case <-req.Context().Done():
		case <-abandon:
		}
		return true
	})
	t.Cleanup(func() { close(abandon) }) // runs before the engine's server closes
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- r.send("POST", writeCIDocuments, "[]", rollout.ReleaseHeader, "a") }()
	select {
	case <-started:
	case w := <-done:
		t.Fatalf("answered without asking the engine: %d %s", w.Code, w.Body)
	case <-time.After(writeCIWait):
		t.Fatal("the write never reached the engine")
	}
	if lockFree() {
		t.Fatal("a write in flight does not hold the write lock")
	}
	r.exec("UPDATE searchdb_rollout SET interrupt=true")
	r.must(r.g.reload(r.ctx))
	select {
	case w := <-done:
		r.want(w, http.StatusBadGateway, "outcome unknown")
	case <-time.After(writeCIWait):
		t.Fatal("the write outlived the rollback")
	}
	if !lockFree() {
		t.Fatal("the stopped write kept the write lock")
	}

	// A control read of the writer being left is dropped at once, the standby's is not.
	writer, stop := r.g.abandonable(r.ctx, "a")
	defer stop()
	standby, release := r.g.abandonable(r.ctx, "b")
	defer release()
	if writer.Err() == nil || standby.Err() != nil {
		t.Fatalf("writer %v, standby %v", writer.Err(), standby.Err())
	}
}
