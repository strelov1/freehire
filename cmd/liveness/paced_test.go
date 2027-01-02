package main

import (
	"context"
	"maps"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/strelov1/freehire/internal/job/liveness"
	"github.com/strelov1/freehire/internal/platform/db"
)

// recordingPass is a pass that answers Uncertain (so no DB write is issued) and records which
// candidates it was asked about.
func recordingPass(source string, maxPerRun int) (pacedPass, func() []int64) {
	var mu sync.Mutex
	var seen []int64
	p := pacedPass{
		source:    source,
		interval:  1,
		maxPerRun: maxPerRun,
		check: func(_ context.Context, c candidate) pacedVerdict {
			mu.Lock()
			defer mu.Unlock()
			seen = append(seen, c.id)
			return pacedVerdict{verdict: liveness.Uncertain}
		},
	}
	return p, func() []int64 {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(seen)
	}
}

// A close takes two consecutive Expired reads, so a row already struck once must be read
// again on the next run rather than wait for the shuffle to reach it on a backlog several
// runs deep.
func TestApplyPacedReadsStruckCandidatesFirst(t *testing.T) {
	cands := make([]candidate, 50)
	for i := range cands {
		cands[i] = candidate{id: int64(i), source: "djinni"}
	}
	cands[17].strikes = 1
	cands[42].strikes = 1
	p, seen := recordingPass("djinni", 2)
	var st stats
	st.applyPaced(context.Background(), nil, cands, p)
	got := seen()
	slices.Sort(got)
	if want := []int64{17, 42}; !slices.Equal(got, want) {
		t.Errorf("a run bounded to 2 read %v, want the struck %v", got, want)
	}
}

// Each pass reads only its own source's candidates.
func TestApplyPacedPassesRoutesEachSourceToItsPass(t *testing.T) {
	djinni, djinniSeen := recordingPass("djinni", 10)
	torre, torreSeen := recordingPass("torre", 10)
	bySource := map[string][]candidate{
		"djinni": {{id: 1, source: "djinni"}, {id: 2, source: "djinni"}},
		"torre":  {{id: 3, source: "torre"}},
	}
	var st stats
	st.applyPacedPasses(context.Background(), nil, bySource, []pacedPass{djinni, torre})
	gotDjinni := djinniSeen()
	slices.Sort(gotDjinni)
	if want := []int64{1, 2}; !slices.Equal(gotDjinni, want) {
		t.Errorf("djinni pass read %v, want %v", gotDjinni, want)
	}
	if got, want := torreSeen(), []int64{3}; !slices.Equal(got, want) {
		t.Errorf("torre pass read %v, want %v", got, want)
	}
	if n := st.probed.Load(); n != 3 {
		t.Errorf("probed = %d, want 3", n)
	}
}

// Every probeDespiteRegistered member reaches exactly one evidence path. One that reached
// none would be logged and skipped every run — the silent omission this worker exists to
// avoid — and one that reached two would be probed twice and struck twice in one run.
func TestEveryProbedSourceHasExactlyOneEvidencePath(t *testing.T) {
	paced := pacedPasses(nil)
	for _, src := range probeDespiteRegistered {
		paths := 0
		if slices.Contains(probeDespiteRegisteredGET, src) {
			paths++
		}
		if src == "himalayas" || src == "echojobs" {
			paths++
		}
		if slices.ContainsFunc(paced, func(p pacedPass) bool { return p.source == src }) {
			paths++
		}
		if paths != 1 {
			t.Errorf("%q reaches %d evidence paths, want 1", src, paths)
		}
	}
}

// A posting whose own page says it is closed closes on that read. Any other expired verdict
// waits for a second one.
func TestApplyPacedClosesAStatedCloseOnOneRead(t *testing.T) {
	st := &fakeVerdictStore{}
	p := pacedPass{source: "x", interval: time.Millisecond, maxPerRun: 2,
		check: func(_ context.Context, c candidate) pacedVerdict {
			return pacedVerdict{verdict: liveness.Expired, stated: c.id == 1}
		}}
	new(stats).applyPaced(t.Context(), st, []candidate{{id: 1, source: "x"}, {id: 2, source: "x"}}, p)
	got := map[int64]int32{}
	for _, e := range st.expired {
		got[e.ID] = e.Threshold
	}
	if want := map[int64]int32{1: 1, 2: closeThreshold}; !maps.Equal(got, want) {
		t.Errorf("strikes needed to close = %v, want %v", got, want)
	}
}

