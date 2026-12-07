package main

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/job/liveness"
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

func TestApplyPacedRecordsCandidatesLeftByACancelledRun(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var st stats
	var probed int64
	p := pacedPass{source: "x", interval: time.Hour, maxPerRun: 10,
		check: func(_ context.Context, c candidate) pacedVerdict {
			probed = c.id
			cancel()
			return pacedVerdict{verdict: liveness.Uncertain}
		}}
	st.applyPaced(ctx, nil, []candidate{{id: 1, source: "x"}, {id: 2, source: "x"}, {id: 3, source: "x"}}, p)
	got := st.skippedIDs()
	slices.Sort(got)
	want := slices.DeleteFunc([]int64{1, 2, 3}, func(id int64) bool { return id == probed })
	if !slices.Equal(got, want) {
		t.Fatalf("skipped = %v, want %v (everything but the probed %d)", got, want, probed)
	}
}

// A pass that tolerates refusals skips each refused candidate and carries on; a probe that
// answers resets the count, and only refusalsToStop refusals in a row end the pass.
func TestApplyPacedSkipsRefusedCandidatesUntilTheStopBound(t *testing.T) {
	cands := make([]candidate, 10)
	for i := range cands {
		cands[i] = candidate{id: int64(i), source: "x"}
	}
	var order []int64
	// The pass shuffles, so the refusals follow probe order rather than ids: probes 1-2 are
	// refused, 3 answers, then everything from probe 4 on is refused.
	p := pacedPass{source: "x", interval: time.Millisecond, maxPerRun: 10, refusalsToStop: 3,
		check: func(_ context.Context, c candidate) pacedVerdict {
			order = append(order, c.id)
			n := len(order)
			return pacedVerdict{verdict: liveness.Uncertain, refused: n != 3}
		}}
	var st stats
	st.applyPaced(context.Background(), nil, cands, p)

	if len(order) != 6 {
		t.Fatalf("probed %d candidates, want 6 (two refused, one answered, three refused in a row)", len(order))
	}
	if n := st.probed.Load(); n != 1 {
		t.Errorf("probed stat = %d, want 1 (refused probes record no verdict)", n)
	}
	got := st.skippedIDs()
	slices.Sort(got)
	want := slices.DeleteFunc([]int64{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}, func(id int64) bool { return id == order[2] })
	if !slices.Equal(got, want) {
		t.Errorf("skipped = %v, want every candidate but the answered %d", got, order[2])
	}
}

// Through the rotating proxy LinkedIn's pass rides out a few refused candidates; direct it
// still stops at the first.
func TestLinkedInPassToleratesRefusalsOnlyWhenProxied(t *testing.T) {
	if got := linkedInPass(nil, false).refusalsToStop; got > 1 {
		t.Errorf("direct pass refusalsToStop = %d, want the first refusal to stop it", got)
	}
	if got := linkedInPass(nil, true).refusalsToStop; got != linkedInRefusalsToStop {
		t.Errorf("proxied pass refusalsToStop = %d, want %d", got, linkedInRefusalsToStop)
	}
}
