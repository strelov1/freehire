package enrich

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/strelov1/freehire/internal/platform/json"

	"github.com/strelov1/freehire/internal/platform/llm"
	"github.com/strelov1/freehire/internal/platform/outbox"
)

// --- fakes ------------------------------------------------------------------

// funcProvider is shared by a wave's workers, so the call count is mutex-guarded.
type funcProvider struct {
	fn func(JobInput) (Enrichment, error)

	mu    sync.Mutex
	calls int
}

func (p *funcProvider) Enrich(_ context.Context, j JobInput) (Enrichment, error) {
	p.mu.Lock()
	p.calls++
	p.mu.Unlock()
	return p.fn(j)
}

// callCount reads the tally after Run has joined all workers (race-free).
func (p *funcProvider) callCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}

// fakeStore's Complete/Fail are called from concurrent workers, so the result
// slices are mutex-guarded.
type fakeStore struct {
	claims   [][]Claimed
	claimIdx int
	jobs     map[int64]JobInput
	jobErr   map[int64]error
	deadFor  map[int64]bool
	// completeErr fails the write-back for an outbox id.
	completeErr map[int64]error

	// enqueueN is what Enqueue reports adding; when enqueueBlock is set, Enqueue returns
	// only once it is closed.
	enqueueN     int64
	enqueueBlock chan struct{}
	// reapN is what Reap reports deleting; when reapBlock is set, Reap returns only once it
	// is closed.
	reapN     int64
	reapBlock chan struct{}

	mu        sync.Mutex
	reapCalls int
	enqueued  bool
	completed []int64
	failed    []int64
	failMax   []int
	// reapedFirst records whether Reap had run when Enqueue started.
	reapedFirst bool
}

func (s *fakeStore) Enqueue(_ context.Context, _ int) (int64, error) {
	s.enqueued = true
	s.reapedFirst = s.reapCalls > 0
	if s.enqueueBlock != nil {
		<-s.enqueueBlock
	}
	return s.enqueueN, nil
}

func (s *fakeStore) Claim(_ context.Context, _, _ int) ([]Claimed, error) {
	if s.claimIdx >= len(s.claims) {
		return nil, nil
	}
	c := s.claims[s.claimIdx]
	s.claimIdx++
	return c, nil
}

func (s *fakeStore) Job(_ context.Context, id int64) (JobInput, error) {
	return s.jobs[id], s.jobErr[id]
}

func (s *fakeStore) Complete(_ context.Context, entry Claimed, _ json.RawMessage) error {
	if err := s.completeErr[entry.OutboxID]; err != nil {
		return err
	}
	s.mu.Lock()
	s.completed = append(s.completed, entry.OutboxID)
	s.mu.Unlock()
	return nil
}

// Reap records the call so a test can assert the runner reaps before it enqueues.
func (s *fakeStore) Reap(context.Context, int) (int64, error) {
	s.reapCalls++
	if s.reapBlock != nil {
		<-s.reapBlock
	}
	return s.reapN, nil
}

func (s *fakeStore) Fail(_ context.Context, outboxID int64, _ string, policy outbox.FailurePolicy) (bool, error) {
	s.mu.Lock()
	s.failed = append(s.failed, outboxID)
	s.failMax = append(s.failMax, policy.MaxAttempts)
	s.mu.Unlock()
	// MaxAttempts == 1 forces immediate dead-letter (the corrupted-row path), and only
	// when the posting is at fault — the attempt ceiling does not apply otherwise.
	return s.deadFor[outboxID] || (policy.AtFault && policy.MaxAttempts == 1), nil
}

func opts() RunOptions {
	return RunOptions{TargetVersion: Version, Concurrency: 4, LeaseSeconds: 300, MaxAttempts: 3, UpstreamGraceDays: 14}
}

// --- tests ------------------------------------------------------------------

// A job whose row read faults with data corruption (XX001) must be dead-lettered
// immediately — not retried across cron runs — and the LLM must never be called
// for an unreadable job.
func TestRun_corruptedJobDeadLettersImmediately(t *testing.T) {
	store := &fakeStore{
		claims: [][]Claimed{{{OutboxID: 7, JobID: 100, TargetVersion: Version}}},
		jobErr: map[int64]error{100: &pgconn.PgError{Code: "XX001"}},
	}
	prov := &funcProvider{fn: func(JobInput) (Enrichment, error) {
		return Enrichment{Seniority: "senior", WorkMode: "remote"}, nil
	}}

	stats, err := Runner{Provider: prov, Store: store, wait: noWait}.Run(context.Background(), opts())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if prov.callCount() != 0 {
		t.Errorf("provider called %d times for a corrupted job, want 0", prov.callCount())
	}
	if len(store.failMax) != 1 || store.failMax[0] != 1 {
		t.Errorf("Fail maxAttempts = %v, want [1] (immediate dead-letter)", store.failMax)
	}
	if stats.DeadLettered != 1 {
		t.Errorf("DeadLettered = %d, want 1", stats.DeadLettered)
	}
}