func TestApplyPacedRecordsSkippedIDs(t *testing.T) {
	var cands []candidate
	for i := int64(1); i <= 5; i++ {
		cands = append(cands, candidate{id: i, source: "x"})
	}
	var st stats
	// Cap of 3 skips two; the refusal on the first probe skips the other two it had kept.
	p := pacedPass{source: "x", interval: time.Millisecond, maxPerRun: 3,
		check: func(context.Context, candidate) pacedVerdict { return pacedVerdict{refused: true} }}
	st.applyPaced(context.Background(), nil, cands, p)
	got := st.skippedIDs()
	slices.Sort(got)
	if !slices.Equal(got, []int64{1, 2, 3, 4, 5}) {
		t.Fatalf("skipped = %v, want [1 2 3 4 5]", got)
	}
}

// The probe a cancellation cuts short read nothing either, so it is left with the rest.
func TestApplyPacedRecordsCandidatesLeftByACancelledRun(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var st stats
	store := &fakeVerdictStore{}
	p := pacedPass{source: "x", interval: time.Hour, maxPerRun: 10,
		check: func(context.Context, candidate) pacedVerdict {
			cancel()
			return pacedVerdict{verdict: liveness.Uncertain}
		}}
	st.applyPaced(ctx, store, []candidate{{id: 1, source: "x"}, {id: 2, source: "x"}, {id: 3, source: "x"}}, p)
	got := st.skippedIDs()
	slices.Sort(got)
	if !slices.Equal(got, []int64{1, 2, 3}) || len(store.touched) != 0 {
		t.Fatalf("skipped = %v, touched = %v; want all three left and none recorded as probed", got, store.touched)
	}
}

// datedCandidates is 50 unstruck candidates last seen one hour apart, newest last.
func datedCandidates() []candidate {
	cands := make([]candidate, 50)
	for i := range cands {
		cands[i] = candidate{id: int64(i), source: "dice", lastSeenAt: pgtype.Timestamptz{Time: time.Unix(int64(i)*3600, 0), Valid: true}}
	}
	return cands
}

func TestApplyPacedReadsOldestFirst(t *testing.T) {
	p, seen := recordingPass("dice", 3)
	p.oldestFirst = true
	cands := datedCandidates()
	slices.Reverse(cands) // so only the sort, not the input order, can put the oldest first
	cands[3].strikes = 1  // id 46
	var st stats
	st.applyPaced(context.Background(), nil, cands, p)
	if want := []int64{46, 0, 1}; !slices.Equal(seen(), want) {
		t.Errorf("read %v, want the struck row then the oldest %v", seen(), want)
	}
}

func TestApplyPacedReadsMostRecentlyUnseenFirst(t *testing.T) {
	p, seen := recordingPass("hh", 3)
	cands := datedCandidates()
	slices.Reverse(cands)
	var st stats
	st.applyPaced(context.Background(), nil, cands, p)
	if want := []int64{49, 48, 47}; !slices.Equal(seen(), want) {
		t.Errorf("read %v, want the most recently unseen %v", seen(), want)
	}
}

// A pool that outgrows the budget starves whichever end the pass does not start from.
func TestApplyPacedReadsNeverProbedPostingsFromBothEnds(t *testing.T) {
	p, seen := recordingPass("linkedin", 6)
	p.bothEnds = true
	cands := datedCandidates()[:7]
	cands[2].strikes = 1
	cands[6].lastProbedAt = pgtype.Timestamptz{Time: time.Unix(0, 0), Valid: true}
	var st stats
	st.applyPaced(context.Background(), nil, cands, p)
	if want := []int64{2, 5, 0, 4, 1, 3}; !slices.Equal(seen(), want) {
		t.Errorf("read %v, want the struck row, then the never-probed newest and oldest in turn %v", seen(), want)
	}
}

// A refused probe through rotating exits costs one exit, not the run: skip it, wait, go on.
func TestApplyPacedBacksOffAfterARefusal(t *testing.T) {
	var answered []int64
	p := pacedPass{source: "linkedin", interval: time.Millisecond, maxPerRun: 10, refusalPause: time.Millisecond, refusalLimit: 2,
		check: func(_ context.Context, c candidate) pacedVerdict {
			if c.id == 1 || c.id == 4 {
				return pacedVerdict{verdict: liveness.Uncertain, refused: true}
			}
			answered = append(answered, c.id)
			return pacedVerdict{verdict: liveness.Uncertain}
		}}
	cands := make([]candidate, 6)
	for i := range cands {
		cands[i] = candidate{id: int64(i), source: "linkedin"}
	}
	var st stats
	st.applyPaced(context.Background(), nil, cands, p)
	if want := []int64{0, 2, 3, 5}; !slices.Equal(answered, want) {
		t.Errorf("answered %v, want every candidate but the two refused %v", answered, want)
	}
	if len(st.skipped) != 2 {
		t.Errorf("skipped %d, want only the 2 refused", len(st.skipped))
	}
}

