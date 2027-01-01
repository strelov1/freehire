// Command harvest-boards expands a provider's board catalog with live boards drawn from a seed
// slug list. The seed is a candidate worklist only: every new slug is probed against the
// platform's official public API and kept only if it returns jobs, so the catalog holds our own
// validated facts, not a redistributed dataset.
//
// It reports by default and writes only under --apply, like cmd/add-board and
// cmd/merge-companies. A kept board enters at status='pending' (probed, not yet proven by a
// pipeline crawl); the first successful crawl promotes it.
//
//	go run ./cmd/harvest-boards <provider> <seed.json>
//	go run ./cmd/harvest-boards -pace 2 -workers 4 workable seed.json   # rate-limited platform
//	go run ./cmd/harvest-boards --apply greenhouse seed.json            # persist what probed live
//
// Needs DATABASE_URL, except for -audit-feeds with an explicit seed file. Feed audits compare
// Scalis/Teamtailor machine feeds with the current adapter and emit JSON lines; without a seed
// they inspect existing catalog boards. See README.md for limits and output.
//
// A seed entry is either a bare slug or an object. The object may claim two things about the
// candidate, and a seed source that knows either should say so:
//
//	{"board": "acme", "company": "Acme Inc"}          # the employer it should belong to
//	{"board": "acme", "expect_id": "4698693006"}      # a posting it must carry
//
// The id is the stronger claim — it identifies the board by evidence rather than by a name
// resemblance — and is what makes a slug derived offline safe to propose at all.
//
// A platform with no prober of its own is probed by running its source adapter, so every
// board-keyed platform we can crawl is one we can also harvest (see proberFor).
package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/strelov1/freehire/internal/ingest/boardcatalog"
	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/worker"
)

// defaultProbeWorkers bounds the concurrent probe fan-out. It bounds the BURST only; a
// platform whose budget is per-window needs -pace as well (see pacer.go).
const defaultProbeWorkers = 16

func main() { worker.Main(run) }

