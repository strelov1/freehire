//go:build integration

package main

import (
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/pgerr"
	"github.com/strelov1/freehire/internal/platform/testdb"
	"github.com/strelov1/freehire/internal/search/search"
	"github.com/strelov1/freehire/internal/search/searchdrain"
)

// loaded is a restarted index that applied the log through seq.
func loaded(seq int64) search.JobsPosition {
	return search.JobsPosition{Instance: "restored", Source: "origin", Seq: seq, Guarded: true}
}

// acknowledged writes a log holding ids at positions 1, 2 and so on.
func acknowledged(t *testing.T, pool *pgxpool.Pool, ids ...int64) {
	t.Helper()
	testdb.Exec(t, pool, "UPDATE searchdb_origin SET source='origin', high_water=$1", len(ids))
	for i, id := range ids {
		testdb.Exec(t, pool, "INSERT INTO searchdb_acked(job_id,seq) VALUES ($1,$2)", id, i+1)
	}
}

func liveJob(t *testing.T, pool *pgxpool.Pool, slug string) int64 {
	t.Helper()
	return seedJob(t, pool, slug, "Engineer", "acme", "fp-"+slug, []string{}, nil)
}

func replayOptions() searchdrain.RunOptions {
	return searchdrain.RunOptions{BatchSize: 2, LeaseSeconds: 180, MaxAttempts: 3, CallTimeout: 10 * time.Second}
}

func startRecovery(t *testing.T, pool *pgxpool.Pool, engine *fakeSearchDB, opt searchdrain.RunOptions) (*drainRecovery, error) {
	t.Helper()
	r, err := beginRecovery(t.Context(), pool, engine.url, "test", search.NewClient(engine.url, "test"), -1, opt)
	if err == nil {
		t.Cleanup(r.close)
	}
	return r, err
}

