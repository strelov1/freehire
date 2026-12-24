// Command adzuna-liveness closes postings that an aggregator (adzuna, wellfound) has taken
// down when the crawl cannot settle them. It is a run-once-and-exit worker: per source, sample
// open postings the crawl has stopped listing, ask the source's own page about each, and close
// the ones it says are gone. It began with adzuna alone and kept the name; the binary and its
// crawl-host unit are deployed under it.
//
// Nothing else closes these rows: the ingest sweep closes only what a crawl proves unseen.
//
//   - Adzuna's feed is far deeper than the crawl's request budget, so most of the open
//     catalogue is unseen whether live or not, and Adzuna keeps postings far longer than any
//     sane age guess. The sweep and cmd/liveness both leave it to this worker.
//   - Wellfound is crawled as role slices and swept by company, so a posting whose company
//     has left every slice is never in a run's scope again (job-lifecycle.md (1)).
//
// The evidence is the source's own page answering 404/410 for a removed posting; see classify.
// Adzuna's page answers a plain request that keeps the stored link's query. Wellfound answers
// 403 to any plain request, so it is asked through the Scrapling fetch service.
//
// It is not part of cmd/liveness because the Scrapling service listens on loopback on the
// crawl host, while cmd/liveness runs on the database host and holds a single-flight advisory
// lock a second instance would collide with.
//
// A run without SCRAPLING_FETCH_URL is a no-op that never opens the pool, since only the crawl
// host sets it. That stops both sources, so it is not a rollback: their removed postings stay
// open until the worker runs again. It exits non-zero when a verdict could not be written, or
// when a source answered none of its probes, because a refusal must not look like a quiet run.
//
// -reopen is a separate one-off mode that undoes closes which proved nothing; see repair.
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"math"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/time/rate"

	"github.com/strelov1/freehire/internal/job/liveness"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/pgconv"
	"github.com/strelov1/freehire/internal/platform/safehttp"
	"github.com/strelov1/freehire/internal/platform/scraplingfetch"
	"github.com/strelov1/freehire/internal/platform/worker"
)

const (
	// unseenFor is how long the crawl must have stopped listing a posting before it is worth
	// asking about. Short on purpose: the source's answer is evidence, not a guess, so there is
	// no need to wait out the sweep's 14-day window.
	unseenFor = 3 * 24 * time.Hour
	// closeThreshold is 1, where cmd/liveness waits for two expired reads: a 404/410 here is the
	// source stating its own posting is gone. It must be the posting's own page that says so,
	// because nothing undoes a wrong close: the crawl reads only the newest slice and will not
	// list the posting again.
	closeThreshold = 1
	// fetchTimeout bounds one request through the service, rotating-proxy retries included;
	// directTimeout bounds one plain request.
	fetchTimeout  = 60 * time.Second
	directTimeout = 20 * time.Second
	// maxSilent ends a pass after this many probes in a row without an answer: the source is
	// refusing us, and the rest of the sample would be spent learning the same thing.
	maxSilent = 25
)

// route is how one source is asked about its postings.
type route struct {
	source string
	// pageURL builds the page to probe from a candidate row, refusing a row it cannot read.
	pageURL func(externalID, url string) (string, bool)
	// direct asks the source itself; otherwise every request goes through the Scrapling service.
	direct bool
	// attempts bounds how often one posting is asked about, each time from another exit IP when
	// proxied.
	attempts int
	// interval spaces the starts of consecutive probes; zero starts one as soon as the last ends.
	interval time.Duration
	// maxEnv names the knob bounding how many postings one run samples; defaultMax is its
	// default.
	maxEnv     string
	defaultMax int32
}

// adzuna is asked directly: 217 of 217 plain requests that kept the stored link's query were
// answered from the crawl host at this pace (2026-12-24), where the rotating proxy got nothing
// for half of every day. A posting left unanswered waits for a later run.
var adzuna = route{
	source:   "adzuna",
	pageURL:  adzunaPageURL,
	direct:   true,
	attempts: 1,
	interval: 700 * time.Millisecond,
	maxEnv:   "ADZUNA_LIVENESS_MAX_PER_RUN",
	// About 25 minutes' work at the interval above.
	defaultMax: 2000,
}

var routes = []route{
	adzuna,
	{
		source:  "wellfound",
		pageURL: wellfoundPageURL,
		// Retries only absorb a transient refusal of one exit IP.
		attempts:   3,
		maxEnv:     "WELLFOUND_LIVENESS_MAX_PER_RUN",
		defaultMax: 1000,
	},
}

func main() {
	worker.Main(run)
}

