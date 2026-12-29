package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/pgerr"
	"github.com/strelov1/freehire/internal/search/rollout"
)

// coordinator changes ownership. Every change is a compare-and-swap on the
// rollout row, so rerunning a command after an unknown outcome is safe.
type coordinator struct {
	pool      *pgxpool.Pool
	manifest  rollout.Manifest
	out       io.Writer
	heartbeat time.Duration
	// hook lets tests interrupt a handoff between its durable steps.
	hook func(point string) error
}

func (c *coordinator) at(point string) error {
	if c.hook == nil {
		return nil
	}
	return c.hook(point)
}

func (c *coordinator) logf(format string, args ...any) {
	_, _ = fmt.Fprintf(c.out, format+"\n", args...)
}

// update runs one serialized change of the rollout state. A change that loses a
// deadlock to a crawler queueing work runs again.
func (c *coordinator) update(ctx context.Context, change func(tx pgx.Tx) error) error {
	for attempt := 1; ; attempt++ {
		err := pgx.BeginFunc(ctx, c.pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", rollout.CoordinatorLock); err != nil {
				return err
			}
			return change(tx)
		})
		if attempt < 3 && pgerr.IsDeadlock(err) {
			continue
		}
		return err
	}
}

var errChanged = errors.New("rollout state changed concurrently; inspect status before retrying")

// swapState applies assignments only if no routing or step changed since state
// was read, and returns the new revision.
func swapState(ctx context.Context, tx pgx.Tx, state rollout.State, assignments string, args ...any) (int64, error) {
	args = append(args, state.Revision)
	var revision int64
	err := tx.QueryRow(ctx, fmt.Sprintf("UPDATE searchdb_rollout SET %s WHERE singleton AND revision=$%d RETURNING revision",
		assignments, len(args)), args...).Scan(&revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, errChanged
	}
	return revision, err
}

// unchanged locks the rollout row until tx ends and refuses to act on a state
// read before another change.
func unchanged(ctx context.Context, tx pgx.Tx, seen rollout.State) (rollout.State, error) {
	state, err := rollout.LoadForUpdate(ctx, tx)
	if err == nil && state.Revision != seen.Revision {
		err = errChanged
	}
	return state, err
}

func (c *coordinator) init(ctx context.Context, writer string) error {
	if _, err := c.manifest.Release(writer); err != nil {
		return err
	}
	epoch, fenced := c.firstState(ctx, writer)
	return c.update(ctx, func(tx pgx.Tx) error {
		// An idle state moves past what the engine refuses, and after a detach the
		// gateway takes writes again.
		if _, err := tx.Exec(ctx, `INSERT INTO searchdb_rollout(writer, epoch, fenced) VALUES($1,$2,$3)
			ON CONFLICT (singleton) DO UPDATE SET epoch = GREATEST(searchdb_rollout.epoch, excluded.epoch),
				fenced = excluded.fenced, detached = false
			WHERE searchdb_rollout.writer = excluded.writer AND searchdb_rollout.phase = 'idle'
				AND NOT searchdb_rollout.fenced`, writer, epoch, fenced); err != nil {
			return err
		}
		state, err := rollout.Load(ctx, tx)
		if err != nil {
			return err
		}
		if state.Writer != writer {
			return fmt.Errorf("already initialised with writer %q", state.Writer)
		}
		_, err = tx.Exec(ctx, "INSERT INTO searchdb_target(release) VALUES($1) ON CONFLICT DO NOTHING", writer)
		if err == nil {
			c.logf("writer %s epoch %d, phase %s", state.Writer, state.Epoch, state.Phase)
		}
		return err
	})
}

// firstState is where a new rollout state starts: an epoch past whatever the
// writer's engine retired at a detach or still fences with, or it would refuse
// the gateway's writes; and fencing, if it already refuses unfenced ones.
func (c *coordinator) firstState(ctx context.Context, writer string) (epoch int64, fenced bool) {
	var caps rollout.Capabilities
	engine, err := c.manifest.Engine(writer)
	if err == nil {
		asking, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		caps, err = engine.Capabilities(asking)
	}
	if err != nil {
		c.logf("warning: cannot ask %s what a detach retired (%v): if it was ever detached, rerun init once it answers", writer, err)
	}
	return int64(max(caps.Retired, caps.Fence)>>32) + 1, caps.Fence > 0 //nolint:gosec // an epoch counter
}