func openRecovery(t *testing.T, pool *pgxpool.Pool, engine *fakeSearchDB) *drainRecovery {
	t.Helper()
	r, err := startRecovery(t, pool, engine, replayOptions())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// runDrain runs the whole command against the fake engine.
func runDrain(t *testing.T, pool *pgxpool.Pool, engine *fakeSearchDB, args ...string) int {
	t.Helper()
	return drainCommand(t, pool, engine.url, "test", args...)
}

func drainCommand(t *testing.T, pool *pgxpool.Pool, endpoint, key string, args ...string) int {
	t.Helper()
	t.Setenv("DATABASE_URL", pool.Config().ConnString())
	t.Setenv("MEILI_URL", endpoint)
	t.Setenv("MEILI_MASTER_KEY", key)
	t.Setenv("FREEHIRE_IGNORE_PAUSE", "1")
	previousFlags, previousArgs := flag.CommandLine, os.Args
	flag.CommandLine = flag.NewFlagSet("search-drain", flag.ContinueOnError)
	os.Args = append([]string{"search-drain"}, args...)
	defer func() { flag.CommandLine, os.Args = previousFlags, previousArgs }()
	return run()
}

func setFor[T any](t *testing.T, target *T, value T) {
	t.Helper()
	previous := *target
	*target = value
	t.Cleanup(func() { *target = previous })
}

func queued(t *testing.T, pool *pgxpool.Pool, table string, id int64) bool {
	t.Helper()
	return testdb.Count(t, pool, "SELECT count(*) FROM "+table+" WHERE job_id=$1", id) == 1
}

func queueSizes(t *testing.T, pool *pgxpool.Pool) (upserts, removals int) {
	t.Helper()
	return testdb.Count(t, pool, "SELECT count(*) FROM search_outbox"), testdb.Count(t, pool, "SELECT count(*) FROM search_delete_outbox")
}

func TestRecoveryCIRestartOpensBeforeQueueWork(t *testing.T) {
	pool := testdb.Pool(t)
	done, waiting, leased := liveJob(t, pool, "done"), liveJob(t, pool, "waiting"), liveJob(t, pool, "leased")
	acknowledged(t, pool, done)
	enqueue(t, pool, waiting)
	enqueue(t, pool, leased)
	testdb.Exec(t, pool, "UPDATE search_outbox SET claimed_at=now() WHERE job_id=$1", leased)
	testdb.Exec(t, pool, "INSERT INTO search_delete_outbox(job_id,failed_at,attempts) VALUES (999999,now(),3)")

	engine := newFakeSearchDB(t, loaded(1))
	saved := false
	engine.onCall = func(call string) {
		if call != "save" || saved {
			return
		}
		saved = true
		if !slices.Equal(engine.calls, []string{"rebuilt read", "read", "save"}) {
			t.Errorf("work before reads opened: %v", engine.calls)
		}
		if n := testdb.Count(t, pool, "SELECT count(*) FROM search_outbox WHERE claimed_at IS NOT NULL"); n != 1 {
			t.Errorf("claimed before reads opened: %d", n)
		}
	}
	if code := runDrain(t, pool, engine); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if first := (search.JobsCheckpoint{From: loaded(1), Source: "origin", Seq: 1, Ready: true}); len(engine.saves) == 0 || engine.saves[0] != first {
		t.Fatalf("first save %+v", engine.saves)
	}
	if engine.position.Guarded || !slices.Contains(engine.indexed, waiting) || !queued(t, pool, "search_delete_outbox", 999999) {
		t.Fatalf("position %+v indexed %v", engine.position, engine.indexed)
	}
}

func TestRecoveryCINeverLoaded(t *testing.T) {
	pool := testdb.Pool(t)
	a, b, c, waiting := liveJob(t, pool, "a"), liveJob(t, pool, "b"), liveJob(t, pool, "c"), liveJob(t, pool, "waiting")
	acknowledged(t, pool, a, b, c)
	enqueue(t, pool, waiting)
	fresh := search.JobsPosition{Instance: "fresh", Guarded: true}
	engine := newFakeSearchDB(t, fresh)
	engine.audit = inSync(t, pool)
	refused := func(args ...string) {
		t.Helper()
		before := len(engine.saves)
		code := runDrain(t, pool, engine, args...)
		if claimed := testdb.Count(t, pool, "SELECT count(*) FROM search_outbox WHERE claimed_at IS NOT NULL"); code != 1 ||
			len(engine.saves) != before || claimed != 0 {
			t.Fatalf("%v: exit %d, saves %d, claimed %d", args, code, len(engine.saves)-before, claimed)
		}
	}
	refused()
	refused("-loaded-at=4")
	refused("-loaded-at=-2")
	t.Setenv("FREEHIRE_SEARCHDB", "0")
	refused("-loaded-at=2")
	t.Setenv("FREEHIRE_SEARCHDB", "1")

	if code := runDrain(t, pool, engine, "-loaded-at=2"); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if first := (search.JobsCheckpoint{From: fresh, Source: "origin", Seq: 3, Ready: true}); engine.saves[0] != first ||
		!slices.Equal(engine.indexed, []int64{c, waiting}) {
		t.Fatalf("saves %+v indexed %v", engine.saves, engine.indexed)
	}
	enqueue(t, pool, waiting)
	refused("-loaded-at=0")

	// A load with nothing acknowledged since still records where it stands.
	engine.position = fresh
	engine.saves = nil
	if code := runDrain(t, pool, engine, "-loaded-at=4"); code != 0 || len(engine.saves) == 0 || engine.position.Source != "origin" {
		t.Fatalf("exit %d saves %+v", code, engine.saves)
	}
}

func TestRecoveryCIPositionSavedDuringRun(t *testing.T) {
	ctx, pool := t.Context(), testdb.Pool(t)
	setFor(t, &positionSaveInterval, 0)
	job := liveJob(t, pool, "live")
	acknowledged(t, pool)
	engine := newFakeSearchDB(t, loaded(0))
	r := openRecovery(t, pool, engine)
	up := newDBStore(pool)
	up.recovery = r
	complete := func() {
		t.Helper()
		enqueue(t, pool, job)
		entries, err := up.Claim(ctx, 10, 180)
		if err != nil || len(entries) != 1 {
			t.Fatalf("claims %+v: %v", entries, err)
		}
		rows, err := up.Jobs(ctx, []int64{job})
		if err != nil {
			t.Fatal(err)
		}
		entries[0].JobUpdatedAt = rows[0].UpdatedAt.Time
		if err := up.Complete(ctx, entries); err != nil {
			t.Fatal(err)
		}
	}
	complete()
	if engine.position.Seq != 1 || engine.position.Guarded {
		t.Fatalf("position %+v", engine.position)
	}
	// A save in the middle of a run that fails is not the run's failure.
	engine.refuse = func(call string, _ []int64) int {
		if call == "save" {
			return http.StatusInternalServerError
		}
		return 0
	}
	complete()
	if engine.position.Seq != 1 || r.finish(ctx) == nil {
		t.Fatal("the last save decides the run")
	}
	engine.refuse = nil
	if err := r.finish(ctx); err != nil || engine.position.Seq != 2 {
		t.Fatalf("position %+v: %v", engine.position, err)
	}
	// A save whose reply is lost has moved the position all the same.
	engine.lose = "save"
	complete()
	engine.lose = ""
	complete()
	if engine.position.Seq != 4 {
		t.Fatalf("position %+v", engine.position)
	}
	// A replaced engine is never marked current.
	engine.position.Instance = "replacement"
	if err := r.finish(ctx); err == nil || !strings.Contains(err.Error(), "409") {
		t.Fatalf("expected a refused save, got %v", err)
	}
}

func TestRecoveryCIAuditPreservesLeasesAndFailures(t *testing.T) {
	pool := testdb.Pool(t)
	job := liveJob(t, pool, "leased")
	acknowledged(t, pool)
	enqueue(t, pool, job)
	testdb.Exec(t, pool, "UPDATE search_outbox SET claimed_at=now(), attempts=1 WHERE job_id=$1", job)
	testdb.Exec(t, pool, "INSERT INTO search_delete_outbox(job_id,failed_at,attempts) VALUES (701,now(),3)")
	// The missing job and the orphan both need repair, but an audit must
	// preserve a live claim and never retry a dead letter on its own.
	engine := newFakeSearchDB(t, loaded(0))
	engine.audit = func(q auditRequest) []auditSearchDBDocument {
		if q.IDs != nil {
			return []auditSearchDBDocument{}
		}
		return []auditSearchDBDocument{{ID: 701}}
	}
	r := openRecovery(t, pool, engine)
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
	setFor(t, &positionSaveInterval, 0)
	acknowledged(t, pool)
	engine := newFakeSearchDB(t, loaded(0))
	engine.audit = func(q auditRequest) []auditSearchDBDocument {
		if q.IDs != nil {
			return []auditSearchDBDocument{}
		}
		return []auditSearchDBDocument{{ID: 701}}
	}
	r := openRecovery(t, pool, engine)
	engine.audit = nil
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
	if !queued(t, pool, "search_delete_outbox", 701) || testdb.Count(t, pool, "SELECT count(*) FROM searchdb_acked") != 0 {
		t.Fatal("failed acknowledgement left a partial commit")
	}
	// Later successes still move the position, and the run still fails.
	testdb.Exec(t, pool, "UPDATE searchdb_origin SET source='origin'")
	if err2 := del.Complete(ctx, entries); err2 != nil || engine.position.Seq != 1 {
		t.Fatalf("position %+v: %v", engine.position, err2)
	}
	if !errors.Is(r.finish(ctx), err) {
		t.Fatal("the run lost the acknowledgement failure")
	}
	// Nor does it stop the run from noticing that the engine restarted.
	engine.position.Instance = "restarted"
	if err2 := del.Complete(ctx, entries); err2 != nil || !r.restarted {
		t.Fatalf("restart noticed %t: %v", r.restarted, err2)
	}
}

func TestRecoveryCIPreflight(t *testing.T) {
	pool := testdb.Pool(t)
	testdb.Exec(t, pool, "UPDATE searchdb_origin SET source='origin', high_water=1")
	engine := newFakeSearchDB(t, loaded(0))
	if _, err := beginRecovery(t.Context(), pool, engine.url, "wrong-key", nil, -1, replayOptions()); err == nil ||
		!strings.Contains(err.Error(), "401") {
		t.Fatalf("accepted unauthenticated recovery: %v", err)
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
		{"never loaded", search.JobsPosition{Instance: "a"}, false, "never loaded"},
		{"incomplete history", loaded(0), false, "incomplete"},
		{"pause before replay", loaded(0), true, "paused"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			engine := newFakeSearchDB(t, tc.start)
			opt := replayOptions()
			opt.Stop = func() bool { return tc.pause }
			_, err := startRecovery(t, pool, engine, opt)
			if err == nil || !strings.Contains(err.Error(), tc.want) || len(engine.saves) != 0 {
				t.Fatalf("saves %d: %v", len(engine.saves), err)
			}
		})
	}
	testdb.Exec(t, pool, "UPDATE searchdb_origin SET high_water=0")
	engine = newFakeSearchDB(t, loaded(0))
	openRecovery(t, pool, engine)
	if _, err := startRecovery(t, pool, engine, replayOptions()); err == nil || !strings.Contains(err.Error(), "another SearchDB drain") {
		t.Fatalf("second writer: %v", err)
	}
}