func run() int {
	// Flags precede the positional arguments, which stay as they were: 1 = discovery (the
	// prober must support it), 2 = provider plus seed path.
	pace := flag.Float64("pace", 0, "cap the probe rate at this many requests per second (0 = unpaced)")
	workers := flag.Int("workers", defaultProbeWorkers, "concurrent probes in flight")
	probeTimeout := flag.Duration("probe-timeout", 60*time.Second, "deadline for each board probe, including identity checks")
	apply := flag.Bool("apply", false, "actually add the boards it kept; without it the run only reports")
	auditFeeds := flag.Bool("audit-feeds", false, "compare documented feeds with the current adapter (scalis, teamtailor); read-only JSON lines")
	auditLimit := flag.Int("audit-limit", 20, "maximum boards for -audit-feeds; uses the catalog when no seed is supplied")
	auditTimeout := flag.Duration("audit-timeout", 2*time.Minute, "per-board deadline for -audit-feeds, including the adapter comparison")
	region := flag.String("region", "", "probe and add boards of this data-residency region (lever: eu, mokahr: r1); needs a seed file")
	rotating := flag.Bool("rotating", false, "probe every request through SOURCES_ROTATING_PROXY_URL instead of the provider's usual egress")
	flag.Parse()
	args := flag.Args()
	if len(args) != 1 && len(args) != 2 {
		log.Printf("usage: harvest-boards [-pace N] [-workers N] [-region R] <provider> [seed.json]")
		return 2
	}
	provider := args[0]
	seedPath := ""
	if len(args) == 2 {
		seedPath = args[1]
	}
	if *workers < 1 {
		log.Printf("harvest-boards: -workers must be at least 1")
		return 2
	}
	if *probeTimeout <= 0 {
		log.Printf("harvest-boards: -probe-timeout must be positive")
		return 2
	}
	if *auditFeeds {
		return runFeedAuditCommand(provider, seedPath, feedAuditOptions{
			Apply: *apply, Limit: *auditLimit, Pace: *pace, Rotating: *rotating,
			Timeout: *auditTimeout,
		})
	}

	if err := checkAdapterEgress(); err != nil {
		log.Printf("config: %v", err)
		return 1
	}
	p, ok := proberFor(provider)
	if !ok {
		log.Printf("harvest-boards: no prober for provider %q, and no board-keyed adapter to fall "+
			"back on", provider)
		return 2
	}
	p, err := proberInRegion(provider, p, *region)
	if err != nil {
		log.Printf("harvest-boards: %v", err)
		return 2
	}
	// Discovery sweeps the default region's hosts, so a regional run probes what a seed names.
	if *region != "" && seedPath == "" {
		log.Printf("harvest-boards: -region needs a seed file")
		return 2
	}
	if a, viaAdapter := p.(adapterProber); viaAdapter {
		// Say so: an adapter probe costs a whole crawl per candidate rather than one request,
		// it publishes no employer name (so the corroboration gate stands down and liveness is
		// the only evidence), and it answers outside the run's paced, counting client.
		log.Printf("harvest-boards: %s has no prober of its own — probing by running its source "+
			"adapter; no name gate, no pacing", a.provider)
	}

	ctx, _, pool, cleanup, err := worker.Bootstrap(context.Background())
	if err != nil {
		log.Printf("database: %v", err)
		return 1
	}
	defer cleanup()
	repo := boardcatalog.NewQueriesRepository(db.New(pool))

	// The probe talks to the platform's API directly rather than through the provider's adapter, so
	// it needs the same proxy policy cmd/ingest gets from ApplyProxyEgress (see sources.ClientFor).
	egress, err := egressFor(provider, *rotating)
	if err != nil {
		log.Printf("harvest-boards: %v", err)
		return 1
	}
	if egress, err = withProberClient(p, egress, *rotating); err != nil {
		log.Printf("harvest-boards: %s: %v", provider, err)
		return 1
	}
	probeRate := effectivePace(p, *pace)
	client := newCountingClient(paced(egress, probeRate))
	if probeRate != *pace {
		log.Printf("harvest-boards: %s caps its own probe rate at %.2f req/s", provider, probeRate)
	}
	if probeRate > 0 {
		log.Printf("harvest-boards: pacing probes at %.2f req/s with %d workers", probeRate, *workers)
	}

	raw, expected, seedFailures, err := runCandidates(ctx, provider, p, client, seedPath)
	if err != nil {
		log.Printf("harvest-boards: %v", err)
		return 1
	}

	listed, err := boardcatalog.LoadForProvider(ctx, repo, provider)
	if err != nil {
		log.Printf("harvest-boards: load catalog for %s: %v", provider, err)
		return 1
	}
	existing := boardsInRegion(listed, *region)

	candidates := newBoards(raw, existing, dedupKeyOf(p))
	log.Printf("harvest-boards: %s candidates=%d existing=%d new-candidates=%d",
		provider, len(raw), len(existing), len(candidates))

	kept, failures, mismatches := probeAll(ctx, client, p, candidates, expected, *workers, *probeTimeout)
	log.Printf("harvest-boards: live boards found=%d seed-failures=%d probe-failures=%d mismatches=%d refused=%d answered=%d",
		len(kept), seedFailures, failures, mismatches, client.refused(), client.answered())
	if exit, stop, msg := probeVerdict(len(candidates), len(kept), failures, mismatches, client.refused(), client.answered()); stop {
		if msg != "" {
			log.Print(msg)
		}
		return exit
	}
	sort.Slice(kept, func(i, j int) bool { return kept[i].Board < kept[j].Board })

	if !*apply {
		for _, e := range kept {
			log.Printf("harvest-boards: would add %s/%s (%s)", provider, e.Board, e.Company)
		}
		log.Printf("harvest-boards: %d boards would be added — re-run with --apply to persist", len(kept))
		return 0
	}
	return addBoards(ctx, repo, provider, *region, kept)
}

