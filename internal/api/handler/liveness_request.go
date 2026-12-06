package handler

import (
	"context"
	"time"

	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/platform/db"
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