func TestRun_validIsWrittenAndDequeued(t *testing.T) {
	store := &fakeStore{
		claims: [][]Claimed{{{OutboxID: 1, JobID: 100, TargetVersion: Version}}},
		jobs:   map[int64]JobInput{100: {Title: "Go dev"}},
	}
	prov := &funcProvider{fn: func(JobInput) (Enrichment, error) {
		return Enrichment{Seniority: "senior", WorkMode: "remote"}, nil
	}}

	stats, err := Runner{Provider: prov, Store: store, wait: noWait}.Run(context.Background(), opts())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !store.enqueued {
		t.Error("expected Enqueue to be called")
	}
	if len(store.completed) != 1 || store.completed[0] != 1 {
		t.Errorf("completed = %v, want [1]", store.completed)
	}
	if len(store.failed) != 0 {
		t.Errorf("failed = %v, want none", store.failed)
	}
	if stats != (Stats{Enriched: 1}) {
		t.Errorf("stats = %+v, want {Enriched:1}", stats)
	}
}

func TestRun_outOfVocabEnumIsSanitizedAndWritten(t *testing.T) {
	store := &fakeStore{
		claims: [][]Claimed{{{OutboxID: 7, JobID: 100, TargetVersion: Version}}},
		jobs:   map[int64]JobInput{100: {Title: "x"}},
	}
	prov := &funcProvider{fn: func(JobInput) (Enrichment, error) {
		// "sr" is not a vocabulary value; "frontend" is. The stray value must be
		// dropped and the rest of the payload written — not dead-lettered.
		return Enrichment{Seniority: "sr", Category: "frontend"}, nil
	}}

	stats, err := Runner{Provider: prov, Store: store, wait: noWait}.Run(context.Background(), opts())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(store.completed) != 1 || store.completed[0] != 7 {
		t.Errorf("completed = %v, want [7] (sanitized payload written)", store.completed)
	}
	if len(store.failed) != 0 {
		t.Errorf("failed = %v, want none", store.failed)
	}
	if prov.callCount() != 1 {
		t.Errorf("provider called %d times, want 1 (sanitize fixes it, no retry)", prov.callCount())
	}
	if stats.Enriched != 1 || stats.Failed != 0 {
		t.Errorf("stats = %+v, want Enriched:1", stats)
	}
}

func TestRun_providerErrorIsFailed(t *testing.T) {
	store := &fakeStore{
		claims: [][]Claimed{{{OutboxID: 3, JobID: 100, TargetVersion: Version}}},
		jobs:   map[int64]JobInput{100: {}},
	}
	prov := &funcProvider{fn: func(JobInput) (Enrichment, error) {
		return Enrichment{}, errors.New("llm down")
	}}

	stats, _ := Runner{Provider: prov, Store: store, wait: noWait}.Run(context.Background(), opts())
	if len(store.completed) != 0 || len(store.failed) != 1 {
		t.Errorf("completed=%v failed=%v, want failed only", store.completed, store.failed)
	}
	if stats.Failed != 1 {
		t.Errorf("stats = %+v, want Failed:1", stats)
	}
}

func TestRun_transportErrorIsRetried(t *testing.T) {
	store := &fakeStore{
		claims: [][]Claimed{{{OutboxID: 8, JobID: 100, TargetVersion: Version}}},
		jobs:   map[int64]JobInput{100: {Title: "x"}},
	}
	prov := &funcProvider{fn: func(JobInput) (Enrichment, error) {
		return Enrichment{}, errors.New("gateway timeout")
	}}

	stats, _ := Runner{Provider: prov, Store: store, wait: noWait}.Run(context.Background(), opts())
	if prov.callCount() != 2 {
		t.Errorf("provider called %d times, want 2 (a transport error is retried once)", prov.callCount())
	}
	if stats.Failed != 1 {
		t.Errorf("stats = %+v, want Failed:1", stats)
	}
}