// prepare registers the candidate for capture before anything copies the source.
func (c *coordinator) prepare(ctx context.Context, candidate string) error {
	state, err := rollout.Load(ctx, c.pool)
	if err != nil {
		return err
	}
	resume := state.Phase == rollout.Preparing && state.Candidate == candidate
	if state.Phase != rollout.Idle && !resume {
		return fmt.Errorf("phase is %s with candidate %q; finish it first", state.Phase, state.Candidate)
	}
	results := check(ctx, c.pool, c.manifest, state.Writer, candidate)
	results.print(c.out)
	if failed := results.failed(); len(failed) > 0 {
		return fmt.Errorf("incompatible releases, nothing changed: %s", strings.Join(failed, "; "))
	}
	// Refused while nothing is fenced yet: the gateway would then write tokens
	// that such an engine refuses.
	for _, release := range []string{candidate, state.Writer} {
		if _, _, err := c.engineAt(ctx, release, state.Epoch); err != nil {
			return fmt.Errorf("fence %s: %w", release, err)
		}
	}
	// From here the gateway fences every write, so engines can refuse producers
	// that reach them without it.
	var fenced int64
	if err := c.update(ctx, func(tx pgx.Tx) error {
		if err := rollout.ExcludeWrites(ctx, tx); err != nil {
			return err
		}
		var err error
		fenced, err = swapState(ctx, tx, state, "fenced=true, detached=false")
		return err
	}); err != nil {
		return err
	}
	// A detach that lifts the fence before the next step moves the revision on.
	state.Revision = fenced
	// The candidate has no producers, so one that hangs here holds up no writes.
	if err := c.fenceEpoch(ctx, candidate, state.Epoch); err != nil {
		return fmt.Errorf("fence %s: %w", candidate, err)
	}
	err = c.update(ctx, func(tx pgx.Tx) error {
		if err := rollout.ExcludeWrites(ctx, tx); err != nil {
			return err
		}
		if _, err := unchanged(ctx, tx, state); err != nil {
			return err
		}
		// Raised under the coordinator lock: a detach cannot come between this
		// fence and the state that says it is up.
		fencing, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if err := c.fenceEpoch(fencing, state.Writer, state.Epoch); err != nil {
			return fmt.Errorf("fence %s: %w", state.Writer, err)
		}
		if err := c.noRebuild(fencing, state.Writer); err != nil {
			return err
		}
		if resume {
			return nil
		}
		if _, err := tx.Exec(ctx, "DELETE FROM searchdb_target WHERE release=$1", candidate); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM searchdb_visibility"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO searchdb_target(release, capture) VALUES($1,true), ($2,true)
			ON CONFLICT (release) DO UPDATE SET capture=true`, state.Writer, candidate); err != nil {
			return err
		}
		_, err := swapState(ctx, tx, state, "candidate=$1, phase='preparing', share=0, stats='{}', stepped_at=clock_timestamp(), "+
			"note='', candidate_proven=false, withdrawn=false", candidate)
		return err
	})
	if err != nil {
		return err
	}
	// A transaction that began before registration may not be captured; wait so
	// that the export below sees it.
	if err := barrier(ctx, c.pool); err != nil {
		return err
	}
	if err := c.update(ctx, func(tx pgx.Tx) error { return sweep(ctx, tx, candidate) }); err != nil {
		return err
	}
	c.logf("capturing changes for %s; build it through the gateway's /r/%s route (see docs/agents/workers/searchdb.md)", candidate, candidate)
	return nil
}

// engineAt connects to release and reads its capabilities, refusing an engine
// that would not take the tokens of epoch: the rollout state is older than it.
func (c *coordinator) engineAt(ctx context.Context, release string, epoch int64) (rollout.Engine, rollout.Capabilities, error) {
	var caps rollout.Capabilities
	engine, err := c.manifest.Engine(release)
	if err == nil {
		caps, err = engine.Capabilities(ctx)
	}
	switch {
	case err != nil:
		return engine, caps, err
	case caps.Fence >= rollout.EpochToken(epoch+1):
		return engine, caps, fencedLater(epoch)
	case caps.Retired >= rollout.EpochToken(epoch):
		return engine, caps, fmt.Errorf("it refuses epoch %d since a detach: the rollout state is older than the engine", epoch)
	}
	return engine, caps, nil
}

// fenceEpoch refuses unfenced and earlier-epoch writes on an engine. Writes of
// this epoch may already have raised its fence higher.
func (c *coordinator) fenceEpoch(ctx context.Context, release string, epoch int64) error {
	engine, caps, err := c.engineAt(ctx, release, epoch)
	if err != nil || caps.Fence >= rollout.EpochToken(epoch) {
		return err
	}
	return engine.Fence(ctx, rollout.EpochToken(epoch))
}

func fencedLater(epoch int64) error {
	return fmt.Errorf("it is fenced for a later epoch than %d: the rollout state is older than the engine", epoch)
}

// noRebuild refuses a writer that holds a rebuilt jobs index not live yet: the
// writer cannot publish it during the upgrade, and the standby would not learn of it.
func (c *coordinator) noRebuild(ctx context.Context, release string) error {
	engine, err := c.manifest.Engine(release)
	if err != nil {
		return err
	}
	err = engine.Call(ctx, http.MethodGet, "/indexes/jobs_rebuild/drain-position", nil, nil, nil)
	var status *rollout.StatusError
	switch {
	case errors.As(err, &status) && status.Status == http.StatusNotFound:
		return nil
	case err == nil:
		return fmt.Errorf("%s holds a rebuilt jobs index: let search-drain publish it, or DELETE /indexes/jobs_rebuild, first", release)
	}
	return fmt.Errorf("check %s for a rebuild: %w", release, err)
}

// barrier returns once every transaction open at the call has ended.
func barrier(ctx context.Context, q rollout.Querier) error {
	var horizon string
	if err := q.QueryRow(ctx, "SELECT pg_snapshot_xmax(pg_current_snapshot())::text").Scan(&horizon); err != nil {
		return err
	}
	for {
		var passed bool
		if err := q.QueryRow(ctx, "SELECT pg_snapshot_xmin(pg_current_snapshot()) >= $1::text::xid8", horizon).Scan(&passed); err != nil || passed {
			return err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("older transactions still open: %w", ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// sweep marks queued work, including leases, retries and dead letters, which
// no trigger reports again.
func sweep(ctx context.Context, tx pgx.Tx, release string) error {
	// It draws revisions, so a boundary has to wait for it as for any mark.
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock_shared(hashtextextended($1,0))", rollout.MarkLock); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		WITH pending AS (
			SELECT job_id, bool_or(removal) AS removal FROM (
				SELECT job_id, false AS removal FROM search_outbox
				UNION ALL SELECT job_id, true FROM search_delete_outbox) queued
			GROUP BY job_id ORDER BY job_id
		), marks AS MATERIALIZED (
			SELECT job_id, removal, nextval('searchdb_revision') AS revision FROM pending
		)
		INSERT INTO searchdb_dirty (target, job_id, revision, first_revision, removal)
		SELECT $1, job_id, revision, revision, removal FROM marks
		ON CONFLICT (target, job_id) DO NOTHING`, release)
	return err
}

type status struct {
	State   rollout.State             `json:"state"`
	Targets map[string]rollout.Target `json:"targets"`
	Pending map[string]pendingWork    `json:"pending"`
	Unfit   string                    `json:"candidateUnfit,omitempty"`
	Stats   json.RawMessage           `json:"stats"`
}

type pendingWork struct {
	Changes  int     `json:"changes"`
	Removals int     `json:"removals"`
	OldestS  float64 `json:"oldestSeconds"`
}

func (c *coordinator) status(ctx context.Context) error {
	state, err := rollout.Load(ctx, c.pool)
	if err != nil {
		return err
	}
	targets, err := rollout.Targets(ctx, c.pool)
	if err != nil {
		return err
	}
	out := status{State: state, Targets: targets, Pending: map[string]pendingWork{}}
	for name := range targets {
		var p pendingWork
		if err := c.pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE removal),
			COALESCE(EXTRACT(EPOCH FROM clock_timestamp() - min(changed_at)),0) FROM searchdb_dirty WHERE target=$1`, name).
			Scan(&p.Changes, &p.Removals, &p.OldestS); err != nil {
			return err
		}
		out.Pending[name] = p
	}
	if state.Candidate != "" {
		out.Unfit = unfit(state, targets, []string{"jobs", "companies", "suggestions"}, c.heartbeat)
	}
	if err := c.pool.QueryRow(ctx, "SELECT stats FROM searchdb_rollout WHERE singleton").Scan(&out.Stats); err != nil {
		return err
	}
	enc := json.NewEncoder(c.out)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}

var shares = []int{0, 1, 10, 50, 100}

// share moves reads one step. Raising it needs a fit candidate and, from a
// canary, observations that pass the gate; lowering it is always allowed. It
// starts a new observation step and takes back a withdrawal.
func (c *coordinator) share(ctx context.Context, share int, t thresholds) error {
	// The operator acts on this state: a later withdrawal or handoff voids the step.
	seen, err := rollout.Load(ctx, c.pool)
	if err != nil {
		return err
	}
	if !slices.Contains(shares, share) {
		return fmt.Errorf("share must be one of %v", shares)
	}
	var candidate string
	err = c.update(ctx, func(tx pgx.Tx) error {
		state, err := unchanged(ctx, tx, seen)
		if err != nil {
			return err
		}
		candidate = state.Candidate
		if state.Phase != rollout.Canary && state.Phase != rollout.Preparing {
			return fmt.Errorf("no canary in phase %s", state.Phase)
		}
		if state.Phase == rollout.Preparing && share != 0 {
			return errors.New("start with share 0, which only shadows reads")
		}
		// Looser limits must not lift a withdrawal along with a larger share.
		if state.Withdrawn && share != 0 {
			return fmt.Errorf("%s is withdrawn from reads (%s): reset it with `share 0` first", state.Candidate, state.Note)
		}
		if share > state.Share || state.Phase == rollout.Preparing {
			targets, err := rollout.Targets(ctx, tx)
			if err != nil {
				return err
			}
			if reason := unfit(state, targets, []string{"jobs", "companies", "suggestions"}, c.heartbeat); reason != "" {
				return fmt.Errorf("hold: %s", reason)
			}
			// Users see the standby only after it was compared with PostgreSQL both ways.
			if share > 0 && targets[state.Candidate].AuditPasses < 1 {
				return errors.New("hold: the candidate has not completed a full audit")
			}
		}
		if share > state.Share {
			if share != shares[slices.Index(shares, state.Share)+1] {
				return fmt.Errorf("step one at a time: %d follows %d", shares[slices.Index(shares, state.Share)+1], state.Share)
			}
			if err := gate(ctx, tx, state, t); err != nil {
				return err
			}
		}
		_, err = swapState(ctx, tx, state,
			"share=$1, phase='canary', stats='{}', stepped_at=clock_timestamp(), note='', withdrawn=false", share)
		return err
	})
	if err == nil {
		c.logf("share %d%% of reads to %s", share, candidate)
	}
	return err
}

// gate reads the current step's observations. The row must be locked, so that no
// flush or withdrawal slips in between this and the change it permits.
func gate(ctx context.Context, q rollout.Querier, state rollout.State, t thresholds) error {
	var raw []byte
	var dwell float64
	if err := q.QueryRow(ctx, "SELECT stats, EXTRACT(EPOCH FROM clock_timestamp()-stepped_at) FROM searchdb_rollout WHERE singleton").
		Scan(&raw, &dwell); err != nil {
		return err
	}
	var s stats
	if err := json.Unmarshal(raw, &s); err != nil {
		return err
	}
	if reasons := s.gate(t, time.Duration(dwell*float64(time.Second))); len(reasons) > 0 {
		return fmt.Errorf("hold at %d%%: %s", state.Share, strings.Join(reasons, "; "))
	}
	return nil
}

// abort cancels a handoff in progress. The writer keeps its role in a new epoch,
// which the fence raised during the attempt requires.
func (c *coordinator) abort(ctx context.Context, expected int64, reason string) error {
	return c.update(ctx, func(tx pgx.Tx) error {
		if err := rollout.ExcludeWrites(ctx, tx); err != nil {
			return err
		}
		state, err := rollout.LoadForUpdate(ctx, tx)
		if err != nil {
			return err
		}
		if state.Epoch != expected || state.Phase != rollout.Promoting {
			return fmt.Errorf("nothing to abort: phase %s, epoch %d", state.Phase, state.Epoch)
		}
		if _, err := tx.Exec(ctx, "UPDATE searchdb_target SET attested_epoch=0 WHERE release=$1", state.Candidate); err != nil {
			return err
		}
		if _, err := swapState(ctx, tx, state, "phase='canary', epoch=epoch+1, share=0, interrupt=false, stats='{}', stepped_at=clock_timestamp(), note=$1",
			"handoff aborted: "+reason); err != nil {
			return err
		}
		c.logf("handoff aborted, %s keeps writes in epoch %d", state.Writer, state.Epoch+1)
		return nil
	})
}

// finish stops capturing for the standby, ending the upgrade with the current writer.
func (c *coordinator) finish(ctx context.Context, expected int64) error {
	return c.update(ctx, func(tx pgx.Tx) error {
		if err := rollout.ExcludeWrites(ctx, tx); err != nil {
			return err
		}
		state, err := rollout.LoadForUpdate(ctx, tx)
		if err != nil {
			return err
		}
		if state.Epoch != expected || state.Phase == rollout.Promoting || !state.Active() {
			return fmt.Errorf("cannot finish: phase %s, epoch %d", state.Phase, state.Epoch)
		}
		// The writer's own marks stay until its drain has applied them.
		for _, statement := range []string{
			"UPDATE searchdb_target SET capture=false",
			"DELETE FROM searchdb_dirty WHERE target <> (SELECT writer FROM searchdb_rollout WHERE singleton)",
			"DELETE FROM searchdb_visibility",
		} {
			if _, err := tx.Exec(ctx, statement); err != nil {
				return err
			}
		}
		if _, err := swapState(ctx, tx, state, "candidate=NULL, phase='idle', share=0, stats='{}', stepped_at=clock_timestamp(), "+
			"note='', candidate_proven=false, withdrawn=false"); err != nil {
			return err
		}
		c.logf("upgrade finished, %s is the only target", state.Writer)
		return nil
	})
}

// detach lifts the writer's fence so producers can reach it without the gateway.
// The engine refuses every earlier token from then on, and every write the
// gateway stamped with an earlier epoch, so that a request delayed on the way
// can neither write nor fence it again.
func (c *coordinator) detach(ctx context.Context) error {
	return c.update(ctx, func(tx pgx.Tx) error {
		// Excluding writes keeps the gateway from fencing the engine again.
		if err := rollout.ExcludeWrites(ctx, tx); err != nil {
			return err
		}
		state, err := rollout.Load(ctx, tx)
		if err != nil {
			return err
		}
		if state.Active() {
			return errors.New("finish the upgrade first")
		}
		// Only the gateway keeps these out of reads until the engine drops them.
		var hidden int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM searchdb_hidden WHERE NOT applied").Scan(&hidden); err != nil {
			return err
		}
		if hidden > 0 {
			return fmt.Errorf("%d hidden jobs may still be indexed: wait for the drain and the gateway, then rerun", hidden)
		}
		// And only the gateway can fence off a write it lost track of. Before
		// prepare nothing can: the detach refuses them for good instead, and they
		// stay recorded for a later upgrade to repair.
		var lost int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM searchdb_writes WHERE $1", state.Fenced).Scan(&lost); err != nil {
			return err
		}
		if lost > 0 {
			return fmt.Errorf("%d writes have an unknown outcome: wait for the gateway to fence them off, then rerun", lost)
		}
		engine, err := c.manifest.Engine(state.Writer)
		if err != nil {
			return err
		}
		// Writes wait meanwhile, so neither the engine nor the database may hang it.
		asking, cancelAsk := context.WithTimeout(ctx, 30*time.Second)
		defer cancelAsk()
		caps, err := engine.Capabilities(asking)
		if err != nil {
			return err
		}
		if !caps.Has("unfenced_epoch") {
			return fmt.Errorf("%s cannot refuse the gateway's delayed writes after a detach: it lacks unfenced_epoch", state.Writer)
		}
		if caps.Fence >= rollout.EpochToken(state.Epoch+1) {
			return fencedLater(state.Epoch)
		}
		// Committed on another connection, while this one keeps writes out, before
		// the engine refuses the epoch: whatever fails from here on, the gateway
		// writes on with tokens that the engine takes.
		epoch := state.Epoch + 1
		if err := pgx.BeginFunc(ctx, c.pool, func(step pgx.Tx) error {
			if _, err := step.Exec(ctx, "SET LOCAL lock_timeout = '30s'"); err != nil {
				return err
			}
			// A drain without the rollout reads only the queues.
			if err := rollout.QueueOrphans(ctx, step, state.Writer); err != nil {
				return err
			}
			_, err := swapState(ctx, step, state, "epoch=$1", epoch)
			return err
		}); err != nil {
			return err
		}
		lifting, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		lifted := map[string]uint64{"token": rollout.EpochToken(epoch) - 1}
		if err := engine.Call(lifting, "DELETE", "/fence", nil, lifted, nil); err != nil {
			return fmt.Errorf("lift the fence of %s, then rerun detach: %w", state.Writer, err)
		}
		// Anything the gateway sent from here on would outlive the retired epoch,
		// so it sends nothing.
		if _, err := tx.Exec(ctx, "UPDATE searchdb_rollout SET fenced=false, detached=true WHERE singleton"); err != nil {
			return err
		}
		c.logf("%s accepts unfenced writes again; the gateway takes no more: repoint producers, then stop it", state.Writer)
		return nil
	})
}
