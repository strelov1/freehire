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
	refused bool
}

// pacedPass is a source probed one request at a time instead of on applyVerdicts' fan-out:
// its rate limit is per IP and shared with the crawl, so pacing must hold across the whole
// pass and a refusal must end it before it holds the crawl in the limit too — unless the pass
// probes through rotating exits (refusalPause), where a refusal names one exit, not the host.
type pacedPass struct {
	source string
	// oldestFirst breaks ties by last_seen_at, oldest first; otherwise the most recently
	// unseen go first. The two answer different backlogs: dice's pool is bounded by the sweep
	// and its budget now covers it, so FIFO drains it; linkedin's stale pool grows faster than
	// any budget reaches, so the postings a visitor just saw come first.
	oldestFirst bool
	// refusalPause is how long to wait out a refused probe before the next one. Zero stops the
	// pass at the first refusal; with it, refusalLimit consecutive refusals still end the pass.
	refusalPause time.Duration
	refusalLimit int
	// interval spaces consecutive probes.
	interval time.Duration
	// maxPerRun bounds one run, so a backlog is worked off across runs instead of in one
	// pass that outlives the timer.
	maxPerRun int
	check     func(ctx context.Context, c candidate) pacedVerdict
}

// applyPaced probes a bounded sample of one source's candidates one at a time, spaced by
// p.interval, and stops at the first refusal unless the pass backs off.
//
// The sample puts struck candidates first (a close takes two consecutive Expired reads), then
// the least recently probed (never probed first — liveness_probed_at, which the pass stamps on
// every row it answered, so a pool larger than the budget yields a different slice each run and
// live head rows cannot starve the rest), with last_seen_at as the tiebreak (pacedPass.oldestFirst).
func (s *stats) applyPaced(ctx context.Context, queries verdictStore, candidates []candidate, p pacedPass) {
	if len(candidates) == 0 {
		return
	}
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
	if len(candidates) > p.maxPerRun {
		s.skip(candidates[p.maxPerRun:])
		candidates = candidates[:p.maxPerRun]
	}
	var probed []int64
	refusals := 0
	tick := time.NewTicker(p.interval)
	touch := func() {
		// One write per pass, after the probes: an unanswered (refused) probe is not memory.
		if len(probed) == 0 || queries == nil {
			return
		}
		// A cancelled run still answers for the rows it did probe; without the write the next
		// run would read them again.
		tctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		{
			if err := queries.TouchLivenessProbes(tctx, probed); err != nil {
				s.failed.Add(1) // the exit code sees a failure; the rows are re-probed next run
				log.Printf("liveness: %s touch %d probed rows: %v", p.source, len(probed), err)
			}
		}
	}
	defer touch()
	defer tick.Stop()
	for i, c := range candidates {
		if i > 0 {
			select {
			case <-ctx.Done():
				s.skip(candidates[i:])
				return
			case <-tick.C:
			}
		}
		v := p.check(ctx, c)
		if !v.refused {
			probed = append(probed, c.id)
		}
		if v.refused {
			s.skip(candidates[i : i+1])
			refusals++
			if p.refusalPause == 0 || refusals >= p.refusalLimit {
				log.Printf("liveness: %s refused probe %d of %d (%d in a row) — stopping %s for this run", p.source, i+1, len(candidates), refusals, p.source)
				s.skip(candidates[i+1:])
				return
			}
			log.Printf("liveness: %s refused probe %d of %d — pausing %s", p.source, i+1, len(candidates), p.refusalPause)
			select {
			case <-ctx.Done():
				s.skip(candidates[i+1:])
				return
			case <-time.After(p.refusalPause):
			}
			continue
		}
		refusals = 0
		s.apply(ctx, queries, c, v.verdict, v.reason)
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
