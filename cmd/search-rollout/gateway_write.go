package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/search/rollout"
)

// Writes go to one release, fenced and recorded.

// write forwards one mutation to the writer, or to a standby for its builder and
// follower, holding off ownership changes until the engine answers.
func (g *gateway) write(w http.ResponseWriter, r *http.Request, target, path string, raw, plain []byte) {
	if path == "/fence" {
		writeError(w, http.StatusForbidden, "invalid_request", "only the coordinator fences engines")
		return
	}
	op, opErr := classify(r.Method, path, r.URL.RawQuery, plain)
	timeout := writeTimeout
	if op.kind == "swap" || op.kind == "publish" {
		timeout = swapTimeout
	}
	// A dropped client must not release the lock while the engine still works.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), timeout)
	defer cancel()
	unavailable := func(err error) {
		log.Printf("search-rollout: write: %v", err)
		writeError(w, http.StatusServiceUnavailable, "internal", "SearchDB rollout unavailable")
	}
	refused := func(err error) { writeError(w, http.StatusConflict, "stale_write", err.Error()) }
	// A build that will not be recorded; the build tool shows only the status.
	unrecorded := func(release string, err error) {
		log.Printf("search-rollout: %s: build not recorded: %v", release, err) //nolint:gosec // a checked release name
		refused(err)
	}
	// One connection for the lock and every statement: a second one from the
	// same pool might never come while writes hold them all.
	conn, err := g.writes.Acquire(ctx)
	if err != nil {
		unavailable(err)
		return
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock_shared(hashtextextended($1,0))", rollout.WriteLock); err != nil {
		unavailable(err)
		return
	}
	defer unlockWrites(conn)
	state, err := rollout.Load(ctx, conn)
	if err != nil {
		unavailable(err)
		return
	}
	if state.Detached {
		// A 503, not a refusal: a drain keeps its queue entries instead of
		// counting attempts against them.
		writeError(w, http.StatusServiceUnavailable, "internal", "SearchDB was detached: write to the engine, or run init again")
		return
	}
	header := r.Header.Clone()
	header.Del(rollout.FenceHeader)
	header.Del(rollout.UnfencedHeader)
	release := target
	// The writer's fence token; 0 while producers may write around the gateway.
	var fence uint64
	if target == "" {
		release = state.Writer
		if state.Phase == rollout.Promoting {
			writeError(w, http.StatusServiceUnavailable, "internal", "SearchDB ownership is changing; retry")
			return
		}
		from := producer{release: r.Header.Get(rollout.ReleaseHeader)}
		if value := r.Header.Get(rollout.EpochHeader); value != "" {
			if from.epoch, err = strconv.ParseInt(value, 10, 64); err != nil || from.epoch <= 0 {
				refused(errors.New("invalid writer epoch"))
				return
			}
		}
		if opErr != nil {
			if state.Active() {
				refused(fmt.Errorf("refused during a SearchDB upgrade: %w", opErr))
				return
			}
			op = operation{}
		}
		if state.Active() {
			if err := affected(&op, r.Header.Get("Content-Type"), plain); err != nil {
				refused(fmt.Errorf("refused during a SearchDB upgrade: %w", err))
				return
			}
		}
		if err := allowWriter(state, from, op); err != nil {
			refused(err)
			return
		}
		if state.Active() {
			// Committed before forwarding: the standby rebuilds these jobs from PostgreSQL.
			if err := rollout.Mark(ctx, conn, op.ids, op.kind == "delete", release); err != nil {
				unavailable(err)
				return
			}
		}
		if state.Fenced {
			fence = rollout.WriterToken(state.Epoch, state.WriteGeneration)
			header.Set(rollout.FenceHeader, strconv.FormatUint(fence, 10))
		} else {
			// Refused after a detach, however long it was delayed on the way.
			header.Set(rollout.UnfencedHeader, strconv.FormatUint(rollout.EpochToken(state.Epoch), 10))
		}
	} else {
		if opErr != nil {
			refused(opErr)
			return
		}
		targets, err := rollout.Targets(ctx, conn)
		if err != nil {
			unavailable(err)
			return
		}
		supplied := r.Header.Get(rollout.FenceHeader)
		if err := allowStandby(state, release, targets[release], op, supplied != ""); err != nil {
			refused(err)
			return
		}
		// A builder writes next to the follower: admit it anywhere in this epoch.
		token := rollout.EpochToken(state.Epoch)
		if supplied != "" {
			if token, err = strconv.ParseUint(supplied, 10, 64); err != nil || token>>32 != uint64(state.Epoch) { //nolint:gosec // an epoch counter, never negative
				refused(errors.New("standby token is from another epoch"))
				return
			}
		}
		header.Set(rollout.FenceHeader, strconv.FormatUint(token, 10))
		// A build on a restored copy is refused as it starts, not hours later.
		if op.kind == "create" {
			asking, cancel := context.WithTimeout(ctx, capsTimeout)
			caps, err := g.engines[release].Capabilities(asking)
			cancel()
			if err == nil {
				err = forgetCopy(ctx, conn, release, targets[release], caps)
			}
			switch {
			case errors.Is(err, errRestored):
				unrecorded(release, err)
				return
			case err != nil:
				unavailable(err)
				return
			}
		}
		if op.kind == "create" && op.index == "jobs_rebuild" {
			// The follower must stop writing the index this build will replace.
			if _, err := conn.Exec(ctx, "UPDATE searchdb_target SET built=false, builds=builds+1, attested_epoch=0 WHERE release=$1", release); err != nil {
				unavailable(err)
				return
			}
		}
	}
	// A full write is recorded until its outcome is known (hidden.go).
	var documents []int64
	var recorded int64
	if target == "" && (op.index == "jobs" || op.index == "jobs_rebuild") && (op.kind == "replace" || op.kind == "merge") {
		if documents = op.ids; len(documents) == 0 {
			// Unread while idle and for a build; a write naming no readable IDs brings none back.
			documents, _ = documentIDs(r.Header.Get("Content-Type"), plain)
		}
	}
	if len(documents) > 0 {
		recorded = g.begin()
		defer g.finished(recorded)
		if err := g.record(ctx, conn, recorded, release, fence, documents); err != nil {
			g.unsettled(recorded) // never sent, yet the record may have committed
			unavailable(err)
			return
		}
	}
	engineCtx, done := g.interruptible(ctx, state)
	defer done()
	// A build is recorded only if the process that took it is the one that
	// answers after: another one may hold a copy from before it.
	var builder string
	if target != "" && (op.kind == "swap" || op.kind == "publish") {
		asking, cancel := context.WithTimeout(engineCtx, capsTimeout)
		caps, err := g.engines[release].Capabilities(asking)
		cancel()
		if err != nil {
			unavailable(err)
			return
		}
		builder = caps.Instance
	}
	result, err := g.call(engineCtx, release, r.Method, path, r.URL.RawQuery, header, raw)
	// A barrier raises the writer's token without waiting for writes on their
	// way. One refused as stale was not applied and goes again with the new one.
	for range 2 {
		if err != nil || result.status != http.StatusConflict || fence == 0 {
			break
		}
		current, loadErr := rollout.Load(ctx, conn)
		if loadErr != nil || current.Epoch != state.Epoch || current.WriteGeneration == state.WriteGeneration {
			break
		}
		state, fence = current, rollout.WriterToken(current.Epoch, current.WriteGeneration)
		header.Set(rollout.FenceHeader, strconv.FormatUint(fence, 10))
		// The record must carry the token the write goes with: a barrier compares them.
		if recorded != 0 {
			if recordErr := g.record(ctx, conn, recorded, release, fence, documents); recordErr != nil {
				log.Printf("search-rollout: %v", recordErr)
				break
			}
		}
		result, err = g.call(engineCtx, release, r.Method, path, r.URL.RawQuery, header, raw)
	}
	// An answer from the engine means nothing of the write is on its way; a
	// proxy's 502 or 504 does not.
	if recorded != 0 && err == nil && result.status != http.StatusBadGateway && result.status != http.StatusGatewayTimeout {
		if err := g.settle(ctx, conn, recorded, viewMaxAge); err != nil {
			log.Printf("search-rollout: %v", err)
			g.unsettled(recorded) // fenceOff tries again
		}
	}
	if target == "" && state.Active() && (err != nil || !result.ok()) {
		// The writer may not hold it; rebuild it there too once it stands by.
		marking, cancel := context.WithTimeout(context.WithoutCancel(ctx), viewMaxAge)
		defer cancel()
		if err := rollout.Mark(marking, conn, op.ids, op.kind == "delete", ""); err != nil {
			log.Printf("search-rollout: mark a failed write: %v", err)
		}
	}
	if err != nil {
		// The engine may or may not have applied it. The producer retries with
		// a newer token, which fences this attempt.
		writeError(w, http.StatusBadGateway, "internal", "SearchDB write outcome unknown")
		return
	}
	if (op.kind == "swap" || op.kind == "publish") && result.ok() {
		switch err := g.keepBuild(ctx, conn, release, builder, op, result.body); {
		case errors.Is(err, errRestarted) || errors.Is(err, errRestored):
			unrecorded(release, err)
			return
		case err != nil:
			unavailable(err)
			return
		}
	}
	if result.ok() {
		result.body = g.encodeTask(release, result.body, "taskUid")
	}
	writeReply(w, release, result)
}