func TestRun_unparseableResponseIsNotRetried(t *testing.T) {
	store := &fakeStore{
		claims: [][]Claimed{{{OutboxID: 4, JobID: 100, TargetVersion: Version}}},
		jobs:   map[int64]JobInput{100: {Title: "x"}},
	}
	prov := &funcProvider{fn: func(JobInput) (Enrichment, error) {
		// A non-JSON model response is deterministic for the prompt: an in-process
		// retry would re-send the identical call. The next cron run re-attempts it.
		return Enrichment{}, fmt.Errorf("%w: trailing garbage", errUnparseableResponse)
	}}

	stats, _ := Runner{Provider: prov, Store: store, wait: noWait}.Run(context.Background(), opts())
	if prov.callCount() != 1 {
		t.Errorf("provider called %d times, want 1 (an unparseable response must not be retried in-process)", prov.callCount())
	}
	if len(store.failed) != 1 || stats.Failed != 1 {
		t.Errorf("failed=%v stats=%+v, want one failure", store.failed, stats)
	}
}

func TestRun_contentRefusalIsNotRetried(t *testing.T) {
	store := &fakeStore{
		claims: [][]Claimed{{{OutboxID: 5, JobID: 100, TargetVersion: Version}}},
		jobs:   map[int64]JobInput{100: {Title: "x"}},
	}
	prov := &funcProvider{fn: func(JobInput) (Enrichment, error) {
		// The provider's filter judges the prompt, so the identical re-call is refused too.
		return Enrichment{}, fmt.Errorf("llm: generate: %w", llm.ErrContentRefused)
	}}

	stats, _ := Runner{Provider: prov, Store: store, wait: noWait}.Run(context.Background(), opts())
	if prov.callCount() != 1 {
		t.Errorf("provider called %d times, want 1 (a content refusal must not be retried in-process)", prov.callCount())
	}
	if len(store.failed) != 1 || stats.Failed != 1 {
		t.Errorf("failed=%v stats=%+v, want one failure", store.failed, stats)
	}
}

func TestRun_deadLetterCounted(t *testing.T) {
	store := &fakeStore{
		claims:  [][]Claimed{{{OutboxID: 9, JobID: 100, TargetVersion: Version}}},
		jobs:    map[int64]JobInput{100: {}},
		deadFor: map[int64]bool{9: true},
	}
	prov := &funcProvider{fn: func(JobInput) (Enrichment, error) {
		return Enrichment{}, errors.New("boom")
	}}

	stats, _ := Runner{Provider: prov, Store: store, wait: noWait}.Run(context.Background(), opts())
	if stats.DeadLettered != 1 || stats.Failed != 0 {
		t.Errorf("stats = %+v, want DeadLettered:1", stats)
	}
}

func TestRun_oneFailureDoesNotAbortBatch(t *testing.T) {
	store := &fakeStore{
		claims: [][]Claimed{{
			{OutboxID: 1, JobID: 1, TargetVersion: Version},
			{OutboxID: 2, JobID: 2, TargetVersion: Version},
		}},
		jobs: map[int64]JobInput{1: {Title: "bad"}, 2: {Title: "good"}},
	}
	prov := &funcProvider{fn: func(j JobInput) (Enrichment, error) {
		if j.Title == "bad" {
			return Enrichment{}, errors.New("llm down")
		}
		return Enrichment{Seniority: "junior"}, nil
	}}

	stats, err := Runner{Provider: prov, Store: store, wait: noWait}.Run(context.Background(), opts())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(store.completed) != 1 || store.completed[0] != 2 {
		t.Errorf("completed = %v, want [2]", store.completed)
	}
	if len(store.failed) != 1 || store.failed[0] != 1 {
		t.Errorf("failed = %v, want [1]", store.failed)
	}
	if stats.Enriched != 1 || stats.Failed != 1 {
		t.Errorf("stats = %+v, want Enriched:1 Failed:1", stats)
	}
}

// Wave-level parallelism (multiple claimed entries processed concurrently) is now
// internal/platform/outbox's responsibility, covered generically by
// TestRunPool_RunsUpToConcurrencyItemsInParallel — no need to re-prove it here with a
// real Provider fake.

func TestRun_jobFetchErrorIsFailed(t *testing.T) {
	store := &fakeStore{
		claims: [][]Claimed{{{OutboxID: 5, JobID: 100, TargetVersion: Version}}},
		jobErr: map[int64]error{100: errors.New("gone")},
	}
	prov := &funcProvider{fn: func(JobInput) (Enrichment, error) {
		t.Fatal("provider should not be called when the job fetch fails")
		return Enrichment{}, nil
	}}

	stats, _ := Runner{Provider: prov, Store: store, wait: noWait}.Run(context.Background(), opts())
	if len(store.failed) != 1 || stats.Failed != 1 {
		t.Errorf("failed=%v stats=%+v, want one failure", store.failed, stats)
	}
}

