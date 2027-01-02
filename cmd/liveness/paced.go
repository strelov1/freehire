package main

import (
	"cmp"
	"context"
	"log"
	"slices"
	"sync"
	"time"

	"github.com/strelov1/freehire/internal/job/liveness"
	"github.com/strelov1/freehire/internal/platform/db"
)

// verdictStore is the part of *db.Queries a paced pass writes through; narrow so a unit test
// can watch the probe-memory write without a database.
type verdictStore interface {
	MarkLivenessExpired(ctx context.Context, arg db.MarkLivenessExpiredParams) (db.MarkLivenessExpiredRow, error)
	ResetLivenessStrikes(ctx context.Context, id int64) error
	TouchLivenessProbes(ctx context.Context, jobIds []int64) error
}

// pacedVerdict is one paced probe's outcome: the verdict, its close reason, and whether the
// source refused to answer (a rate limit, a captcha) — the signal to stop probing that source
// for the rest of the run.
type pacedVerdict struct {
	verdict liveness.Verdict
	reason  string
	// stated marks an Expired verdict the posting's own page puts in words ("No longer accepting
	// applications"). It closes on one read. The second read is there to absorb a transient
	// status, and a sentence is not one: all 26 LinkedIn postings sampled with one strike were
	// still closed (2026-12-24), while 93k waited over a week for that second read.
	stated  bool
	refused bool
}

func (v pacedVerdict) threshold() int32 {
	if v.stated {
		return 1
	}
	return closeThreshold
}

// pacedPass is a source probed at its own pace instead of on applyVerdicts' fan-out:
// its rate limit is per IP and shared with the crawl, so pacing must hold across the whole
// pass and a refusal must end it before it holds the crawl in the limit too — unless the pass
// probes through rotating exits (refusalPause), where a refusal names one exit, not the host.
type pacedPass struct {
	source string
	// oldestFirst breaks ties by last_seen_at, oldest first; otherwise the most recently unseen go
	// first. It suits a pool the budget covers, which it drains in order (dice).
	oldestFirst bool
	// bothEnds suits a pool that outgrows the budget (linkedin), where either order alone never
	// reaches the other end: never-probed postings are read in turn from the most recently unseen
	// and from the longest unseen.
	bothEnds bool
	// refusalPause is how long to wait out a refused probe before the next one. Zero stops the
	// pass at the first refusal; with it, refusalLimit consecutive refusals still end the pass.
	refusalPause time.Duration
	refusalLimit int
	// interval spaces consecutive probes.
	interval time.Duration
	// workers is how many probes may be in flight, for a source that answers slower than interval;
	// zero means one.
	workers int
	// maxPerRun bounds one run, so a backlog is worked off across runs instead of in one
	// pass that outlives the timer.
	maxPerRun int
	check     func(ctx context.Context, c candidate) pacedVerdict
}

// order sorts the candidates into the order the pass reads them: struck ones first (an unstated
// close takes two consecutive Expired reads), then the least recently probed (never probed first —
// liveness_probed_at, which the pass stamps on every row it answered, so a pool larger than the
// budget yields a different slice each run and live head rows cannot starve the rest), with
// last_seen_at as the tiebreak (oldestFirst, bothEnds).
func (p pacedPass) order(candidates []candidate) {
	slices.SortStableFunc(candidates, func(a, b candidate) int {
		if c := cmp.Compare(min(b.strikes, 1), min(a.strikes, 1)); c != 0 {
			return c
		}
		if c := leastRecentlyProbed(a, b); c != 0 {
			return c
		}
		if p.oldestFirst {
			return a.lastSeenAt.Time.Compare(b.lastSeenAt.Time)
		}
		return b.lastSeenAt.Time.Compare(a.lastSeenAt.Time)
	})
	struck, neverProbed := 0, 0
	for _, c := range candidates {
		switch {
		case c.strikes > 0:
			struck++
		case !c.lastProbedAt.Valid:
			neverProbed++
		}
	}
	log.Printf("liveness: %s has %d candidates (%d struck, %d never probed), probing up to %d",
		p.source, len(candidates), struck, neverProbed, p.maxPerRun)
	if p.bothEnds {
		alternateEnds(candidates[struck : struck+neverProbed])
	}
}

