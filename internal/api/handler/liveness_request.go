package handler

import (
	"context"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/strelov1/freehire/internal/api/apigen"
	"github.com/strelov1/freehire/internal/identity/auth"
	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/tracerlink"
)

// livenessRequestTimeout bounds the queue write; the response never waits on it.
const livenessRequestTimeout = 2 * time.Second

// livenessRequestSlots caps the queue writes in flight, so a saturated pool is not made worse
// by one goroutine per eligible view. A full gate drops the request: a later view re-queues it.
var livenessRequestSlots = make(chan struct{}, 4)

// livenessRequester is what queueing a probe needs. *db.Queries satisfies it.
type livenessRequester interface {
	RequestLivenessProbe(ctx context.Context, jobID int64) error
}

// livenessProbeEligible reports whether opening job should queue a liveness probe: an open,
// public LinkedIn posting the crawl has not seen for the sweep grace (the cutoff targeted
// liveness mode applies too). Other sources are out of scope.
func livenessProbeEligible(job db.Job, now time.Time) bool {
	return job.Source == "linkedin" &&
		!job.ClosedAt.Valid &&
		!job.IsPrivate &&
		job.LastSeenAt.Valid &&
		job.LastSeenAt.Time.Before(now.Add(-sources.DefaultSweepGrace))
}

// requestLivenessProbe queues job for a probe by `cmd/liveness -requested` when it is eligible.
// Best-effort and non-blocking: the write runs in its own goroutine, detached from the request,
// on a short deadline, and its failure is swallowed. The API never probes LinkedIn itself.
// At most cap(livenessRequestSlots) writes run at once; beyond that the request is dropped.
// The returned channel closes when the write finishes (nil when nothing was queued or dropped); callers
// in handlers ignore it.
func requestLivenessProbe(q livenessRequester, job db.Job, now time.Time) <-chan struct{} {
	if !livenessProbeEligible(job, now) {
		return nil
	}
	select {
	case livenessRequestSlots <- struct{}{}:
	default:
		return nil
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() { <-livenessRequestSlots }()
		ctx, cancel := context.WithTimeout(context.Background(), livenessRequestTimeout)
		defer cancel()
		_ = q.RequestLivenessProbe(ctx, job.ID)
	}()
	return done
}

// humanClientKey is the fasthttp user value markHumanClient sets: true when the request's user
// agent is not a known bot. The contract handler reads it through RequestCtx.Value, as
// agentViews' scope is read. Absent reads as a bot, so a route mounted without the middleware
// queues nothing.
type humanClientKey struct{}

// markHumanClient records whether the caller looks like a person on the job page. The bot test
// is tracerlink's, the site's one list; the method is passed as GET because Classify counts any
// other method as automated, and the beacon is a POST by design. An empty user agent is a bot. A
// cross-site request is not counted either: another site could make its visitors' browsers send
// the beacon for any slug. Neither case changes the 204.
func markHumanClient(c *fiber.Ctx) error {
	human := c.Get("Sec-Fetch-Site") != "cross-site" &&
		!tracerlink.Classify(fiber.MethodGet, c.Get(fiber.HeaderUserAgent)).IsBot
	c.Context().SetUserValue(humanClientKey{}, human)
	return c.Next()
}

// isHumanClient reports what markHumanClient recorded for the request ctx belongs to.
func isHumanClient(ctx context.Context) bool {
	human, _ := ctx.Value(humanClientKey{}).(bool)
	return human
}

// livenessViewStore is what the job page's beacon needs: resolve the slug and queue a probe.
// *db.Queries satisfies it.
type livenessViewStore interface {
	jobSlugReader
	livenessRequester
}

// MarkJobViewed is the job page's beacon, POST /jobs/{slug}/viewed, sent by the browser after
// hydration. A person's view queues an eligible posting for a liveness probe; a bot's does not.
// It answers 204 whatever happens (an unknown, private or ineligible slug, a failed lookup, a
// bot), so it never fails the page and tells nothing about a job.
func (h *jobsHandlers) MarkJobViewed(ctx context.Context, params apigen.MarkJobViewedParams) error {
	var store livenessViewStore = h.queries
	if h.views != nil {
		store = h.views
	}
	markJobViewed(ctx, store, params.Slug, time.Now())
	return nil
}

// markJobViewed queues the job slug names for a probe when the caller is a person and may see
// the job. The returned channel is requestLivenessProbe's: nil when nothing was queued.
func markJobViewed(ctx context.Context, store livenessViewStore, slug string, now time.Time) <-chan struct{} {
	if !isHumanClient(ctx) {
		return nil
	}
	job, err := jobBySlugOrCode(ctx, store, slug)
	if err != nil {
		return nil
	}
	callerID, signedIn := auth.UserIDFromContext(ctx)
	if jobVisibleToCaller(job, callerID, signedIn) != nil {
		return nil
	}
	return requestLivenessProbe(store, job, now)
}