// Enough consecutive refusals still end the pass: a stall is worse than a skipped slice.
func TestApplyPacedStopsAfterConsecutiveRefusals(t *testing.T) {
	p, _ := recordingPass("linkedin", 10)
	p.refusalPause, p.refusalLimit = time.Millisecond, 2
	p.check = func(context.Context, candidate) pacedVerdict {
		return pacedVerdict{verdict: liveness.Uncertain, refused: true}
	}
	cands := make([]candidate, 5)
	for i := range cands {
		cands[i] = candidate{id: int64(i), source: "linkedin"}
	}
	var st stats
	st.applyPaced(context.Background(), nil, cands, p)
	if len(st.skipped) != 5 {
		t.Errorf("skipped %d, want all 5", len(st.skipped))
	}
}

// fakeVerdictStore records the probe-memory writes a pass issues; every other write is a no-op.
type fakeVerdictStore struct {
	touched [][]int64
	expired []db.MarkLivenessExpiredParams
}

func (f *fakeVerdictStore) MarkLivenessExpired(ctx context.Context, arg db.MarkLivenessExpiredParams) (db.MarkLivenessExpiredRow, error) {
	if err := ctx.Err(); err != nil {
		return db.MarkLivenessExpiredRow{}, err
	}
	f.expired = append(f.expired, arg)
	return db.MarkLivenessExpiredRow{}, nil
}
func (f *fakeVerdictStore) ResetLivenessStrikes(context.Context, int64) error { return nil }
func (f *fakeVerdictStore) TouchLivenessProbes(_ context.Context, ids []int64) error {
	f.touched = append(f.touched, slices.Clone(ids))
	return nil
}

func TestApplyPacedTouchProbedRowsOnly(t *testing.T) {
	p := pacedPass{source: "x", interval: time.Millisecond, maxPerRun: 3, refusalPause: time.Millisecond, refusalLimit: 2,
		check: func(_ context.Context, c candidate) pacedVerdict {
			if c.id == 1 {
				return pacedVerdict{verdict: liveness.Uncertain, refused: true}
			}
			return pacedVerdict{verdict: liveness.Uncertain}
		}}
	var st stats
	store := &fakeVerdictStore{}
	st.applyPaced(context.Background(), store, []candidate{{id: 1, source: "x"}, {id: 2, source: "x"}, {id: 3, source: "x"}}, p)
	if len(store.touched) != 1 || !slices.Equal(store.touched[0], []int64{2, 3}) {
		t.Errorf("touch calls = %v, want one write of the answered rows [2 3]", store.touched)
	}
}

// Probe memory is what keeps a bounded run from re-reading the same live head rows: two runs
// over a pool larger than the budget must read disjoint rows.
func TestApplyPacedTwoRunsOverABiggerPoolProbeDisjointRows(t *testing.T) {
	pool := make([]candidate, 10)
	for i := range pool {
		pool[i] = candidate{id: int64(i) + 1, source: "dice",
			lastSeenAt: pgtype.Timestamptz{Time: time.Unix(int64(i)*3600, 0), Valid: true}}
	}
	p := pacedPass{source: "dice", interval: time.Millisecond, maxPerRun: 4, oldestFirst: true}
	// run probes the pool as a fresh SELECT would return it, then applies the pass's probe-
	// memory write the way the UPDATE would.
	run := func() []int64 {
		var read []int64
		p.check = func(_ context.Context, c candidate) pacedVerdict {
			read = append(read, c.id)
			return pacedVerdict{verdict: liveness.Live}
		}
		var st stats
		store := &fakeVerdictStore{}
		st.applyPaced(context.Background(), store, pool, p)
		for _, ids := range store.touched {
			for i := range pool {
				if slices.Contains(ids, pool[i].id) {
					pool[i].lastProbedAt = pgtype.Timestamptz{Time: time.Now(), Valid: true}
				}
			}
		}
		return read
	}
	if got, want := run(), []int64{1, 2, 3, 4}; !slices.Equal(got, want) {
		t.Fatalf("run 1 read %v, want the four never-probed oldest %v", got, want)
	}
	if got, want := run(), []int64{5, 6, 7, 8}; !slices.Equal(got, want) {
		t.Errorf("run 2 read %v, want the four rows run 1 did not touch %v", got, want)
	}
}