func TestRecoveryCIAuditBudget(t *testing.T) {
	pool := testdb.Pool(t)
	acknowledged(t, pool)
	engine := newFakeSearchDB(t, loaded(0))
	var offsets []int64
	engine.audit = func(q auditRequest) []auditSearchDBDocument {
		offsets = append(offsets, *q.Offset)
		if *q.Offset == 256 {
			return []auditSearchDBDocument{{ID: 9999}}
		}
		page := make([]auditSearchDBDocument, 256)
		for i := range page {
			page[i].ID = int64(i + 1)
		}
		return page
	}
	setFor(t, &auditBudget, 0)
	r := openRecovery(t, pool, engine)
	if err := r.finish(t.Context()); err != nil {
		t.Fatal(err)
	}
	r.close()
	if !slices.Equal(offsets, []int64{0}) || engine.position.Offset != 256 || queued(t, pool, "search_delete_outbox", 9999) {
		t.Fatalf("offsets %v position %+v", offsets, engine.position)
	}
	// With time to spare the walk goes on until it reaches the end.
	auditBudget, offsets = time.Minute, nil
	engine.position = loaded(0)
	r = openRecovery(t, pool, engine)
	if !slices.Equal(offsets, []int64{0, 256}) || r.offset != 0 || !queued(t, pool, "search_delete_outbox", 9999) {
		t.Fatalf("offsets %v offset %d", offsets, r.offset)
	}
}

