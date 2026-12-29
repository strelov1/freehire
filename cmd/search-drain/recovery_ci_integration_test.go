//go:build integration

package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/testdb"
	"github.com/strelov1/freehire/internal/search/search"
)

type auditRequest struct {
	IDs    []int64
	Offset *int64
	Fields []string
	Limit  int
}

type positionUpdate struct {
	From               search.JobsPosition
	Ready              bool
	Source             string
	Seq, After, Offset int64
}

// Only the HTTP peer is simulated. Claims, requeues, acknowledgements and
// writer exclusion use the migrated Postgres database and the worker's stores.
func recoveryServer(t *testing.T, start search.JobsPosition, page func(auditRequest) []auditSearchDBDocument, save func(positionUpdate) search.JobsPosition) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Authorization") != "Bearer test" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var reply any
		switch req.Method + " " + req.URL.Path {
		case "GET /indexes/jobs/drain-position":
			reply = start
		case "POST /indexes/jobs/drain-audit":
			var q auditRequest
			if err := json.NewDecoder(req.Body).Decode(&q); err != nil || (q.Offset != nil) == (q.IDs != nil) ||
				!slices.Equal(q.Fields, []string{"id", "updated_at", "is_closed", "is_duplicate"}) {
				t.Errorf("invalid audit request %+v: %v", q, err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if page == nil {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			reply = map[string]any{"results": page(q)}
		case "PUT /indexes/jobs/drain-position":
			var p positionUpdate
			if err := json.NewDecoder(req.Body).Decode(&p); err != nil || p.From != start || save == nil {
				t.Errorf("unexpected checkpoint %+v: %v", p, err)
				w.WriteHeader(http.StatusConflict)
				return
			}
			reply = save(p)
		default:
			t.Errorf("unexpected request %s %s", req.Method, req.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if err := json.NewEncoder(w).Encode(reply); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(server.Close)
	return server.URL
}

func openRecovery(t *testing.T, pool *pgxpool.Pool, endpoint string) *drainRecovery {
	t.Helper()
	r, err := beginRecovery(t.Context(), pool, endpoint, "test", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.close)
	return r
}

func TestRecoveryCIReplayAndCommit(t *testing.T) {
	ctx, pool := t.Context(), testdb.Pool(t)
	job := seedJob(t, pool, "live", "Engineer", "acme", "fp-live", []string{}, nil)
	const gone int64 = 999999
	testdb.Exec(t, pool, "UPDATE searchdb_origin SET source='origin', high_water=2")
	testdb.Exec(t, pool, "INSERT INTO searchdb_acked(job_id,seq) VALUES ($1,1),($2,2)", job, gone)
	testdb.Exec(t, pool, "INSERT INTO search_delete_outbox(job_id,failed_at,attempts) VALUES ($1,now(),3)", gone)

	// A saved cursor must not skip the live row during guarded recovery.
	start := search.JobsPosition{Instance: "restored", After: job, Guarded: true}
	empty := func(q auditRequest) []auditSearchDBDocument {
		if (q.Offset != nil && *q.Offset != 0) || q.Limit != 256 {
			t.Errorf("unexpected audit %+v", q)
		}
		return []auditSearchDBDocument{}
	}
	pending := search.JobsPosition{Instance: start.Instance, Source: "origin", Seq: 2, Guarded: true}
	endpoint := recoveryServer(t, start, empty, func(p positionUpdate) search.JobsPosition {
		if p != (positionUpdate{From: start, Source: "origin", Seq: 2}) {
			t.Errorf("pending work must keep the guard: %+v", p)
		}
		return pending
	})
	r := openRecovery(t, pool, endpoint)
	if testdb.Count(t, pool, "SELECT count(*) FROM search_outbox WHERE job_id=$1", job) != 1 ||
		testdb.Count(t, pool, "SELECT count(*) FROM search_delete_outbox WHERE job_id=$1 AND failed_at IS NULL AND attempts=0", gone) != 1 {
		t.Fatal("replay did not restore the active job and rearm its failed removal")
	}
	if other, err := beginRecovery(ctx, pool, endpoint, "test", nil); err == nil {
		other.close()
		t.Fatal("second writer acquired the lock")
	} else if !strings.Contains(err.Error(), "another SearchDB drain") {
		t.Fatal(err)
	}
	if err := r.finish(ctx); err != nil {
		t.Fatal(err)
	}
	r.close()

	endpoint = recoveryServer(t, pending, func(q auditRequest) []auditSearchDBDocument {
		if q.IDs != nil && !slices.Equal(q.IDs, []int64{job}) {
			t.Errorf("unexpected IDs %v", q.IDs)
		}
		return []auditSearchDBDocument{}
	}, func(p positionUpdate) search.JobsPosition {
		if p != (positionUpdate{From: pending, Ready: true, Source: "origin", Seq: 4}) {
			t.Errorf("wrong committed position %+v", p)
		}
		return search.JobsPosition{Instance: start.Instance, Source: "origin", Seq: 4}
	})
	// The second run starts from the pending checkpoint and drains both queues.
	r = openRecovery(t, pool, endpoint)
	up, del := newDBStore(pool), newDeletionStore(pool)
	up.recovery, del.recovery = r, r
	entries, err := up.Claim(ctx, 10, 180)
	if err != nil || len(entries) != 1 || entries[0].JobID != job {
		t.Fatalf("index claims %+v: %v", entries, err)
	}
	rows, err := up.Jobs(ctx, []int64{job})
	if err != nil || len(rows) != 1 {
		t.Fatalf("read %d jobs: %v", len(rows), err)
	}
	entries[0].JobUpdatedAt = rows[0].UpdatedAt.Time
	if err := up.Complete(ctx, entries); err != nil {
		t.Fatal(err)
	}
	entries, err = del.Claim(ctx, 10, 180)
	if err != nil || len(entries) != 1 || entries[0].JobID != gone {
		t.Fatalf("removal claims %+v: %v", entries, err)
	}
	if err := del.Complete(ctx, entries); err != nil {
		t.Fatal(err)
	}
	if n := testdb.Count(t, pool, "SELECT count(*) FROM searchdb_acked WHERE (job_id=$1 AND seq=3) OR (job_id=$2 AND seq=4)", job, gone); n != 2 {
		t.Fatalf("got %d current revisions", n)
	}
	if err := r.finish(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestRecoveryCIAuditPreservesLeasesAndFailures(t *testing.T) {
	pool := testdb.Pool(t)
	job := seedJob(t, pool, "leased", "Engineer", "acme", "fp-leased", []string{}, nil)
	enqueue(t, pool, job)
	testdb.Exec(t, pool, "UPDATE search_outbox SET claimed_at=now(), attempts=1 WHERE job_id=$1", job)
	testdb.Exec(t, pool, "INSERT INTO search_delete_outbox(job_id,failed_at,attempts) VALUES (701,now(),3)")
	// The missing job and the orphan both need repair, but an audit must
	// preserve a live claim and never retry a dead letter on its own.
	start := search.JobsPosition{Instance: "restored", Guarded: true}
	endpoint := recoveryServer(t, start, func(q auditRequest) []auditSearchDBDocument {
		if q.IDs != nil {
			return []auditSearchDBDocument{}
		}
		return []auditSearchDBDocument{{ID: 701}}
	}, nil)
	r := openRecovery(t, pool, endpoint)
	if r.auditErr != nil || r.next != 0 {
		t.Fatalf("audit did not advance: %d, %v", r.next, r.auditErr)
	}
	if testdb.Count(t, pool, "SELECT count(*) FROM search_outbox WHERE job_id=$1 AND claimed_at IS NOT NULL AND attempts=1", job) != 1 ||
		testdb.Count(t, pool, "SELECT count(*) FROM search_delete_outbox WHERE job_id=701 AND failed_at IS NOT NULL AND attempts=3") != 1 {
		t.Fatal("audit reset a live lease or a failed removal")
	}
}

func TestRecoveryCIFailedAcknowledgementRollsBack(t *testing.T) {
	ctx, pool := t.Context(), testdb.Pool(t)
	start := search.JobsPosition{Instance: "restored"}
	endpoint := recoveryServer(t, start, func(auditRequest) []auditSearchDBDocument {
		return []auditSearchDBDocument{{ID: 701}}
	}, nil)
	r := openRecovery(t, pool, endpoint)
	del := newDeletionStore(pool)
	del.recovery = r
	entries, err := del.Claim(ctx, 10, 180)
	if err != nil || len(entries) != 1 || entries[0].JobID != 701 {
		t.Fatalf("orphan claims %+v: %v", entries, err)
	}
	// The outbox deletion runs first. Replacing the origin must roll it back.
	testdb.Exec(t, pool, "UPDATE searchdb_origin SET source='replaced'")
	err = del.Complete(ctx, entries)
	if err == nil || !strings.Contains(err.Error(), "history disappeared") {
		t.Fatalf("unexpected acknowledgement result %v", err)
	}
	if testdb.Count(t, pool, "SELECT count(*) FROM search_delete_outbox WHERE job_id=701") != 1 ||
		testdb.Count(t, pool, "SELECT count(*) FROM searchdb_acked") != 0 {
		t.Fatal("failed acknowledgement left a partial commit")
	}
	if !errors.Is(r.finish(ctx), err) {
		t.Fatal("checkpoint lost the acknowledgement failure")
	}
}

func TestRecoveryCIPreflight(t *testing.T) {
	pool := testdb.Pool(t)
	testdb.Exec(t, pool, "UPDATE searchdb_origin SET source='origin', high_water=1")
	endpoint := recoveryServer(t, search.JobsPosition{Instance: "a"}, nil, nil)
	if r, err := beginRecovery(t.Context(), pool, endpoint, "wrong-key", nil); err == nil {
		r.close()
		t.Fatal("accepted unauthenticated recovery")
	} else if !strings.Contains(err.Error(), "401") {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		start search.JobsPosition
		pause bool
		want  string
	}{
		{"missing generation", search.JobsPosition{}, false, "disagree"},
		{"other source", search.JobsPosition{Instance: "a", Source: "other"}, false, "disagree"},
		{"future position", search.JobsPosition{Instance: "a", Source: "origin", Seq: 2}, false, "disagree"},
		{"unknown history", search.JobsPosition{Instance: "a", Seq: 1}, false, "disagree"},
		{"incomplete history", search.JobsPosition{Instance: "a"}, false, "incomplete"},
		{"pause before replay", search.JobsPosition{Instance: "a"}, true, "paused"},
		{"pause before audit", search.JobsPosition{Instance: "a", Source: "origin", Seq: 1}, true, "paused"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			endpoint := recoveryServer(t, tc.start, nil, nil)
			r, err := beginRecovery(t.Context(), pool, endpoint, "test", func() bool { return tc.pause })
			if err == nil {
				r.close()
				t.Fatal("accepted invalid or paused recovery")
			}
			if !strings.Contains(err.Error(), tc.want) || (tc.pause && !errors.Is(err, errDrainPaused)) {
				t.Fatal(err)
			}
		})
	}
}

func TestRecoveryCIAuditFailureKeepsCursor(t *testing.T) {
	pool := testdb.Pool(t)
	testdb.Exec(t, pool, "UPDATE searchdb_origin SET source='origin'")
	start := search.JobsPosition{Instance: "a", Source: "origin", Guarded: true, After: 17, Offset: 4}
	endpoint := recoveryServer(t, start, nil, func(p positionUpdate) search.JobsPosition {
		if p != (positionUpdate{From: start, Source: "origin", After: 17, Offset: 4}) {
			t.Errorf("failed audit advanced or released the guard: %+v", p)
		}
		return start
	})
	r := openRecovery(t, pool, endpoint)
	if err := r.finish(t.Context()); err == nil || !strings.Contains(err.Error(), "503") {
		t.Fatalf("expected audit failure, got %v", err)
	}
	r.close()

	endpoint = recoveryServer(t, start, func(auditRequest) []auditSearchDBDocument {
		return []auditSearchDBDocument{}
	}, func(positionUpdate) search.JobsPosition {
		return search.JobsPosition{Instance: "replacement", Source: "origin"}
	})
	r = openRecovery(t, pool, endpoint)
	if err := r.finish(t.Context()); err == nil || !strings.Contains(err.Error(), "wrong SearchDB recovery receipt") {
		t.Fatalf("expected receipt rejection, got %v", err)
	}
}

func TestRecoveryCIAuditEmployerDeleted(t *testing.T) {
	ctx, pool := t.Context(), testdb.Pool(t)
	closed := seedJob(t, pool, "closed", "One", "acme", "fp-closed", []string{}, nil)
	visible := seedJob(t, pool, "visible", "Two", "acme", "fp-visible", []string{}, nil)
	for _, id := range []int64{closed, visible} {
		if _, err := db.New(pool).RemoveJob(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	const orphan = 3000
	endpoint := recoveryServer(t, search.JobsPosition{}, func(q auditRequest) []auditSearchDBDocument {
		if q.IDs == nil {
			return []auditSearchDBDocument{{ID: orphan, IsClosed: true}}
		}
		return []auditSearchDBDocument{{ID: closed, IsClosed: true}, {ID: visible}}
	}, nil)
	_, _, repair, err := auditSearchDB(ctx, pool, endpoint, "test", 0, 0, 10)
	if err != nil || !slices.Equal(repair, []int64{visible, orphan}) {
		t.Fatalf("expected only the visible removal and orphan, got %v: %v", repair, err)
	}
}

func TestRecoveryCIAuditPages(t *testing.T) {
	ctx, pool := t.Context(), testdb.Pool(t)
	a := seedJob(t, pool, "first", "One", "acme", "fp-first", []string{}, nil)
	b := seedJob(t, pool, "second", "Two", "acme", "fp-second", []string{}, nil)
	stale := auditSearchDBDocument{ID: a, IsClosed: true}
	orphan := auditSearchDBDocument{ID: 3000}
	endpoint := recoveryServer(t, search.JobsPosition{}, func(q auditRequest) []auditSearchDBDocument {
		if q.Limit != 2 {
			t.Errorf("unexpected limit %d", q.Limit)
		}
		if q.IDs != nil {
			if !slices.Equal(q.IDs, []int64{a, b}) {
				t.Errorf("unexpected IDs %v", q.IDs)
			}
			return []auditSearchDBDocument{stale}
		}
		switch *q.Offset {
		case 7:
			return []auditSearchDBDocument{orphan, stale}
		case 9:
			return []auditSearchDBDocument{}
		default:
			t.Errorf("unexpected offset %d", *q.Offset)
			return nil
		}
	}, nil)
	next, offset, repair, err := auditSearchDB(ctx, pool, endpoint, "test", 0, 7, 2)
	if err != nil || next != b || offset != 9 || !slices.Equal(repair, []int64{a, b, orphan.ID}) {
		t.Fatalf("first page %d/%d repairs %v: %v", next, offset, repair, err)
	}
	next, offset, repair, err = auditSearchDB(ctx, pool, endpoint, "test", next, offset, 2)
	if err != nil || next != 0 || offset != 0 || len(repair) != 0 {
		t.Fatalf("wrap %d/%d repairs %v: %v", next, offset, repair, err)
	}
	for _, tc := range []struct {
		name  string
		after int64
		limit int
		docs  []auditSearchDBDocument
		want  string
	}{
		{"invalid size", 0, 257, nil, "page size"},
		{"missing results", 0, 2, nil, "invalid SearchDB audit page"},
		{"oversized", 0, 1, []auditSearchDBDocument{stale, stale}, "invalid SearchDB audit page"},
		{"unexpected", 0, 2, []auditSearchDBDocument{orphan}, "unexpected audit ID"},
		{"duplicate", 0, 2, []auditSearchDBDocument{stale, stale}, "unexpected audit ID"},
		{"invalid reverse ID", b, 2, []auditSearchDBDocument{{ID: 0}}, "invalid audit ID"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			endpoint := recoveryServer(t, search.JobsPosition{}, func(auditRequest) []auditSearchDBDocument { return tc.docs }, nil)
			next, offset, repair, err := auditSearchDB(t.Context(), pool, endpoint, "test", tc.after, 1, tc.limit)
			if err == nil || !strings.Contains(err.Error(), tc.want) || next != 0 || offset != 0 || len(repair) != 0 {
				t.Fatalf("invalid page %d/%d repairs %v: %v", next, offset, repair, err)
			}
		})
	}
}

func TestRecoveryCIGuardedSecondPage(t *testing.T) {
	pool := testdb.Pool(t)
	start := search.JobsPosition{Instance: "restored", Guarded: true, After: 9, Offset: 17}
	endpoint := recoveryServer(t, start, func(q auditRequest) []auditSearchDBDocument {
		switch *q.Offset {
		case 0:
			rows := make([]auditSearchDBDocument, 256)
			for i := range rows {
				rows[i].ID = int64(i + 1)
			}
			return rows
		case 256:
			return []auditSearchDBDocument{{ID: 9999}}
		}
		t.Errorf("unexpected offset %d", *q.Offset)
		return nil
	}, func(p positionUpdate) search.JobsPosition {
		if p.Ready || p.Offset != 0 || p.After != 0 {
			t.Errorf("unrepaired generation released: %+v", p)
		}
		return search.JobsPosition{Instance: start.Instance, Source: p.Source, Guarded: true}
	})
	r := openRecovery(t, pool, endpoint)
	if err := r.finish(t.Context()); err != nil {
		t.Fatal(err)
	}
	if testdb.Count(t, pool, "SELECT count(*) FROM search_delete_outbox WHERE job_id=9999") != 1 {
		t.Fatal("orphan on the second page was skipped")
	}
}

func TestRecoveryCIMirrorFailureKeepsGuard(t *testing.T) {
	pool := testdb.Pool(t)
	start := search.JobsPosition{Instance: "restored", Guarded: true}
	endpoint := recoveryServer(t, start, func(auditRequest) []auditSearchDBDocument {
		return []auditSearchDBDocument{}
	}, func(p positionUpdate) search.JobsPosition {
		if p.Ready {
			t.Error("a missing mirror receipt must keep the guard even when the queues are empty")
		}
		return search.JobsPosition{Instance: start.Instance, Source: p.Source, Guarded: true}
	})
	r := openRecovery(t, pool, endpoint)
	r.rollback = &rollbackWrites{failed: true}
	if err := r.finish(t.Context()); err != nil {
		t.Fatal(err)
	}
}
