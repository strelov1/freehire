package main

import (
	"context"
	"fmt"
	"log"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/time/rate"

	"github.com/strelov1/freehire/internal/ingest/rederive"
	"github.com/strelov1/freehire/internal/job/liveness"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/safehttp"
	"github.com/strelov1/freehire/internal/platform/worker"
)

const (
	// repairAttempts is how often a repair asks about one posting. It is more than a run's, which
	// samples a posting left unanswered again later, while a repair passes each one once.
	repairAttempts = 3
	// repairLogEvery is how many postings a repair takes between two progress lines.
	repairLogEvery = 500
)

// repair reopens adzuna postings that were closed without evidence:
//
//   - "probe_expired" on a country site: this worker used to ask www.adzuna.com about every
//     posting, and it answers 404 for one listed on another country's site.
//   - "unseen": the ingest sweep used to close what the crawl stopped listing, which for adzuna
//     says how old a posting is, not that it is gone.
//
// The crawl reads only the newest slice, so nothing else brings these postings back. Each one is
// reopened only when its own page says it is live. Ids run newest first, since the older a close
// the less often its posting is still live, and the log names the id to resume from.
type repair struct {
	route            route
	reason           string
	fromID, beforeID int64
}

func runRepair(r repair) int {
	if err := r.check(); err != nil {
		log.Printf("adzuna-liveness: %v", err)
		return 1
	}
	ctx, _, pool, cleanup, err := worker.Bootstrap(context.Background())
	if err != nil {
		log.Printf("database: %v", err)
		return 1
	}
	defer cleanup()
	return r.run(ctx, pool, direct(safehttp.NewClient(directTimeout)))
}

func (r repair) check() error {
	if r.reason != "probe_expired" && r.reason != "unseen" {
		return fmt.Errorf("-reopen=%q: want probe_expired or unseen", r.reason)
	}
	if r.fromID <= 0 {
		return fmt.Errorf("-reopen needs -from-id")
	}
	return nil
}

// provedGone reports that the close already rests on the posting's own page.
func (r repair) provedGone(pageURL string) bool {
	return r.reason == "probe_expired" && strings.HasPrefix(pageURL, "https://www.adzuna.com/")
}

func (r repair) run(ctx context.Context, pool *pgxpool.Pool, get getter) int {
	did := repairTally{resume: r.beforeID}
	err := r.scan(ctx, pool, get, &did)
	log.Printf("adzuna-liveness: reopen %s: %s", r.reason, did)
	if err != nil {
		log.Printf("adzuna-liveness: reopen %s stopped: %v", r.reason, err)
		return 1
	}
	if did.unanswered > 0 && did.reopened+did.closed == 0 {
		log.Printf("adzuna-liveness: reopen %s: no probe got a verdict", r.reason)
		return 1
	}
	return 0
}

// scan takes the closed postings one at a time, because a repair runs for hours: a company blocked
// or a posting moderated in the meantime must be seen before its turn comes.
func (r repair) scan(ctx context.Context, pool *pgxpool.Pool, get getter, did *repairTally) error {
	pace := rate.NewLimiter(rate.Every(r.route.interval), 1)
	before := r.beforeID
	for taken := 1; ; taken++ {
		j, found, err := r.next(ctx, pool, r.fromID, before)
		if err != nil || !found {
			return err
		}
		if err := r.recheck(ctx, pool, pace, get, j, did); err != nil {
			return err
		}
		before = j.ID
		if did.silent == 0 {
			did.resume = before
		}
		if taken%repairLogEvery == 0 {
			log.Printf("adzuna-liveness: reopen %s: %s", r.reason, did)
		}
	}
}

// next returns the newest posting this repair may still reopen among the ids from..before.
func (r repair) next(ctx context.Context, pool *pgxpool.Pool, from, before int64) (db.ListClosedJobsByReasonRow, bool, error) {
	rows, err := db.New(pool).ListClosedJobsByReason(ctx, db.ListClosedJobsByReasonParams{
		Source: r.route.source, ClosedReason: r.reason, FromID: from, BeforeID: before, MaxRows: 1,
	})
	if err != nil || len(rows) == 0 {
		return db.ListClosedJobsByReasonRow{}, false, err
	}
	return rows[0], true, nil
}

// repairTally counts what a repair did; silent is how many postings in a row went unanswered.
type repairTally struct {
	reopened, closed, unanswered, silent int
	// resume is the id a repair cut short goes on from. It stays above the postings a refusing
	// source left unanswered in a row, so they are asked about again, but not above one unanswered
	// among answered ones: that would repeat hours of probes for a single posting.
	resume int64
}

func (t repairTally) String() string {
	return fmt.Sprintf("reopened=%d still closed=%d unanswered=%d, resume with -before-id=%d",
		t.reopened, t.closed, t.unanswered, t.resume)
}

// recheck asks about one closed posting and reopens it when its own page calls it live. An error
// ends the repair.
func (r repair) recheck(ctx context.Context, pool *pgxpool.Pool, pace *rate.Limiter, get getter, j db.ListClosedJobsByReasonRow, did *repairTally) error {
	pageURL, ok := r.route.pageURL(j.ExternalID, j.URL)
	if !ok || r.provedGone(pageURL) {
		return nil
	}
	if err := pace.Wait(ctx); err != nil {
		return err
	}
	verdict, _, _ := probe(ctx, get, pageURL, repairAttempts)
	if verdict == liveness.Uncertain {
		did.unanswered++
		did.silent++
		if did.silent >= maxSilent {
			return fmt.Errorf("%d probes in a row went unanswered", did.silent)
		}
		return ctx.Err()
	}
	did.silent = 0
	if verdict == liveness.Expired {
		did.closed++
		return nil
	}
	// Asked again because the probe took a while: its company may be blocked by now.
	_, still, err := r.next(ctx, pool, j.ID, j.ID+1)
	if err != nil {
		return err
	}
	if !still {
		did.closed++
		return nil
	}
	touched, err := rederive.Reopen(ctx, pool, db.TouchJobParams{Source: r.route.source, ExternalID: j.ExternalID})
	if err != nil {
		return fmt.Errorf("reopen %s: %w", j.PublicSlug, err)
	}
	if touched.Reopened {
		did.reopened++
	} else {
		did.closed++ // its stored application deadline has passed
	}
	return nil
}