// unlockWrites releases the shared write lock. A connection that cannot is
// closed, and the server drops the lock with the session.
func unlockWrites(conn *pgxpool.Conn) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_unlock_shared(hashtextextended($1,0))", rollout.WriteLock); err != nil {
		_ = conn.Conn().Close(ctx)
	}
}

// interruptible cancels an engine call admitted before a rollback asked writes
// to stop: a hung engine would otherwise hold the write lock.
func (g *gateway) interruptible(ctx context.Context, admitted rollout.State) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	if !admitted.Active() || admitted.Interrupt {
		return ctx, cancel
	}
	go func() {
		tick := time.NewTicker(g.options.refresh)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if v := g.view.Load(); v != nil && v.state.Interrupt && v.state.Epoch == admitted.Epoch {
					cancel()
					return
				}
			}
		}
	}()
	return ctx, cancel
}

// abandonable lets a rollback drop a producer's control read of the writer it
// leaves, so a drain stuck on a hung engine releases the queues.
func (g *gateway) abandonable(ctx context.Context, release string) (context.Context, context.CancelFunc) {
	v := g.view.Load()
	if v == nil || v.state.Writer != release {
		return context.WithCancel(ctx)
	}
	if v.state.Interrupt {
		ctx, cancel := context.WithCancel(ctx)
		cancel()
		return ctx, cancel
	}
	return g.interruptible(ctx, v.state)
}