func TestRecoveryCIAuditFailureKeepsReadsOpen(t *testing.T) {
	pool := testdb.Pool(t)
	job := liveJob(t, pool, "live")
	acknowledged(t, pool)
	enqueue(t, pool, job)
	start := loaded(0)
	start.After, start.Offset = 17, 4
	engine := newFakeSearchDB(t, start)
	engine.refuse = func(call string, _ []int64) int {
		if call == "audit" {
			return http.StatusServiceUnavailable
		}
		return 0
	}
	if code := runDrain(t, pool, engine); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if p := engine.position; p.Guarded || p.Seq != 1 || p.After != 17 || p.Offset != 4 || !slices.Equal(engine.indexed, []int64{job}) {
		t.Fatalf("position %+v indexed %v", p, engine.indexed)
	}
}

// Settings that rule the mirror out end the run before the engine is sent the key.
func TestRecoveryCIRefusesMirrorSettingsFirst(t *testing.T) {
	pool := testdb.Pool(t)
	engine := newFakeSearchDB(t, loaded(0))
	t.Setenv("FREEHIRE_SEARCHDB_ROLLBACK", "1")
	t.Setenv("MEILI_ROLLBACK_URL", engine.url)
	t.Setenv("MEILI_ROLLBACK_KEY", "backup")
	if code := runDrain(t, pool, engine); code != 1 || len(engine.calls) != 0 {
		t.Fatalf("exit %d after %v", code, engine.calls)
	}
}

