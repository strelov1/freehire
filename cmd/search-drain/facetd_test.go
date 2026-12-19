package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/strelov1/freehire/internal/platform/json"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/search/search"
	"github.com/strelov1/freehire/internal/search/searchdrain"
)

type fakeQueue struct {
	mu      sync.Mutex
	ids     []int64
	ctxErrs []error // ctx.Err() of each Enqueue call
	err     error
}

func (q *fakeQueue) Enqueue(ctx context.Context, ids []int64) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.ids = append(q.ids, ids...)
	q.ctxErrs = append(q.ctxErrs, ctx.Err())
	return q.err
}

// fakeFacetd records /write bodies and answers with a settable status.
func fakeFacetd(t *testing.T, status *int, delay time.Duration) (*search.FacetdClient, *[]map[string]json.RawMessage, func()) {
	t.Helper()
	var mu sync.Mutex
	var bodies []map[string]json.RawMessage
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/write" {
			var b map[string]json.RawMessage
			_ = json.NewDecoder(r.Body).Decode(&b)
			mu.Lock()
			bodies = append(bodies, b)
			mu.Unlock()
			time.Sleep(delay)
		}
		w.WriteHeader(*status)
		_, _ = w.Write([]byte(`{"generation":1}`))
	}))
	return search.NewFacetdClient(srv.URL, srv.Client()), &bodies, srv.Close
}

func TestMirrorSendsWaveAndQueuesNothing(t *testing.T) {
	status := 200
	c, bodies, stop := fakeFacetd(t, &status, 0)
	defer stop()
	q := &fakeQueue{}
	m := &facetdMirror{client: c, queue: q, timeout: time.Second}

	m.Apply(context.Background(), search.FacetdWrite{Upserts: []search.JobDocument{{ID: 1}}, Close: []int64{2}, Duplicate: []int64{3}, Delete: []int64{4}})

	if len(*bodies) != 1 || string((*bodies)[0]["close"]) != "[2]" || string((*bodies)[0]["duplicate"]) != "[3]" || string((*bodies)[0]["delete"]) != "[4]" {
		t.Fatalf("bodies %v", *bodies)
	}
	if len(q.ids) != 0 || m.failures.Load() != 0 {
		t.Fatalf("queued %v failures %d", q.ids, m.failures.Load())
	}
}

func TestMirrorQueuesIdsWhenFacetdFailsOrTimesOut(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		delay  time.Duration
	}{"not ready": {503, 0}, "server error": {500, 0}, "timeout": {200, 300 * time.Millisecond}} {
		t.Run(name, func(t *testing.T) {
			status := tc.status
			c, _, stop := fakeFacetd(t, &status, tc.delay)
			defer stop()
			q := &fakeQueue{}
			m := &facetdMirror{client: c, queue: q, timeout: 50 * time.Millisecond}

			start := time.Now()
			m.Apply(context.Background(), search.FacetdWrite{Upserts: []search.JobDocument{{ID: 1}}, Close: []int64{2}, Delete: []int64{4}})

			if time.Since(start) > 250*time.Millisecond {
				t.Fatalf("Apply took %s, must be bounded by the timeout", time.Since(start))
			}
			slices.Sort(q.ids)
			if !slices.Equal(q.ids, []int64{1, 2, 4}) || m.failures.Load() != 1 {
				t.Fatalf("queued %v failures %d", q.ids, m.failures.Load())
			}
		})
	}
}

// After facetd fails once, later waves of the run are queued without another call (and
// without another timeout); a rejected batch does not trip that.
func TestMirrorStopsCallingAfterFailure(t *testing.T) {
	status := 400
	c, bodies, stop := fakeFacetd(t, &status, 0)
	defer stop()
	q := &fakeQueue{}
	m := &facetdMirror{client: c, queue: q, timeout: time.Second}
	m.Apply(context.Background(), search.FacetdWrite{Delete: []int64{1}})
	status = 503
	m.Apply(context.Background(), search.FacetdWrite{Delete: []int64{2}})
	m.Apply(context.Background(), search.FacetdWrite{Delete: []int64{3}})
	if len(*bodies) != 2 {
		t.Fatalf("calls = %d, want 2 (the rejected one does not trip, the 503 does)", len(*bodies))
	}
	if !slices.Equal(q.ids, []int64{1, 2, 3}) {
		t.Fatalf("queued %v", q.ids)
	}
}