var (
	errRestarted = errors.New("the standby restarted during the build: repeat it")
	errRestored  = errors.New("the standby runs a restored copy of its state: start it empty and repeat the build")
)

// keepBuild records a build the engine already serves, trying again past a blip:
// without the record the whole load has to be repeated. builder is the standby's
// engine process that took it, "" on the writer.
func (g *gateway) keepBuild(ctx context.Context, q rollout.Querier, release, builder string, op operation, body []byte) error {
	err := g.recordBuild(ctx, q, release, builder, op, body)
	if err == nil || op.kind != "publish" {
		return err
	}
	patient, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()
	for err != nil && !errors.Is(err, errRestarted) && !errors.Is(err, errRestored) {
		log.Printf("search-rollout: record the build, trying again: %v", err)
		select {
		case <-patient.Done():
			return err
		case <-time.After(time.Second):
		}
		// The connection that failed may be gone; any of the pool's will do.
		err = g.recordBuild(patient, g.pool, release, builder, op, body)
	}
	return err
}

// recordBuild stamps a release whose collection was just replaced by a new build.
func (g *gateway) recordBuild(ctx context.Context, q rollout.Querier, release, builder string, op operation, body []byte) error {
	// A swap answers with a task; a publication answers once it is done.
	if op.kind == "swap" {
		if ok, err := g.succeeded(ctx, release, body); err != nil || !ok {
			return err
		}
	}
	collection := op.swapped
	column := map[string]string{"companies": "companies_built_at", "suggestions": "suggestions_built_at"}[collection]
	if builder == "" {
		if column == "" {
			return nil
		}
		_, err := q.Exec(ctx, "UPDATE searchdb_target SET "+column+"=clock_timestamp() WHERE release=$1", release)
		return err
	}
	// Record which state was built, so a later wipe or restore is noticed. The
	// record is read before the engine is asked, or what the follower confirmed
	// meanwhile would look lost.
	targets, err := rollout.Targets(ctx, q)
	if err != nil {
		return err
	}
	caps, err := g.engines[release].Capabilities(ctx)
	if err != nil {
		return err
	}
	if caps.Instance != builder {
		return errRestarted
	}
	t := targets[release]
	if err := forgetCopy(ctx, q, release, t, caps); err != nil {
		return err
	}
	// A state replaced since it was last recorded holds none of the builds
	// recorded on it; recording this one must not hide that.
	if t.Lost(caps) {
		if _, err := q.Exec(ctx, "UPDATE searchdb_target SET "+rollout.ForgetBuilds+", state_tasks=0 WHERE release=$1", release); err != nil {
			return err
		}
	}
	set := column + "=clock_timestamp()"
	if collection == "jobs" {
		set = "built=true, builds=builds+1, error='', attested_epoch=0, " + rollout.ResetAudit
	}
	_, err = q.Exec(ctx, "UPDATE searchdb_target SET "+set+", state_id=$2, state_instance=$3, "+
		"state_tasks=GREATEST(state_tasks, $4) WHERE release=$1", release, caps.State.ID, caps.Instance, caps.State.Tasks)
	return err
}

// forgetCopy drops the builds recorded on a standby that runs a restored copy
// of its state and returns errRestored: nothing more is recorded on a copy, as
// the original would pass for it.
func forgetCopy(ctx context.Context, q rollout.Querier, release string, t rollout.Target, caps rollout.Capabilities) error {
	if !t.Restored(caps) {
		return nil
	}
	if _, err := q.Exec(ctx, "UPDATE searchdb_target SET "+rollout.ForgetBuilds+" WHERE release=$1", release); err != nil {
		return err
	}
	return errRestored
}

// succeeded reports whether the task an engine accepted did its work.
func (g *gateway) succeeded(ctx context.Context, release string, body []byte) (bool, error) {
	var accepted struct {
		UID int64 `json:"taskUid"`
	}
	if err := json.Unmarshal(body, &accepted); err != nil {
		return false, err
	}
	result, err := g.call(ctx, release, http.MethodGet, "/tasks/"+strconv.FormatInt(accepted.UID, 10), "", http.Header{}, nil)
	if err != nil {
		return false, err
	}
	var task struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(result.body, &task); err != nil {
		return false, err
	}
	return task.Status == "succeeded", nil
}