func TestRecoveryCIMirrorFailureKeepsReadsOpen(t *testing.T) {
	pool := testdb.Pool(t)
	done, waiting := liveJob(t, pool, "done"), liveJob(t, pool, "waiting")
	acknowledged(t, pool, done)
	enqueue(t, pool, waiting)
	engine := newFakeSearchDB(t, loaded(0))
	var mirror pilotEngine
	t.Setenv("FACETD_ROLLBACK_URL", "")
	t.Setenv("FREEHIRE_SEARCHDB_ROLLBACK", "1")
	t.Setenv("MEILI_ROLLBACK_URL", mirror.serve(t, "backup", "refused"))
	t.Setenv("MEILI_ROLLBACK_KEY", "backup")
	if code := runDrain(t, pool, engine); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if engine.position.Guarded || !queued(t, pool, "search_outbox", waiting) {
		t.Fatalf("position %+v", engine.position)
	}
	// The mirror had the replayed job already: it only gets the queued one.
	mirror.mu.Lock()
	defer mirror.mu.Unlock()
	if len(mirror.bodies) != 1 || !strings.Contains(mirror.bodies[0], fmt.Sprintf(`"id":%d,`, waiting)) {
		t.Fatalf("mirror got %d writes", len(mirror.bodies))
	}
}

func TestRecoveryCIUnreachableMirrorKeepsReadsOpen(t *testing.T) {
	pool := testdb.Pool(t)
	done, waiting := liveJob(t, pool, "done"), liveJob(t, pool, "waiting")
	acknowledged(t, pool, done)
	enqueue(t, pool, waiting)
	engine := newFakeSearchDB(t, loaded(0))
	setFor(t, &auditBudget, 0)
	engine.audit = func(q auditRequest) []auditSearchDBDocument {
		if q.IDs != nil {
			return inSync(t, pool)(q)
		}
		page := make([]auditSearchDBDocument, auditPageSize)
		for i := range page {
			page[i].ID = int64(9000 + i)
		}
		return page
	}
	t.Setenv("FREEHIRE_SEARCHDB_ROLLBACK", "1")
	t.Setenv("MEILI_ROLLBACK_URL", "http://127.0.0.1:1")
	t.Setenv("MEILI_ROLLBACK_KEY", "backup")
	if code := runDrain(t, pool, engine); code != 1 {
		t.Fatalf("exit %d", code)
	}
	claimed := testdb.Count(t, pool, "SELECT count(*) FROM search_outbox WHERE claimed_at IS NOT NULL")
	if engine.position.Guarded || !slices.Equal(engine.indexed, []int64{done}) || claimed != 0 {
		t.Fatalf("position %+v indexed %v claimed %d", engine.position, engine.indexed, claimed)
	}
	// The next run goes on with the audit where this one stopped.
	if engine.position.Offset != auditPageSize {
		t.Fatalf("audit offset %d", engine.position.Offset)
	}
}