// A wave context whose deadline Meilisearch already spent must not fail a healthy facetd
// write, nor the fallback enqueue after a failed one.
func TestMirrorIgnoresSpentWaveDeadline(t *testing.T) {
	expired := func() (context.Context, context.CancelFunc) {
		return context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	}
	wave := search.FacetdWrite{Upserts: []search.JobDocument{{ID: 1}}, Close: []int64{2}}

	t.Run("write succeeds", func(t *testing.T) {
		status := 200
		c, bodies, stop := fakeFacetd(t, &status, 0)
		defer stop()
		q := &fakeQueue{}
		m := &facetdMirror{client: c, queue: q, timeout: time.Second}
		ctx, cancel := expired()
		defer cancel()

		m.Apply(ctx, wave)

		if len(*bodies) != 1 || len(q.ids) != 0 || m.failures.Load() != 0 {
			t.Fatalf("writes %d queued %v failures %d", len(*bodies), q.ids, m.failures.Load())
		}
	})

	t.Run("enqueue after a failed write", func(t *testing.T) {
		status := 500
		c, _, stop := fakeFacetd(t, &status, 0)
		defer stop()
		q := &fakeQueue{}
		m := &facetdMirror{client: c, queue: q, timeout: time.Second}
		ctx, cancel := expired()
		defer cancel()

		m.Apply(ctx, wave)

		slices.Sort(q.ids)
		if !slices.Equal(q.ids, []int64{1, 2}) {
			t.Fatalf("queued %v", q.ids)
		}
		if len(q.ctxErrs) == 0 {
			t.Fatal("enqueue was not called")
		}
		for _, err := range q.ctxErrs {
			if err != nil {
				t.Fatalf("enqueue ran on a spent context: %v", err)
			}
		}
	})
}

func TestMirrorUnsetMakesNoCalls(t *testing.T) {
	var m *facetdMirror // FACETD_URL unset
	m.Apply(context.Background(), search.FacetdWrite{Delete: []int64{1}})

	status := 200
	c, bodies, stop := fakeFacetd(t, &status, 0)
	defer stop()
	(&facetdMirror{client: c, queue: &fakeQueue{}, timeout: time.Second}).Apply(context.Background(), search.FacetdWrite{})
	if len(*bodies) != 0 {
		t.Fatalf("an empty wave made a call: %v", *bodies)
	}
}

func TestMirrorEnqueueFailureDoesNotPanicOrFail(t *testing.T) {
	status := 500
	c, _, stop := fakeFacetd(t, &status, 0)
	defer stop()
	m := &facetdMirror{client: c, queue: &fakeQueue{err: errors.New("db down")}, timeout: time.Second}
	m.Apply(context.Background(), search.FacetdWrite{Delete: []int64{1}})
}