// An answer through the proxy takes longer than the interval, so one probe at a time cannot hold
// the pace. Two at a time read the same slice in half the time, still an interval apart.
func TestApplyPacedProbesTwoAtATime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		var starts []time.Duration
		var inFlight, most int
		begin := time.Now()
		p := pacedPass{source: "x", interval: time.Second, maxPerRun: 6, workers: 2,
			check: func(context.Context, candidate) pacedVerdict {
				mu.Lock()
				starts = append(starts, time.Since(begin))
				inFlight++
				most = max(most, inFlight)
				mu.Unlock()
				time.Sleep(4 * time.Second)
				mu.Lock()
				inFlight--
				mu.Unlock()
				return pacedVerdict{verdict: liveness.Uncertain}
			}}
		cands := make([]candidate, 7)
		for i := range cands {
			cands[i] = candidate{id: int64(i) + 1, source: "x"}
		}
		var st stats
		store := &fakeVerdictStore{}
		st.applyPaced(t.Context(), store, cands, p)
		if want := []time.Duration{0, time.Second, 4 * time.Second, 5 * time.Second, 8 * time.Second, 9 * time.Second}; !slices.Equal(starts, want) {
			t.Errorf("probes started at %v, want %v", starts, want)
		}
		if most != 2 {
			t.Errorf("%d probes in flight, want 2", most)
		}
		if len(store.touched) != 1 || len(store.touched[0]) != 6 {
			t.Errorf("touch calls = %v, want one write of all 6 answered rows", store.touched)
		}
		if got := st.skippedIDs(); !slices.Equal(got, []int64{7}) {
			t.Errorf("skipped %v, want only the one past the cap", got)
		}
	})
}

// Quick answers leave the pace to the interval, however many probes may be in flight.
func TestApplyPacedKeepsTheIntervalWithTwoAtATime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		begin := time.Now()
		p, _ := recordingPass("x", 20)
		p.interval, p.workers = time.Second, 2
		var st stats
		st.applyPaced(t.Context(), nil, make([]candidate, 20), p)
		if took := time.Since(begin); took != 19*time.Second {
			t.Errorf("20 instant probes took %s, want 19s", took)
		}
	})
}

// The pause and the refusals in a row are the pass's, not each probe's: with the source refusing
// everything, only the probe already in flight goes past the limit.
func TestApplyPacedSharesRefusalsBetweenProbesInFlight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		begin := time.Now()
		p, seen := recordingPass("x", 10)
		record := p.check
		p.interval, p.workers, p.refusalPause, p.refusalLimit = time.Second, 2, time.Minute, 3
		p.check = func(ctx context.Context, c candidate) pacedVerdict {
			record(ctx, c)
			time.Sleep(4 * time.Second)
			return pacedVerdict{verdict: liveness.Uncertain, refused: true}
		}
		cands := make([]candidate, 10)
		for i := range cands {
			cands[i] = candidate{id: int64(i), source: "x"}
		}
		var st stats
		st.applyPaced(t.Context(), nil, cands, p)
		if len(seen()) != 4 {
			t.Errorf("probed %v, want 4 before the pass stopped", seen())
		}
		if len(st.skippedIDs()) != 10 {
			t.Errorf("skipped %d, want all 10", len(st.skippedIDs()))
		}
		if took := time.Since(begin); took < 2*time.Minute || took > 2*time.Minute+10*time.Second {
			t.Errorf("the pass took %s, want two pauses of a minute", took)
		}
	})
}

// An answer can wait for the next tick when the run is cancelled. Its posting counts as probed, so
// the verdict has to be written too.
func TestApplyPacedRecordsAnAnswerReadBeforeTheCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		p := pacedPass{source: "x", interval: time.Second, maxPerRun: 2, workers: 2,
			check: func(context.Context, candidate) pacedVerdict {
				time.AfterFunc(time.Second/2, cancel)
				return pacedVerdict{verdict: liveness.Expired, stated: true}
			}}
		var st stats
		store := &fakeVerdictStore{}
		st.applyPaced(ctx, store, []candidate{{id: 1, source: "x"}, {id: 2, source: "x"}}, p)
		if len(store.expired) != 1 || store.expired[0].ID != 1 {
			t.Errorf("verdicts written = %v, want the one of posting 1", store.expired)
		}
		if got := st.skippedIDs(); !slices.Equal(got, []int64{2}) {
			t.Errorf("skipped %v, want the posting the run never reached", got)
		}
	})
}