// An engine that restarts during a long run keeps reads closed until a run catches it up.
func TestRecoveryCIEngineRestartEndsTheRun(t *testing.T) {
	pool := testdb.Pool(t)
	setFor(t, &positionSaveInterval, 0)
	t.Setenv("SEARCH_DRAIN_BATCH_SIZE", "1")
	acknowledged(t, pool)
	for i := range 6 {
		enqueue(t, pool, liveJob(t, pool, fmt.Sprint("job-", i)))
	}
	engine := newFakeSearchDB(t, loaded(0))
	engine.audit = inSync(t, pool)
	engine.onCall = func(call string) {
		if call == "index" {
			engine.position.Instance, engine.position.Guarded = "restarted", true
			engine.onCall = nil
		}
	}
	if code := runDrain(t, pool, engine); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if left, _ := queueSizes(t, pool); left == 0 || !engine.position.Guarded {
		t.Fatalf("the run went on: %d left, position %+v", left, engine.position)
	}
	if code := runDrain(t, pool, engine); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if left, _ := queueSizes(t, pool); left != 0 || engine.position.Guarded || engine.position.Seq != 6 {
		t.Fatalf("%d left, position %+v", left, engine.position)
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
	engine := newFakeSearchDB(t, search.JobsPosition{})
	engine.audit = func(q auditRequest) []auditSearchDBDocument {
		if q.IDs == nil {
			return []auditSearchDBDocument{{ID: orphan, IsClosed: true}}
		}
		return []auditSearchDBDocument{{ID: closed, IsClosed: true}, {ID: visible}}
	}
	_, _, repair, err := auditSearchDB(ctx, pool, engine.url, "test", 0, 0, 10)
	if err != nil || !slices.Equal(repair, []int64{visible, orphan}) {
		t.Fatalf("expected only the visible removal and orphan, got %v: %v", repair, err)
	}
}

// Search withholds a posting without text, however long its markup is. The audit reads a long
// description only for a posting that search does not show, so a damaged one cannot fail it.
func TestRecoveryCIAuditDescriptions(t *testing.T) {
	pool := testdb.Pool(t)
	describe := func(slug, description string) int64 {
		id := liveJob(t, pool, slug)
		testdb.Exec(t, pool, "UPDATE jobs SET description="+description+" WHERE id=$1", id)
		return id
	}
	const random = "(SELECT string_agg(md5(id::text||n), ' ') FROM generate_series(1,400) n)"
	describe("bare", "'<p> </p>'")
	describe("markup", `repeat('<img src="a.png">', 200)`)
	short, long := describe("short", "'Build things.'"), describe("long", random)
	damaged, shownDamaged := describe("damaged", random), describe("shown", random)

	damageDescriptions(t, pool, damaged, shownDamaged)

	engine := newFakeSearchDB(t, search.JobsPosition{})
	engine.audit = func(q auditRequest) []auditSearchDBDocument {
		return slices.DeleteFunc(inSync(t, pool)(q), func(d auditSearchDBDocument) bool { return d.ID != shownDamaged })
	}
	_, _, repair, err := auditSearchDB(t.Context(), pool, engine.url, "test", 0, 0, 10)
	if err != nil || !slices.Equal(repair, []int64{short, long, damaged}) {
		t.Fatalf("queued %v, want the ones with text or an unreadable description that search lacks: %v", repair, err)
	}
}

func TestRecoveryCIAuditPages(t *testing.T) {
	ctx, pool := t.Context(), testdb.Pool(t)
	a := seedJob(t, pool, "first", "One", "acme", "fp-first", []string{}, nil)
	b := seedJob(t, pool, "second", "Two", "acme", "fp-second", []string{}, nil)
	stale := auditSearchDBDocument{ID: a, IsClosed: true}
	orphan := auditSearchDBDocument{ID: 3000}
	engine := newFakeSearchDB(t, search.JobsPosition{})
	engine.audit = func(q auditRequest) []auditSearchDBDocument {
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
	}
	next, offset, repair, err := auditSearchDB(ctx, pool, engine.url, "test", 0, 7, 2)
	if err != nil || next != b || offset != 9 || !slices.Equal(repair, []int64{a, b, orphan.ID}) {
		t.Fatalf("first page %d/%d repairs %v: %v", next, offset, repair, err)
	}
	next, offset, repair, err = auditSearchDB(ctx, pool, engine.url, "test", next, offset, 2)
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
			engine.audit = func(auditRequest) []auditSearchDBDocument { return tc.docs }
			next, offset, repair, err := auditSearchDB(t.Context(), pool, engine.url, "test", tc.after, 1, tc.limit)
			if err == nil || !strings.Contains(err.Error(), tc.want) || next != 0 || offset != 0 || len(repair) != 0 {
				t.Fatalf("invalid page %d/%d repairs %v: %v", next, offset, repair, err)
			}
		})
	}
}

func damageDescriptions(t *testing.T, pool *pgxpool.Pool, ids ...int64) {
	t.Helper()
	testdb.Exec(t, pool, "CREATE EXTENSION pg_surgery")
	for _, id := range ids {
		testdb.Exec(t, pool, `DO $$ DECLARE toast regclass; chunks tid[]; BEGIN
			SELECT reltoastrelid INTO toast FROM pg_class WHERE oid='jobs'::regclass;
			EXECUTE format('SELECT array_agg(c.ctid) FROM %s c, jobs j WHERE j.id=`+fmt.Sprint(id)+` AND c.chunk_id=pg_column_toast_chunk_id(j.description)', toast) INTO chunks;
			PERFORM heap_force_kill(toast, chunks); END $$`)
		if err := pool.QueryRow(t.Context(), "SELECT md5(description) FROM jobs WHERE id=$1", id).Scan(new(string)); !pgerr.IsDataCorrupted(err) {
			t.Fatalf("the description of %d is not damaged: %v", id, err)
		}
	}
}
