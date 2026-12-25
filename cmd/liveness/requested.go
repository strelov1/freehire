package main

import (
	"context"
	"log"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/worker"
)

// claimRequested leases the queued view-triggered probes for a -requested run. ok=false means
// the run ends now with exit code code: a full run is active, nothing is pending, or the claim
// failed.
//
// The full run's strike and a requested strike must not land minutes apart: that would
// collapse the two-consecutive-reads grace LivenessLockKey protects. So a requested run yields
// to a running full run. The caller's LivenessRequestedLockKey only serializes requested runs
// among themselves; LivenessLockKey is checked here and let go at once.
func claimRequested(ctx context.Context, pool *pgxpool.Pool, queries *db.Queries) (claimed []int64, code int, ok bool) {
	releaseFull, fullFree, err := worker.TryLock(ctx, pool, worker.LivenessLockKey)
	if err != nil {
		log.Printf("liveness lock: %v", err)
		return nil, 1, false
	}
	if !fullFree {
		// TryLock hands back no release func when it did not take the lock.
		log.Print("liveness: a full run is active — -requested exiting without claiming")
		return nil, 0, false
	}
	releaseFull()

	claimed, err = queries.ClaimLivenessProbeRequests(ctx, requestedMax())
	if err != nil {
		log.Printf("liveness: claim requested probes: %v", err)
		return nil, 1, false
	}
	if len(claimed) == 0 {
		log.Print("liveness: no requested probes pending")
		return nil, 0, false
	}
	log.Printf("liveness: claimed %d requested probes", len(claimed))
	return claimed, 0, true
}

// finishRequested ends the run's lease on the jobs it claimed: the judged ones start their
// 6-hour cooldown, and the ones a paced pass never reached (its per-run cap, a refusal) go
// straight back to the queue.
func finishRequested(ctx context.Context, queries *db.Queries, claimed []int64, st *stats) {
	unreached := st.skippedIDs()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if err := queries.FinishLivenessProbeRequests(ctx, db.FinishLivenessProbeRequestsParams{
		Claimed: claimed, Unreached: unreached,
	}); err != nil {
		st.failed.Add(1)
		log.Printf("liveness: finish %d requested probes: %v", len(claimed), err)
		return
	}
	log.Printf("liveness: finished %d requested probes, %d back to the queue", len(claimed), len(unreached))
}