// Progress counts only the enrichments that were WRITTEN: a provider failure and a
// failed write-back are not throughput, and counting either would let the stall alert
// built on freehire_enrich_completed_total read a drain that writes nothing as healthy.
func TestRun_progressCountsOnlyWrittenEnrichments(t *testing.T) {
	store := &fakeStore{
		claims: [][]Claimed{{
			{OutboxID: 1, JobID: 1, TargetVersion: Version},
			{OutboxID: 2, JobID: 2, TargetVersion: Version},
			{OutboxID: 3, JobID: 3, TargetVersion: Version},
			{OutboxID: 4, JobID: 4, TargetVersion: Version},
		}},
		jobs: map[int64]JobInput{
			1: {Title: "ok"}, 2: {Title: "provider fails"},
			3: {Title: "write fails"}, 4: {Title: "ok"},
		},
		completeErr: map[int64]error{3: errors.New("db down")},
	}
	prov := &funcProvider{fn: func(j JobInput) (Enrichment, error) {
		if j.Title == "provider fails" {
			return Enrichment{}, errUnparseableResponse
		}
		return Enrichment{Seniority: "senior", WorkMode: "remote"}, nil
	}}
	progress := &Progress{}

	if _, err := (Runner{Provider: prov, Store: store, wait: noWait, Progress: progress}).Run(context.Background(), opts()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := progress.Completed(); got != 2 {
		t.Errorf("Completed() = %d, want 2 (only the written enrichments)", got)
	}
}

// A Runner without a Progress still runs: the counter is an optional observer.
func TestRun_nilProgressIsAllowed(t *testing.T) {
	store := &fakeStore{
		claims: [][]Claimed{{{OutboxID: 1, JobID: 1, TargetVersion: Version}}},
		jobs:   map[int64]JobInput{1: {Title: "ok"}},
	}
	prov := &funcProvider{fn: func(JobInput) (Enrichment, error) {
		return Enrichment{Seniority: "senior", WorkMode: "remote"}, nil
	}}
	if _, err := (Runner{Provider: prov, Store: store, wait: noWait}).Run(context.Background(), opts()); err != nil {
		t.Fatalf("Run: %v", err)
	}
}

// The enqueue runs alongside the drain, so entries it commits while still running must be
// drained then, not after the whole pass: here Enqueue returns only once the entry it
// "committed" has been written, so a runner that waits for it first never returns.
func TestRun_drainsWhileTheEnqueueIsStillRunning(t *testing.T) {
	defer func(d time.Duration) { enqueuePoll = d }(enqueuePoll)
	enqueuePoll = time.Millisecond

	block := make(chan struct{})
	store := &fakeStore{
		// The first drain finds nothing; a later one claims what the enqueue added.
		claims:       [][]Claimed{{}, {{OutboxID: 1, JobID: 100, TargetVersion: Version}}},
		jobs:         map[int64]JobInput{100: {Title: "Go dev"}},
		enqueueN:     1,
		enqueueBlock: block,
	}
	prov := &funcProvider{fn: func(JobInput) (Enrichment, error) {
		defer close(block)
		return Enrichment{Seniority: "senior", WorkMode: "remote"}, nil
	}}

	stats, err := Runner{Provider: prov, Store: store, wait: noWait}.Run(context.Background(), opts())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if stats != (Stats{Enriched: 1}) {
		t.Errorf("stats = %+v, want {Enriched:1}", stats)
	}
}

// The reap also runs alongside the drain: on a large queue its scan outlasted the gap
// between deploys, so a drain that waited for it never started. Here Reap returns only once
// an already-queued entry has been written, so a runner that reaps first never returns. The
// reap must still precede the enqueue, and its count must reach the stats.
func TestRun_drainsWhileTheReapIsStillRunning(t *testing.T) {
	defer func(d time.Duration) { enqueuePoll = d }(enqueuePoll)
	enqueuePoll = time.Millisecond

	block := make(chan struct{})
	store := &fakeStore{
		claims:    [][]Claimed{{{OutboxID: 1, JobID: 100, TargetVersion: Version}}},
		jobs:      map[int64]JobInput{100: {Title: "Go dev"}},
		reapN:     3,
		reapBlock: block,
	}
	prov := &funcProvider{fn: func(JobInput) (Enrichment, error) {
		defer close(block)
		return Enrichment{Seniority: "senior", WorkMode: "remote"}, nil
	}}

	stats, err := Runner{Provider: prov, Store: store, wait: noWait}.Run(context.Background(), opts())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if stats != (Stats{Enriched: 1, Reaped: 3}) {
		t.Errorf("stats = %+v, want {Enriched:1 Reaped:3}", stats)
	}
	if store.reapCalls != 1 || !store.reapedFirst {
		t.Errorf("reapCalls = %d, reapedFirst = %v; want one reap before the enqueue", store.reapCalls, store.reapedFirst)
	}
}
