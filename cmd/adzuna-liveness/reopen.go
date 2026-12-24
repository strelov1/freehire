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

// repairPage is how many closed postings a repair reads from the database at once.
const repairPage = 500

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
	queries := db.New(pool)
	pace := rate.NewLimiter(rate.Every(r.route.interval), 1)
	var did repairTally
	// resume trails before by the postings still waiting for an answer, so a run the source cut
	// short asks about them again.
	before, resume := r.beforeID, r.beforeID
	for {
		jobs, err := queries.ListClosedJobsByReason(ctx, db.ListClosedJobsByReasonParams{
			Source: r.route.source, ClosedReason: r.reason, FromID: r.fromID, BeforeID: before, MaxRows: repairPage,
		})
		for _, j := range jobs {
			if err = r.recheck(ctx, pool, pace, get, j, &did); err != nil {
				break
			}
			before = j.ID
			if did.silent == 0 {
				resume = before
			}
		}
		log.Printf("adzuna-liveness: reopen %s: reopened=%d gone=%d unanswered=%d, resume with -before-id=%d",
			r.reason, did.reopened, did.gone, did.unanswered, resume)
		if err != nil {
			log.Printf("adzuna-liveness: reopen %s stopped: %v", r.reason, err)
			return 1
		}
		if len(jobs) < repairPage {
			return 0
		}
	}
}

// repairTally counts what a repair did; silent is how many probes in a row went unanswered.
type repairTally struct {
	reopened, gone, unanswered, silent int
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
	verdict, _, _ := probe(ctx, get, pageURL, r.route.attempts)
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
		did.gone++
		return nil
	}
	if _, err := rederive.Reopen(ctx, pool, db.TouchJobParams{Source: r.route.source, ExternalID: j.ExternalID}); err != nil {
		return fmt.Errorf("reopen %s: %w", j.PublicSlug, err)
	}
	did.reopened++
	return nil
}