// probeVerdict decides whether a finished probe pass may go on to be reported or written. stop
// ends the run with exit; msg, when not empty, is its log line. The checks run in this order.
func probeVerdict(candidates, kept, failures, mismatches, refused, answered int) (exit int, stop bool, msg string) {
	// A run the platform mostly turned away found nothing because it was not allowed to look. The
	// probers report a refusal as an absent board, so this is the only guard that tells a truncated
	// harvest from an exhausted one.
	if refusalsDominated(refused, answered) {
		return 1, true, fmt.Sprintf("harvest-boards: %d requests refused against %d answered — the platform is "+
			"rate-limiting this run; nothing written. Retry later, or lower -pace", refused, answered)
	}
	// Every candidate erroring means the probe itself is broken (API change, auth wall, outage),
	// not "no new boards". Fail loudly so the empty result is not mistaken for an exhausted list.
	if failures > 0 && failures == candidates {
		return 1, true, fmt.Sprintf("harvest-boards: all %d probes failed", failures)
	}
	// Every live board disagreeing with its seed means the gate itself is wrong (a prober reporting
	// a platform-wide name, a seed built against the wrong employers, ids from a different id
	// space), not "no new boards". Same as the all-probes-failed guard: do not exit 0. A single
	// rejection is the gate working, so the alarm needs more than one.
	if mismatches > 1 && kept == 0 {
		return 1, true, fmt.Sprintf("harvest-boards: every live board (%d) disagreed with what its seed expected", mismatches)
	}
	if kept == 0 {
		return 0, true, ""
	}
	return 0, false, ""
}

// addBoards persists the probed-live boards at status='pending'. A duplicate is counted, not an
// error: a concurrent harvest or curator landing the same board first is the unique index doing
// its job. So is a board that only repeats live ones, which a probe of that board alone cannot see:
// the longest lists go in first, or a tenant's brand site would enter before the site it repeats.
func addBoards(ctx context.Context, repo boardcatalog.Repository, provider, region string, kept []entry) int {
	slices.SortStableFunc(kept, func(a, b entry) int { return cmp.Compare(b.Jobs, a.Jobs) })
	ins := boardcatalog.NewInserter(repo, sources.All(sources.NewClient()))
	added, duplicate, repeated := 0, 0, 0
	for _, e := range kept {
		b, err := ins.Insert(ctx, boardcatalog.InsertInput{
			Provider: provider,
			Board:    e.Board,
			Region:   region,
			Company:  e.Company,
			Surface:  "cli",
		}, boardcatalog.StatusPending)
		switch {
		case errors.Is(err, boardcatalog.ErrDuplicateBoard):
			duplicate++
		case errors.Is(err, boardcatalog.ErrRepeatedBoard):
			repeated++
			log.Printf("harvest-boards: skipped %s/%s: %v", provider, e.Board, err)
		case err != nil:
			log.Printf("harvest-boards: add %s/%s: %v", provider, e.Board, err)
			return 1
		case b.Status == boardcatalog.StatusRejected:
			// Validation refused a board the prober just watched return jobs through its own adapter. That
			// is a harvest bug, not a bad seed: stop rather than store more of what produced it.
			log.Printf("harvest-boards: %s/%s rejected by validation: %s", provider, e.Board, b.RejectedReason)
			return 1
		default:
			added++
		}
	}
	log.Printf("harvest-boards: added %d boards (pending), %d already listed, %d with nothing new", added, duplicate, repeated)
	return 0
}

// runCandidates is resolveCandidates for a run: a seedless run also discovers through the Common
// Crawl sweep when the prober cannot discover by itself, and then forgets the discovery traffic so
// the refusal guard judges the platform being probed, not the index discovery read.
func runCandidates(ctx context.Context, provider string, p prober, client *countingClient, seedPath string) ([]string, map[string]expectation, int, error) {
	if seedPath != "" {
		return resolveCandidates(ctx, p, client, seedPath)
	}
	raw, expected, failed, err := resolveCandidates(ctx, crawlDiscovery(provider, p), client, seedPath)
	client.reset()
	return raw, expected, failed, err
}

// resolveCandidates supplies a run's candidate board ids. With no seed file the prober must
// support discovery and enumerates its own candidates; otherwise they come from the seed file,
// mapped through the prober. failed counts the seeds whose resolution errored; when there are some
// and no seed resolved to a board, that is an error: the run never got to look.
func resolveCandidates(ctx context.Context, p prober, c httpClient, seedPath string) (kept []string, expected map[string]expectation, failed int, err error) {
	if seedPath == "" {
		d, ok := p.(discoverer)
		if !ok {
			return nil, nil, 0, fmt.Errorf("provider needs a seed file (it has no discovery support)")
		}
		boards, err := d.discover(ctx, c)
		return boards, nil, 0, err
	}
	items, err := loadSeedItems(seedPath)
	if err != nil {
		return nil, nil, 0, err
	}
	tokens := make([]string, len(items))
	for i, it := range items {
		tokens[i] = it.Board
	}
	var boards []string
	if r, ok := p.(seedResolver); ok {
		boards, failed = resolveSeeds(ctx, r, c, tokens)
	} else {
		boards = mapSeeds(p, tokens)
	}
	expected = make(map[string]expectation)
	for i, b := range boards {
		if b == "" {
			continue // a seed that names no board on this platform
		}
		kept = append(kept, b)
		if items[i].Company != "" || items[i].ExpectID != "" {
			expected[b] = expectation{company: items[i].Company, postingID: items[i].ExpectID}
		}
	}
	if failed > 0 && len(kept) == 0 {
		return nil, nil, failed, fmt.Errorf("no seed resolved: %d of %d resolutions failed", failed, len(tokens))
	}
	return kept, expected, failed, nil
}