// alternateEnds reorders s as its first, its last, its second, its last but one, and so on.
func alternateEnds(s []candidate) {
	sorted := slices.Clone(s)
	for i := range s {
		if i%2 == 0 {
			s[i] = sorted[i/2]
		} else {
			s[i] = sorted[len(s)-1-i/2]
		}
	}
}

// applyPaced probes a bounded sample of one source's candidates in the pass's own order, at most
// p.workers at a time and p.interval apart, and stops at the first refusal unless the pass backs off.
func (s *stats) applyPaced(ctx context.Context, queries verdictStore, candidates []candidate, p pacedPass) {
	if len(candidates) == 0 {
		return
	}
	p.order(candidates)
	if len(candidates) > p.maxPerRun {
		s.skip(candidates[p.maxPerRun:])
		candidates = candidates[:p.maxPerRun]
	}
	var probed []int64
	defer func() {
		// One write per pass, after the probes: an unanswered (refused) probe is not memory.
		if len(probed) == 0 || queries == nil {
			return
		}
		// A cancelled run still answers for the rows it did probe; without the write the next
		// run would read them again.
		tctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if err := queries.TouchLivenessProbes(tctx, probed); err != nil {
			s.failed.Add(1) // the exit code sees a failure; the rows are re-probed next run
			log.Printf("liveness: %s touch %d probed rows: %v", p.source, len(probed), err)
		}
	}()

	// Only this goroutine reads the answers, so the pace, the pause and the refusals in a row are
	// the whole pass's, however many probes are in flight.
	type answer struct {
		i int
		v pacedVerdict
	}
	workers := max(p.workers, 1)
	answers := make(chan answer, workers)
	inFlight, refusals := 0, 0
	// settle waits for one answer and applies it. It returns which probe that was and whether the
	// source refused it.
	settle := func() (i int, refused bool) {
		a := <-answers
		inFlight--
		c := candidates[a.i]
		if a.v.refused {
			s.skip([]candidate{c})
			refusals++
			return a.i, true
		}
		if a.v.verdict == liveness.Uncertain && ctx.Err() != nil {
			s.skip([]candidate{c}) // the cancellation cut the request short: nothing was read
			return a.i, false
		}
		refusals = 0
		probed = append(probed, c.id)
		// The posting counts as probed from here, so a cancelled run writes its verdict too.
		wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		s.apply(wctx, queries, c, a.v.verdict, a.v.reason, a.v.threshold())
		return a.i, false
	}
	defer func() {
		for inFlight > 0 {
			settle()
		}
	}()
	tick := time.NewTicker(p.interval)
	defer tick.Stop()
	for i, c := range candidates {
		if inFlight == workers {
			if n, refused := settle(); refused {
				if p.refusalPause == 0 || refusals >= p.refusalLimit {
					log.Printf("liveness: %s refused probe %d of %d (%d in a row) — stopping %s for this run", p.source, n+1, len(candidates), refusals, p.source)
					s.skip(candidates[i:])
					return
				}
				log.Printf("liveness: %s refused probe %d of %d — pausing %s", p.source, n+1, len(candidates), p.refusalPause)
				select {
				case <-ctx.Done():
					s.skip(candidates[i:])
					return
				case <-time.After(p.refusalPause):
				}
			}
		}
		if i > 0 {
			select {
			case <-ctx.Done():
				s.skip(candidates[i:])
				return
			case <-tick.C:
			}
		}
		inFlight++
		go func() { answers <- answer{i, p.check(ctx, c)} }()
	}
}

// applyPacedPasses runs every pass at once over its own source's candidates. No two passes
// share a site, so the run lasts as long as the slowest pass, not the sum.
func (s *stats) applyPacedPasses(ctx context.Context, queries verdictStore, bySource map[string][]candidate, passes []pacedPass) {
	var wg sync.WaitGroup
	for _, p := range passes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.applyPaced(ctx, queries, bySource[p.source], p)
		}()
	}
	wg.Wait()
}

// leastRecentlyProbed orders two unstruck candidates by their last probe: never probed (NULL)
// first, then the oldest probe. Zero when both are equal, for the last_seen_at tiebreak.
func leastRecentlyProbed(a, b candidate) int {
	switch {
	case !a.lastProbedAt.Valid && !b.lastProbedAt.Valid:
		return 0
	case !a.lastProbedAt.Valid:
		return -1
	case !b.lastProbedAt.Valid:
		return 1
	}
	return a.lastProbedAt.Time.Compare(b.lastProbedAt.Time)
}
