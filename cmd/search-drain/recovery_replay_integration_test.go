//go:build integration

package main

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/testdb"
)

func TestRecoveryCIReplaysGapByPages(t *testing.T) {
	pool := testdb.Pool(t)
	first, closed, second := liveJob(t, pool, "first"), liveJob(t, pool, "closed"), liveJob(t, pool, "second")
	duplicate := seedJob(t, pool, "duplicate", "Engineer", "acme", "fp-first", []string{}, &first)
	private := liveJob(t, pool, "private")
	testdb.Exec(t, pool, "UPDATE jobs SET closed_at=now() WHERE id=$1", closed)
	testdb.Exec(t, pool, "UPDATE jobs SET is_private=true WHERE id=$1", private)
	const gone int64 = 999999
	acknowledged(t, pool, first, closed, second, duplicate, private, gone)
	testdb.Exec(t, pool, "DELETE FROM search_outbox")
	testdb.Exec(t, pool, "DELETE FROM search_delete_outbox")

	engine := newFakeSearchDB(t, loaded(0))
	engine.onCall = func(call string) {
		if call != "audit" {
			return
		}
		if u, d := queueSizes(t, pool); u+d != 0 {
			t.Errorf("replay went through the queues: %d/%d", u, d)
		}
		if n := testdb.Count(t, pool, "SELECT count(*) FROM searchdb_acked WHERE seq<=6"); n != 6 {
			t.Errorf("replay changed the log: %d", n)
		}
		engine.onCall = nil
	}
	openRecovery(t, pool, engine)

	want := []string{"rebuilt read", "read", "mark", "index", "save", "mark duplicate", "index", "save", "delete", "save"}
	if len(engine.calls) < len(want) || !slices.Equal(engine.calls[:len(want)], want) {
		t.Fatalf("calls %v", engine.calls)
	}
	var seqs []int64
	var ready []bool
	for _, c := range engine.saves {
		seqs, ready = append(seqs, c.Seq), append(ready, c.Ready)
	}
	// The last save is for the cursors of the audit.
	if !slices.Equal(seqs, []int64{2, 4, 6, 6}) || !slices.Equal(ready, []bool{false, false, true, true}) || engine.position.Guarded {
		t.Fatalf("saved %v ready %v", seqs, ready)
	}
	slices.Sort(engine.removed)
	if !slices.Equal(engine.indexed, []int64{first, second}) || !slices.Equal(engine.closed, []int64{closed}) ||
		!slices.Equal(engine.duplicates, []int64{duplicate}) || !slices.Equal(engine.removed, []int64{private, gone}) {
		t.Fatalf("indexed %v closed %v duplicates %v removed %v", engine.indexed, engine.closed, engine.duplicates, engine.removed)
	}
}

func TestRecoveryCIInterruptedReplayResumes(t *testing.T) {
	pool := testdb.Pool(t)
	ids := []int64{liveJob(t, pool, "a"), liveJob(t, pool, "b"), liveJob(t, pool, "c"), liveJob(t, pool, "d")}
	acknowledged(t, pool, ids...)
	engine := newFakeSearchDB(t, loaded(0))
	opt := replayOptions()
	opt.Stop = func() bool { return len(engine.saves) > 0 }
	if _, err := startRecovery(t, pool, engine, opt); !errors.Is(err, errDrainPaused) {
		t.Fatalf("expected a pause, got %v", err)
	}
	if engine.position != loaded(2) || !slices.Equal(engine.indexed, ids[:2]) {
		t.Fatalf("position %+v indexed %v", engine.position, engine.indexed)
	}
	engine.indexed = nil
	openRecovery(t, pool, engine)
	if engine.position.Guarded || engine.position.Seq != 4 || !slices.Equal(engine.indexed, ids[2:]) {
		t.Fatalf("position %+v indexed %v", engine.position, engine.indexed)
	}
}

func TestRecoveryCIWritesDuringReplayDoNotHoldReads(t *testing.T) {
	pool := testdb.Pool(t)
	done, fresh := liveJob(t, pool, "done"), liveJob(t, pool, "fresh")
	acknowledged(t, pool, done)
	engine := newFakeSearchDB(t, loaded(0))
	engine.onCall = func(call string) {
		if call == "index" {
			enqueue(t, pool, fresh)
			testdb.Exec(t, pool, "INSERT INTO search_delete_outbox(job_id) VALUES (999999) ON CONFLICT DO NOTHING")
		}
	}
	r := openRecovery(t, pool, engine)
	if err := r.finish(t.Context()); err != nil {
		t.Fatal(err)
	}
	if engine.position.Guarded || !queued(t, pool, "search_outbox", fresh) || !queued(t, pool, "search_delete_outbox", 999999) {
		t.Fatalf("position %+v", engine.position)
	}
}