// resolveSeeds maps every token through a seedResolver, one at a time over the run's paced
// client, leaving "" where a token names no board. A failed resolution is logged and skipped
// like a failed probe, and counted.
func resolveSeeds(ctx context.Context, r seedResolver, c httpClient, tokens []string) ([]string, int) {
	boards := make([]string, len(tokens))
	failed := 0
	for i, tok := range tokens {
		b, err := r.resolveSeed(ctx, c, tok)
		if err != nil {
			log.Printf("harvest-boards: resolve seed %s: %v", tok, err)
			failed++
			continue
		}
		boards[i] = b
	}
	log.Printf("harvest-boards: resolved %d seeds, %d failed", len(tokens), failed)
	return boards, failed
}

// probeAll probes every candidate concurrently (bounded), returning the live boards as
// emit-ready entries sorted by board, the number of candidates whose probe errored, and the
// number rejected because the board did not match what the seed expected. A probe error is
// logged and the candidate skipped; the caller fails the run when EVERY probe errored. expected
// supplies what the seed claims about each candidate: the employer it should belong to, which
// gates the board when the platform reports a name and labels it when it reports none
// (chooseCompany), and/or the id of a posting the board should carry. timeout bounds each
// candidate, identity checks included, so one hung board cannot hold the whole run.
// Mismatches are counted apart from failures: a wave of mismatches means the candidates or the
// prober's name extraction are wrong, which the failure count would hide.
func probeAll(ctx context.Context, client httpClient, p prober, candidates []string, expected map[string]expectation, workers int, timeout time.Duration) ([]entry, int, int) {
	sem := make(chan struct{}, workers)
	var (
		mu         sync.Mutex
		kept       []entry
		failures   int
		mismatches int
		wg         sync.WaitGroup
	)
	for _, slug := range candidates {
		wg.Add(1)
		sem <- struct{}{}
		go func(slug string) {
			defer wg.Done()
			defer func() { <-sem }()
			ctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			want := expected[slug]
			var (
				name string
				n    int
				err  error
			)
			if sp, ok := p.(seededProber); ok {
				name, n, err = sp.probeSeeded(ctx, client, slug, want.company)
			} else {
				name, n, err = p.probe(ctx, client, slug)
			}
			if err == nil {
				err = ctx.Err()
			}
			if err != nil {
				log.Printf("harvest-boards: probe %s: %v", slug, err)
				mu.Lock()
				failures++
				mu.Unlock()
				return
			}
			if n == 0 {
				return
			}
			// The board is live. It still has to be the board we were looking for.
			reason, err := mismatchReason(ctx, client, p, slug, name, want)
			// The identity check makes requests of its own under the same deadline. One that
			// ran out (a cancelled context, or a pacer that could not admit the request before
			// it) is a failed probe, never a fallback to the weaker name check.
			if err == nil {
				err = ctx.Err()
			}
			if err != nil {
				log.Printf("harvest-boards: probe %s: identity check: %v", slug, err)
				mu.Lock()
				failures++
				mu.Unlock()
				return
			}
			if reason != "" {
				log.Printf("harvest-boards: %s: %s — skipped", slug, reason)
				mu.Lock()
				mismatches++
				mu.Unlock()
				return
			}
			mu.Lock()
			kept = append(kept, entry{Company: chooseCompany(name, want.company, slug), Board: slug, Jobs: n})
			mu.Unlock()
		}(slug)
	}
	wg.Wait()
	sort.Slice(kept, func(i, j int) bool { return kept[i].Board < kept[j].Board })
	return kept, failures, mismatches
}