func TestClassifyForFacetd(t *testing.T) {
	ts := pgtype.Timestamptz{Valid: true, Time: time.Now()}
	dup := pgtype.Int8{Valid: true, Int64: 99}
	jobs := []db.Job{
		{ID: 1, IsPrivate: true},
		{ID: 2, ClosedAt: ts},
		{ID: 3, ClosedAt: ts, DuplicateOf: dup},
		{ID: 4, DuplicateOf: dup},
		{ID: 5},
	}
	open, w := classifyForFacetd([]int64{1, 2, 3, 4, 5, 6}, jobs)

	if len(open) != 1 || open[0].ID != 5 {
		t.Fatalf("open %v", open)
	}
	check := func(name string, got, want []int64) {
		if !slices.Equal(got, want) {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}
	check("delete", w.Delete, []int64{1, 6}) // private and missing
	check("close", w.Close, []int64{2, 3})
	check("duplicate", w.Duplicate, []int64{3, 4})
}

type fakeRetryStore struct {
	queued      []searchdrain.Claimed
	jobs        []db.Job
	completed   []int64
	failed      []int64
	dead        []int64 // failed with maxAttempts 1: dead-lettered at once
	claims      int
	failCtxErrs []error // ctx.Err() of each Fail call
}

func (s *fakeRetryStore) Claim(_ context.Context, batch, _ int) ([]searchdrain.Claimed, error) {
	s.claims++
	n := min(batch, len(s.queued))
	out := s.queued[:n]
	s.queued = s.queued[n:]
	return out, nil
}
func (s *fakeRetryStore) Jobs(context.Context, []int64) ([]db.Job, error) { return s.jobs, nil }
func (s *fakeRetryStore) Complete(_ context.Context, ids []int64) error {
	s.completed = append(s.completed, ids...)
	return nil
}
func (s *fakeRetryStore) Fail(ctx context.Context, ids []int64, _ string, maxAttempts int) error {
	s.failCtxErrs = append(s.failCtxErrs, ctx.Err())
	s.failed = append(s.failed, ids...)
	if maxAttempts == 1 {
		s.dead = append(s.dead, ids...)
	}
	return nil
}
func (s *fakeRetryStore) Stats(context.Context) (int64, int64, error) { return 0, 0, nil }

type fakeTarget struct {
	ready   error
	write   error
	reject  int64  // a write carrying this job id answers ErrFacetdRejected
	onWrite func() // called on every write, before it answers
	writes  []search.FacetdWrite
}

func (f *fakeTarget) Ready(context.Context) error { return f.ready }
func (f *fakeTarget) Write(_ context.Context, w search.FacetdWrite) error {
	if f.onWrite != nil {
		f.onWrite()
	}
	if f.write != nil {
		return f.write
	}
	for _, d := range w.Upserts {
		if d.ID == f.reject {
			return search.ErrFacetdRejected
		}
	}
	f.writes = append(f.writes, w)
	return nil
}

func fakeBuild(_ context.Context, jobs []db.Job) ([]search.JobDocument, []int64, error) {
	var docs []search.JobDocument
	var withheld []int64
	for _, j := range jobs {
		if j.ID == 50 { // pretend job 50 is withheld
			withheld = append(withheld, j.ID)
			continue
		}
		docs = append(docs, search.JobDocument{ID: j.ID})
	}
	return docs, withheld, nil
}

func retryFixture() (*fakeRetryStore, *fakeTarget, facetdRetry) {
	st := &fakeRetryStore{
		queued: []searchdrain.Claimed{{OutboxID: 10, JobID: 5}, {OutboxID: 11, JobID: 6}, {OutboxID: 12, JobID: 50}},
		jobs:   []db.Job{{ID: 5}, {ID: 50}, {ID: 6, ClosedAt: pgtype.Timestamptz{Valid: true, Time: time.Now()}}},
	}
	tg := &fakeTarget{}
	return st, tg, facetdRetry{store: st, facetd: tg, build: fakeBuild, mirror: &facetdMirror{}}
}

func TestRetryPassSendsCurrentStateInOneWrite(t *testing.T) {
	st, tg, r := retryFixture()
	res := r.Run(context.Background(), searchdrain.RunOptions{BatchSize: 10, LeaseSeconds: 1, MaxAttempts: 3})

	if len(tg.writes) != 1 || res.Sent != 3 {
		t.Fatalf("writes %d sent %d", len(tg.writes), res.Sent)
	}
	w := tg.writes[0]
	if len(w.Upserts) != 1 || w.Upserts[0].ID != 5 || !slices.Equal(w.Close, []int64{6}) || !slices.Equal(w.Delete, []int64{50}) {
		t.Fatalf("write %+v", w)
	}
	if !slices.Equal(st.completed, []int64{10, 11, 12}) || len(st.failed) != 0 {
		t.Fatalf("completed %v failed %v", st.completed, st.failed)
	}
}

func TestRetryPassSkipsWhileFacetdNotReady(t *testing.T) {
	st, tg, r := retryFixture()
	tg.ready = search.ErrEngineNotReady
	r.Run(context.Background(), searchdrain.RunOptions{BatchSize: 10})
	if st.claims != 0 || len(tg.writes) != 0 {
		t.Fatalf("claimed %d, wrote %d while not ready", st.claims, len(tg.writes))
	}
}

func TestRetryPassFailsBatchAndStops(t *testing.T) {
	st, tg, r := retryFixture()
	tg.write = errors.New("boom")
	res := r.Run(context.Background(), searchdrain.RunOptions{BatchSize: 2, MaxAttempts: 3})
	if res.Failed != 2 || !slices.Equal(st.failed, []int64{10, 11}) || len(st.completed) != 0 || st.claims != 1 {
		t.Fatalf("res %+v failed %v completed %v claims %d", res, st.failed, st.completed, st.claims)
	}
	if r.mirror.failures.Load() != 1 {
		t.Fatalf("failures %d", r.mirror.failures.Load())
	}
}

// A rejected batch is split until the bad job stands alone; only it is dead-lettered.
func TestRetryPassIsolatesRejectedJob(t *testing.T) {
	st, tg, r := retryFixture()
	st.queued = append(st.queued, searchdrain.Claimed{OutboxID: 13, JobID: 7})
	st.jobs = append(st.jobs, db.Job{ID: 7})
	tg.reject = 5
	res := r.Run(context.Background(), searchdrain.RunOptions{BatchSize: 10, MaxAttempts: 3})
	if res.Sent != 3 || res.Failed != 1 {
		t.Fatalf("res %+v", res)
	}
	if !slices.Equal(st.dead, []int64{10}) || !slices.Equal(st.failed, []int64{10}) {
		t.Fatalf("dead %v failed %v", st.dead, st.failed)
	}
	slices.Sort(st.completed)
	if !slices.Equal(st.completed, []int64{11, 12, 13}) {
		t.Fatalf("completed %v", st.completed)
	}
}

// facetd failing after a rejection fails only the entries not yet settled: the dead letter
// stays dead and the sent ones stay completed.
func TestRetryPassFailureAfterRejectionKeepsDeadLetter(t *testing.T) {
	st, tg, r := retryFixture()
	st.queued = append(st.queued, searchdrain.Claimed{OutboxID: 13, JobID: 7})
	st.jobs = append(st.jobs, db.Job{ID: 7})
	tg.reject = 5
	calls := 0
	tg.onWrite = func() { // writes: all four, [10 11], [10], [11], then [12 13] fails
		if calls++; calls == 5 {
			tg.write = errors.New("boom")
		}
	}
	res := r.Run(context.Background(), searchdrain.RunOptions{BatchSize: 10, MaxAttempts: 3})
	if !slices.Equal(st.dead, []int64{10}) || !slices.Equal(st.failed, []int64{10, 12, 13}) || !slices.Equal(st.completed, []int64{11}) {
		t.Fatalf("dead %v failed %v completed %v", st.dead, st.failed, st.completed)
	}
	if res.Sent != 1 || res.Failed != 3 {
		t.Fatalf("res %+v", res)
	}
}

// A run cancelled mid-write spends no attempt: the lease brings the entries back.
func TestRetryPassCancelledRunDoesNotFail(t *testing.T) {
	st, tg, r := retryFixture()
	ctx, cancel := context.WithCancel(context.Background())
	tg.write = context.Canceled
	tg.onWrite = cancel
	r.Run(ctx, searchdrain.RunOptions{BatchSize: 10, MaxAttempts: 3})
	if len(st.failed) != 0 || len(st.completed) != 0 {
		t.Fatalf("failed %v completed %v, want the claim left to expire", st.failed, st.completed)
	}
}

func requireNilFailCtxErrs(t *testing.T, st *fakeRetryStore) {
	t.Helper()
	if len(st.failCtxErrs) == 0 {
		t.Fatal("Fail was not called")
	}
	for _, err := range st.failCtxErrs {
		if err != nil {
			t.Fatalf("Fail ran on the ended run's context: %v", err)
		}
	}
}

// A job facetd rejects is dead-lettered even when the run is cancelled meanwhile.
func TestRetryPassDeadLettersRejectedJobOnCancelledRun(t *testing.T) {
	st, tg, r := retryFixture()
	st.queued = st.queued[:1] // outbox 10, job 5
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tg.reject = 5
	tg.onWrite = cancel

	r.Run(ctx, searchdrain.RunOptions{BatchSize: 10, MaxAttempts: 3})

	if !slices.Equal(st.dead, []int64{10}) {
		t.Fatalf("dead %v, want [10]", st.dead)
	}
	requireNilFailCtxErrs(t, st)
}

// A failed send records the attempt and releases the lease even when the run is stopped
// between the failure and its bookkeeping. The only window there is the log call, so the
// log writer ends the run. It swaps the global log output, so this test must not be parallel.
func TestRetryPassRecordsFailureWhenRunEndsAfterSendFails(t *testing.T) {
	st, tg, r := retryFixture()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tg.write = errors.New("facetd down")
	prev := log.Writer()
	log.SetOutput(writerFunc(func(p []byte) (int, error) {
		if strings.Contains(string(p), " jobs failed: ") {
			cancel()
		}
		return len(p), nil
	}))
	t.Cleanup(func() { log.SetOutput(prev) })

	r.Run(ctx, searchdrain.RunOptions{BatchSize: 10, MaxAttempts: 3})

	if ctx.Err() == nil {
		t.Fatal("the run was not ended by the failure log")
	}
	if !slices.Equal(st.failed, []int64{10, 11, 12}) {
		t.Fatalf("failed %v, want [10 11 12]", st.failed)
	}
	requireNilFailCtxErrs(t, st)
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func TestRetryPassHonoursStopAndMaxPerRun(t *testing.T) {
	st, tg, r := retryFixture()
	r.Run(context.Background(), searchdrain.RunOptions{BatchSize: 10, Stop: func() bool { return true }})
	if st.claims != 0 {
		t.Fatalf("claimed while stopped")
	}
	r.Run(context.Background(), searchdrain.RunOptions{BatchSize: 1, MaxPerRun: 2})
	if len(tg.writes) != 2 || len(st.queued) != 1 {
		t.Fatalf("writes %d left %d", len(tg.writes), len(st.queued))
	}
}

func TestRenderFacetdMetrics(t *testing.T) {
	got := renderFacetdMetrics(7, 1, 2)
	for _, want := range []string{"freehire_facetd_outbox_depth 7\n", "freehire_facetd_outbox_dead_letters 1\n", "freehire_facetd_write_failures 2\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
}