func TestRecoveryCIRejectedDocumentMovesToTheOutbox(t *testing.T) {
	pool := testdb.Pool(t)
	ids := make([]int64, 16)
	for i := range ids {
		ids[i] = liveJob(t, pool, fmt.Sprint("job-", i))
	}
	bad := ids[5]
	acknowledged(t, pool, ids...)
	engine := newFakeSearchDB(t, loaded(0))
	engine.audit = inSync(t, pool)
	engine.refuse = func(call string, ids []int64) int {
		if call == "index" && slices.Contains(ids, bad) {
			return http.StatusBadRequest
		}
		return 0
	}
	opt := replayOptions()
	opt.BatchSize = 16
	// A pause is honoured between the parts of a refused page too.
	opt.Stop = func() bool { return slices.Contains(engine.calls, "index") }
	if _, err := startRecovery(t, pool, engine, opt); !errors.Is(err, errDrainPaused) || engine.position != loaded(0) {
		t.Fatalf("expected a pause, got %v at %+v", err, engine.position)
	}
	opt.Stop, engine.calls = nil, nil
	if _, err := startRecovery(t, pool, engine, opt); err != nil {
		t.Fatal(err)
	}
	if u, d := queueSizes(t, pool); u != 1 || d != 0 || !queued(t, pool, "search_outbox", bad) {
		t.Fatalf("queues %d/%d", u, d)
	}
	if engine.position.Guarded || engine.position.Seq != int64(len(ids)) || slices.Contains(engine.indexed, bad) || len(engine.indexed) != len(ids)-1 {
		t.Fatalf("position %+v indexed %v", engine.position, engine.indexed)
	}
	// One bad job among 16 takes the page and two halves at each of four levels.
	pushes := 0
	for _, call := range engine.calls {
		if call == "index" {
			pushes++
		}
	}
	if pushes != 9 {
		t.Fatalf("%d pushes", pushes)
	}
}

// damage makes reading these jobs fail with sqlstate, as a corrupted row does.
func damage(t *testing.T, pool *pgxpool.Pool, sqlstate string, a, b int64) {
	t.Helper()
	testdb.Exec(t, pool, fmt.Sprintf(`CREATE FUNCTION readable(id bigint) RETURNS boolean LANGUAGE plpgsql AS $$
		BEGIN IF id IN (%d, %d) THEN RAISE EXCEPTION 'damaged' USING ERRCODE = '%s'; END IF; RETURN true; END $$`, a, b, sqlstate))
	testdb.Exec(t, pool, `CREATE OR REPLACE VIEW jobs_read AS
		SELECT * FROM jobs_read_all WHERE closed_reason <> 'employer_deleted' AND readable(id)`)
}

func TestRecoveryCIUnreadableRows(t *testing.T) {
	for _, tc := range []struct {
		name, sqlstate  string
		forms, isolated bool
	}{
		{"corrupted", "XX001", false, true},
		{"corrupted form", "XX001", true, true},
		{"other database error", "57014", false, false},
		{"other error reading forms", "57014", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pool := testdb.Pool(t)
			open, closed, good := liveJob(t, pool, "open"), liveJob(t, pool, "closed"), liveJob(t, pool, "good")
			testdb.Exec(t, pool, "UPDATE jobs SET closed_at=now() WHERE id=$1", closed)
			acknowledged(t, pool, open, closed, good)
			testdb.Exec(t, pool, "DELETE FROM search_delete_outbox")
			if tc.forms {
				damageForms(t, pool, tc.sqlstate, open)
			} else {
				damage(t, pool, tc.sqlstate, open, closed)
			}
			engine := newFakeSearchDB(t, loaded(0))
			engine.audit = inSync(t, pool)
			opt := replayOptions()
			opt.BatchSize = 10
			_, err := startRecovery(t, pool, engine, opt)
			u, d := queueSizes(t, pool)
			if !tc.isolated {
				if err == nil || engine.position != loaded(0) || u+d != 0 {
					t.Fatalf("err %v position %+v queues %d/%d", err, engine.position, u, d)
				}
				return
			}
			if err != nil || engine.position.Guarded || u != 1 || !queued(t, pool, "search_outbox", open) ||
				queued(t, pool, "search_delete_outbox", closed) == tc.forms {
				t.Fatalf("err %v position %+v queues %d/%d", err, engine.position, u, d)
			}
			// A page that fails after its removals sends them again with a half.
			if !slices.Equal(slices.Compact(engine.closed), []int64{closed}) || !slices.Equal(engine.indexed, []int64{good}) {
				t.Fatalf("closed %v indexed %v", engine.closed, engine.indexed)
			}
		})
	}
}

func TestRecoveryCIReplayFailureKeepsGuard(t *testing.T) {
	refuse := func(what string, status int) func(string, []int64) int {
		return func(call string, _ []int64) int {
			if call == what || what == "any write" && (call == "index" || call == "mark" || call == "delete") {
				return status
			}
			return 0
		}
	}
	for _, tc := range []struct {
		name    string
		refuse  func(string, []int64) int
		timeout time.Duration
	}{
		{"engine unavailable", refuse("any write", http.StatusServiceUnavailable), 10 * time.Second},
		{"removal refused", refuse("delete", http.StatusBadRequest), 10 * time.Second},
		{"marker refused", refuse("mark", http.StatusBadRequest), 10 * time.Second},
		{"call outlives its timeout", func(call string, _ []int64) int {
			if call == "index" {
				time.Sleep(time.Second)
			}
			return 0
		}, 200 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pool := testdb.Pool(t)
			live, closed := liveJob(t, pool, "live"), liveJob(t, pool, "closed")
			testdb.Exec(t, pool, "UPDATE jobs SET closed_at=now() WHERE id=$1", closed)
			acknowledged(t, pool, live, closed, 999999)
			testdb.Exec(t, pool, "DELETE FROM search_delete_outbox")
			engine := newFakeSearchDB(t, loaded(0))
			engine.refuse = tc.refuse
			opt := replayOptions()
			opt.BatchSize, opt.CallTimeout = 10, tc.timeout
			if _, err := startRecovery(t, pool, engine, opt); err == nil {
				t.Fatal("recovered past a failed write")
			}
			if u, d := queueSizes(t, pool); u+d != 0 || engine.position != loaded(0) || len(engine.saves) != 0 {
				t.Fatalf("queues %d/%d position %+v", u, d, engine.position)
			}
		})
	}
}