func run() int {
	reopen := flag.String("reopen", "", "one-off repair: ask again about the adzuna postings closed for this reason (probe_expired or unseen) and reopen the live ones")
	fromID := flag.Int64("from-id", 0, "with -reopen: the lowest job id to ask about (required)")
	beforeID := flag.Int64("before-id", math.MaxInt64, "with -reopen: ask only about ids below this one, to resume a run")
	flag.Parse()
	if *reopen != "" {
		return runRepair(repair{route: adzuna, reason: *reopen, fromID: *fromID, beforeID: *beforeID})
	}

	rawURL := strings.TrimSpace(os.Getenv("SCRAPLING_FETCH_URL"))
	if rawURL == "" {
		log.Print("adzuna-liveness: SCRAPLING_FETCH_URL is not set — nothing to do")
		return worker.Skip("SCRAPLING_FETCH_URL")
	}
	tr, err := scraplingfetch.New(scraplingfetch.Config{
		URL:   rawURL,
		Token: strings.TrimSpace(os.Getenv("SCRAPLING_FETCH_TOKEN")),
	}, scraplingfetch.ModeHTTP, true, fetchTimeout)
	if err != nil {
		log.Printf("config: %v", err)
		return 1
	}
	maxPerRun := make([]int32, len(routes))
	for i, r := range routes {
		if maxPerRun[i], err = worker.EnvInt32(r.maxEnv, r.defaultMax); err != nil {
			log.Printf("config: %v", err)
			return 1
		}
	}

	ctx, _, pool, cleanup, err := worker.Bootstrap(context.Background())
	if err != nil {
		log.Printf("database: %v", err)
		return 1
	}
	defer cleanup()
	queries := db.New(pool)
	plain := direct(safehttp.NewClient(directTimeout))
	viaService := proxied(&http.Client{Transport: tr})

	// The sources are different sites, so their passes run side by side.
	failed := make([]int, len(routes))
	var wg sync.WaitGroup
	for i, r := range routes {
		get := viaService
		if r.direct {
			get = plain
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			failed[i] = r.run(ctx, queries, get, maxPerRun[i])
		}()
	}
	wg.Wait()

	total := 0
	for _, f := range failed {
		total += f
	}
	return worker.ExitCode(total, 0)
}

// store is what a pass reads and writes through; narrow so a test can drive a pass without a
// database.
type store interface {
	SelectScraplingLivenessCandidates(ctx context.Context, arg db.SelectScraplingLivenessCandidatesParams) ([]db.SelectScraplingLivenessCandidatesRow, error)
	MarkLivenessExpired(ctx context.Context, arg db.MarkLivenessExpiredParams) (db.MarkLivenessExpiredRow, error)
	ResetLivenessStrikes(ctx context.Context, id int64) error
}

// run probes one sample of the route's source and returns how many failures the run must report:
// verdicts it could not write, plus one when the source answered nothing at all. It asks about
// one posting at a time: both sources share an exit IP with their crawl, and Wellfound's edge
// punishes concurrent requests.
func (r route) run(ctx context.Context, queries store, get getter, maxRows int32) int {
	cutoff := pgconv.Instant(time.Now().Add(-unseenFor))
	candidates, err := queries.SelectScraplingLivenessCandidates(ctx, db.SelectScraplingLivenessCandidatesParams{
		Source:  r.source,
		Cutoff:  cutoff,
		MaxRows: maxRows,
	})
	if err != nil {
		log.Printf("%s-liveness: select candidates: %v", r.source, err)
		return 1
	}
	log.Printf("%s-liveness: probing %d postings unseen for %s", r.source, len(candidates), unseenFor)

	var st stats
	pace := rate.NewLimiter(rate.Every(r.interval), 1)
	for _, c := range candidates {
		if st.silent >= maxSilent || pace.Wait(ctx) != nil {
			break
		}
		st.judge(ctx, queries, get, r, cutoff, c)
	}

	log.Printf("%s-liveness done: probed=%d closed=%d live=%d unanswered=%d failed=%d", r.source,
		st.probed, st.closed, st.live, st.unanswered, st.failed)
	if st.silent >= maxSilent {
		log.Printf("%s-liveness: stopped after %d probes in a row went unanswered", r.source, st.silent)
	}
	if len(candidates) > 0 && st.answered == 0 {
		st.failed++
	}
	return st.failed
}

// stats counts what one source's pass did.
type stats struct {
	probed, closed, live, unanswered, failed int
	// answered is how many probes got a verdict; silent is how many in a row have not.
	answered, silent int
}

// judge probes one candidate and writes the verdict. cutoff is the staleness bound the
// candidate was selected by: the close repeats it, so a posting the crawl listed again while
// the probe was in flight is left alone.
func (s *stats) judge(ctx context.Context, queries store, get getter, r route, cutoff pgtype.Timestamptz, c db.SelectScraplingLivenessCandidatesRow) {
	url, ok := r.pageURL(c.ExternalID, c.URL)
	if !ok {
		s.unanswered++
		log.Printf("%s-liveness: %s has a posting this worker cannot read (%q, %q)", r.source, c.PublicSlug, c.ExternalID, c.URL)
		return
	}
	s.probed++
	verdict, tries, err := probe(ctx, get, url, r.attempts)
	if verdict != liveness.Uncertain {
		s.answered++
		s.silent = 0
	}
	switch verdict {
	case liveness.Expired:
		res, err := queries.MarkLivenessExpired(ctx, db.MarkLivenessExpiredParams{
			ID: c.ID, Threshold: closeThreshold, SeenBefore: cutoff,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			// The crawl listed it again after the select: that read is newer than the probe's.
			s.live++
			log.Printf("%s-liveness: %s re-listed by the crawl while probed, left open", r.source, c.PublicSlug)
			return
		}
		if err != nil {
			s.failed++
			log.Printf("%s-liveness: close %s: %v", r.source, c.PublicSlug, err)
			return
		}
		if res.ClosedAt.Valid {
			s.closed++
			log.Printf("%s-liveness: closed %s (gone at the source, attempt %d)", r.source, c.PublicSlug, tries)
		}
	case liveness.Live:
		s.live++
		if c.LivenessStrikes != 0 {
			if err := queries.ResetLivenessStrikes(ctx, c.ID); err != nil {
				s.failed++
				log.Printf("%s-liveness: reset %s: %v", r.source, c.PublicSlug, err)
			}
		}
	case liveness.Uncertain:
		fallthrough
	default:
		// A refusal, or the source unreachable: leave the row for a later sample.
		s.unanswered++
		s.silent++
		if err != nil && ctx.Err() == nil {
			log.Printf("%s-liveness: %s unanswered after %d attempts: %v", r.source, c.PublicSlug, tries, err)
		}
	}
}
