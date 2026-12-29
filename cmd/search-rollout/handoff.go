package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/strelov1/freehire/internal/search/rollout"
)

type handoffOptions struct {
	to       string
	expected int64
	// rollback returns to the previous writer. It still pauses, fences and
	// reconciles, but does not require the canary gates or a full audit pass.
	rollback   bool
	timeout    time.Duration
	thresholds thresholds
	// maxRepairs is how many mismatches the standby's last full audit may have
	// found and repaired. Postings that age out appear before anything queues them.
	maxRepairs int
	// maxQueued bounds the queued changes of a promotion. The old writer has to
	// apply them all before it can take over again.
	maxQueued int
}

// handoff moves index writes and the queues to the standby. It is safe to rerun
// with the same arguments after any interruption or unknown outcome.
func (c *coordinator) handoff(ctx context.Context, o handoffOptions) error {
	state, err := rollout.Load(ctx, c.pool)
	if err != nil {
		return err
	}
	if state.Writer == o.to && state.Epoch > o.expected {
		c.logf("already done: %s writes at epoch %d", state.Writer, state.Epoch)
		return nil
	}
	switch {
	case state.Epoch != o.expected:
		return fmt.Errorf("epoch is %d, not %d: inspect status before acting", state.Epoch, o.expected)
	case state.Phase != rollout.Canary && state.Phase != rollout.Promoting:
		return fmt.Errorf("no handoff from phase %s", state.Phase)
	case state.Candidate != o.to:
		return fmt.Errorf("the standby is %q, not %q", state.Candidate, o.to)
	case !o.rollback && state.Phase == rollout.Promoting && state.Interrupt:
		return errors.New("a rollback is in progress: rerun it, or abort")
	case o.rollback && !state.CandidateProven:
		return fmt.Errorf("%s has not served as writer: rollback only returns to a release that handed over by promote; "+
			"promote it after its canary, or finish the upgrade", o.to)
	case o.rollback && state.Withdrawn:
		refusal := fmt.Errorf("%s is withdrawn from reads (%s): reset it with `share 0` first", o.to, state.Note)
		if state.Phase != rollout.Promoting {
			return refusal
		}
		// Rerun of an interrupted rollback: `share 0` needs writes resumed.
		return errors.Join(refusal, c.abort(context.WithoutCancel(ctx), state.Epoch, refusal.Error()))
	}
	from := state.Writer
	target, err := c.compatible(ctx, from, o)
	if err != nil {
		return err
	}
	if !o.rollback && state.Phase == rollout.Canary {
		if err := c.ready(ctx, c.pool, state, o); err != nil {
			return err
		}
	}

	// A rollback cannot wait for rebuilds, so it only says what it brings back.
	if o.rollback {
		targets, err := rollout.Targets(ctx, c.pool)
		if err != nil {
			return err
		}
		for _, index := range stale(targets[o.to], targets[from]) {
			c.logf("warning: %s on %s are older than on %s; rebuild them after the rollback", index, o.to, from)
		}
	}

	resumed := state.Phase == rollout.Promoting
	abort := func(cause error) error {
		if err := c.abort(context.WithoutCancel(ctx), state.Epoch, cause.Error()); err != nil {
			return errors.Join(cause, fmt.Errorf("abort failed, writes stay paused: %w", err))
		}
		return cause
	}
	// A rollback pauses first: the drain may be stuck on the very engine it
	// leaves, and only a paused rollout lets the gateway abandon that write.
	if o.rollback {
		if state, err = c.interrupt(ctx, state); err != nil {
			return err
		}
	}

	// The drain holds this lock for its whole run, so no wave is left half done.
	conn, err := c.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	if err := lockDrain(ctx, conn.Conn(), o.timeout); err != nil {
		if o.rollback {
			return abort(err)
		}
		return err
	}
	defer func() {
		_, _ = conn.Exec(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock(hashtextextended($1,0))", rollout.DrainLock)
	}()

	// Waiting for the drain took time: rebuilds may have finished, the gateway may
	// have withdrawn the standby, and no audit runs once writes pause. Check
	// again now that no write can start. A rerun keeps the original pause, so
	// what the standby attested during it still counts.
	if !o.rollback {
		err = c.update(ctx, func(tx pgx.Tx) error {
			if err := rollout.ExcludeWrites(ctx, tx); err != nil {
				return err
			}
			current, err := unchanged(ctx, tx, state)
			if err != nil {
				return err
			}
			if err := c.ready(ctx, tx, current, o); err != nil || resumed {
				return err
			}
			_, err = swapState(ctx, tx, current, "phase='promoting', stepped_at=clock_timestamp()")
			return err
		})
		if err != nil {
			if resumed {
				return abort(err)
			}
			return err
		}
		if state, err = rollout.Load(ctx, c.pool); err != nil {
			return err
		}
	}
	// An abort can have run since the pause committed; fencing from its epoch
	// would shut the writer out.
	if state.Phase != rollout.Promoting || state.Epoch != o.expected {
		return errors.New("the handoff was aborted meanwhile")
	}
	if err := c.at("paused"); err != nil {
		return err
	}

	old, err := c.manifest.Engine(from)
	if err != nil {
		return abort(err)
	}
	next := rollout.EpochToken(state.Epoch + 1)
	// A rollback does not wait long for the engine it is leaving.
	fencing, cancel := ctx, context.CancelFunc(func() {})
	if o.rollback {
		fencing, cancel = context.WithTimeout(ctx, 10*time.Second)
	}
	err = old.Fence(fencing, next)
	cancel()
	// An engine that did not take the fence gets no second long wait below.
	patience := 10 * time.Second
	if err != nil {
		patience = 2 * time.Second
		if !o.rollback {
			return abort(fmt.Errorf("fence %s: %w", from, err))
		}
		// The gateway stops routing writes to it either way.
		c.logf("warning: %s is unreachable and could not be fenced (%v); rebuild or reconcile it before reuse", from, err)
	}
	// The standby is fenced for the next epoch only after it reconciled during
	// this pause, and then its follower can attest nothing more.
	fenced := false
	if resumed {
		caps, err := target.Capabilities(ctx)
		if err != nil {
			return abort(fmt.Errorf("%s: %w", o.to, err))
		}
		fenced = caps.Fence == next
	}
	builds, err := c.reconciled(ctx, state, o, fenced)
	if err != nil {
		return abort(err)
	}
	if !fenced {
		if err := c.at("reconciled"); err != nil {
			return err
		}
		if err := target.Fence(ctx, next); err != nil {
			return abort(fmt.Errorf("fence %s: %w", o.to, err))
		}
	}
	// Asked last: a standby restored from an older copy after it attested must
	// not take over without the writes it lost.
	if err := c.intact(ctx, target, o.to); err != nil {
		return abort(err)
	}

	// An old writer whose state cannot be read now has to be rebuilt. Read it
	// before the transaction, which blocks every write.
	lineage, cancel := context.WithTimeout(ctx, patience)
	caps, capsErr := old.Capabilities(lineage)
	cancel()
	commit := c.update(ctx, func(tx pgx.Tx) error {
		if err := rollout.ExcludeWrites(ctx, tx); err != nil {
			return err
		}
		current, err := rollout.LoadForUpdate(ctx, tx)
		switch {
		case err != nil:
			return err
		case current.Phase != rollout.Promoting || current.Epoch != state.Epoch:
			return errors.New("the handoff was aborted meanwhile")
		case current.Withdrawn:
			return errWithdrawn
		case !o.rollback && current.Share != 100:
			return fmt.Errorf("%w: it serves %d%%", errWithdrawn, current.Share)
		}
		// Lock the attested build through commit. The follower may have
		// invalidated it since reconciliation, or reported a fence error
		// that no follower will clear once this release is the writer.
		tag, err := tx.Exec(ctx, `UPDATE searchdb_target SET error=''
			WHERE release=$1 AND built AND builds=$2 AND attested_epoch=$3`, o.to, builds, state.Epoch)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errBuildChanged
		}
		// Only a promotion proves the old writer: a rollback leaves a release
		// that failed.
		_, err = swapState(ctx, tx, current,
			"writer=$1, candidate=$2, epoch=epoch+1, phase='canary', share=0, interrupt=false, stats='{}', "+
				"stepped_at=clock_timestamp(), note='', candidate_proven=$3, withdrawn=false",
			o.to, from, !o.rollback)
		if err != nil {
			return err
		}
		// The old writer got no marks for what it applied, so as a standby it
		// lacks hard deletions, failed writes and the work still queued.
		if err := sweep(ctx, tx, from); err != nil {
			return fmt.Errorf("mark queued work: %w", err)
		}
		if err := requeue(ctx, tx, o.to); err != nil {
			return err
		}
		if err := release(ctx, tx); err != nil {
			return err
		}
		// It served as a complete index and now has to attest itself again.
		set := "built=true, builds=builds+1, attested_epoch=0, " + rollout.ResetAudit
		if capsErr != nil || caps.State.ID == "" {
			set = rollout.ForgetBuilds
		}
		_, err = tx.Exec(ctx, "UPDATE searchdb_target SET "+set+", error='', heartbeat_at=NULL, state_id=$2, "+
			"state_tasks=$3, state_instance=$4, checked_hidden=0, checked_shown=0 WHERE release=$1",
			from, caps.State.ID, caps.State.Tasks, caps.Instance)
		return err
	})
	if errors.Is(commit, errWithdrawn) || errors.Is(commit, errBuildChanged) {
		return abort(commit)
	}
	after, err := rollout.Load(context.WithoutCancel(ctx), c.pool)
	switch committed := err == nil && after.Writer == o.to && after.Epoch == state.Epoch+1; {
	case commit != nil && !committed:
		return errors.Join(commit, err, errors.New("outcome unknown or not committed: rerun with the same arguments"))
	case committed:
		// Both ends of the pause are the database clock.
		c.logf("writes were paused for %s", after.SteppedAt.Sub(state.SteppedAt).Round(time.Millisecond))
	}
	if err := c.at("committed"); err != nil {
		return err
	}
	c.logf("%s writes at epoch %d; %s follows as standby", o.to, state.Epoch+1, from)
	return nil
}

var (
	errWithdrawn    = errors.New("the standby was withdrawn from reads")
	errBuildChanged = errors.New("the standby build changed or lost its attestation during handoff")
)

// intact refuses a standby that no longer holds what was recorded of it.
func (c *coordinator) intact(ctx context.Context, engine rollout.Engine, release string) error {
	targets, err := rollout.Targets(ctx, c.pool)
	if err != nil {
		return err
	}
	caps, err := engine.Capabilities(ctx)
	if err != nil {
		return fmt.Errorf("%s: %w", release, err)
	}
	if targets[release].Lost(caps) {
		return fmt.Errorf("%s lost writes it was confirmed to hold: its state was replaced or restored", release)
	}
	return nil
}

// ready explains why the standby may not be promoted now. A resumed handoff
// already paused writes: its observations were judged before the pause.
func (c *coordinator) ready(ctx context.Context, q rollout.Querier, state rollout.State, o handoffOptions) error {
	switch {
	case state.Withdrawn:
		return fmt.Errorf("%w: %s", errWithdrawn, state.Note)
	case state.Share != 100:
		return fmt.Errorf("serve 100%% of reads from %s first, now %d%%", o.to, state.Share)
	}
	targets, err := rollout.Targets(ctx, q)
	if err != nil {
		return err
	}
	if reason := unfit(state, targets, []string{"jobs", "companies", "suggestions"}, c.heartbeat); reason != "" {
		return fmt.Errorf("hold: %s", reason)
	}
	// A full audit can take minutes, so it must be done before writes pause.
	if reason := unaudited(targets[o.to], o.maxRepairs); reason != "" {
		return fmt.Errorf("hold: %s", reason)
	}
	if state.Phase == rollout.Promoting {
		return nil
	}
	var queued int
	if err := q.QueryRow(ctx, `SELECT (SELECT count(*) FROM search_outbox WHERE failed_at IS NULL) +
		(SELECT count(*) FROM search_delete_outbox WHERE failed_at IS NULL)`).Scan(&queued); err != nil {
		return err
	}
	if queued > o.maxQueued {
		return fmt.Errorf("hold: %d changes queued, at most %d: %s could not take over again until it applied them",
			queued, o.maxQueued, state.Writer)
	}
	return gate(ctx, q, state, o.thresholds)
}

// interrupt pauses writes for a rollback and returns the paused state. The
// gateway abandons writes already in flight; the pause counts from when none is.
func (c *coordinator) interrupt(ctx context.Context, state rollout.State) (rollout.State, error) {
	if state.Phase != rollout.Promoting {
		err := c.update(ctx, func(tx pgx.Tx) error {
			_, err := swapState(ctx, tx, state, "phase='promoting', interrupt=true, stepped_at=clock_timestamp()")
			return err
		})
		if err != nil {
			return state, err
		}
	}
	err := c.update(ctx, func(tx pgx.Tx) error {
		if err := rollout.ExcludeWrites(ctx, tx); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "UPDATE searchdb_rollout SET interrupt=true, stepped_at=clock_timestamp() "+
			"WHERE singleton AND epoch=$1 AND phase='promoting'", state.Epoch)
		return err
	})
	if err != nil {
		if abortErr := c.abort(context.WithoutCancel(ctx), state.Epoch, err.Error()); abortErr != nil {
			err = errors.Join(err, fmt.Errorf("abort failed, writes stay paused: %w", abortErr))
		}
		return state, err
	}
	return rollout.Load(ctx, c.pool)
}

// compatible rechecks the target, and for a forward handoff the old writer too.
func (c *coordinator) compatible(ctx context.Context, from string, o handoffOptions) (rollout.Engine, error) {
	engine, err := c.manifest.Engine(o.to)
	if err != nil {
		return engine, err
	}
	if !o.rollback {
		results := check(ctx, c.pool, c.manifest, from, o.to)
		if failed := results.failed(); len(failed) > 0 {
			results.print(c.out)
			return engine, fmt.Errorf("incompatible releases: %s", strings.Join(failed, "; "))
		}
		return engine, nil
	}
	caps, err := engine.Capabilities(ctx)
	if err != nil {
		return engine, fmt.Errorf("%s: %w", o.to, err)
	}
	release, err := c.manifest.Release(o.to)
	if err != nil {
		return engine, err
	}
	for _, feature := range append(slices.Clone(required), release.Requires...) {
		if !caps.Has(feature) {
			return engine, fmt.Errorf("%s lacks %s", o.to, feature)
		}
	}
	// The release taking writes back must read the same skill list as every
	// client; a hung writer is not asked, its release declares the list.
	previous, err := c.manifest.Release(from)
	if err != nil {
		return engine, err
	}
	want, err := registryDigest(release.Registry)
	if err != nil {
		return engine, fmt.Errorf("%s skill registry: %w", o.to, err)
	}
	client, err := registryDigest(previous.Registry)
	if err != nil {
		return engine, fmt.Errorf("%s skill registry: %w", from, err)
	}
	if caps.RegistrySHA256 != want || client != want {
		return engine, fmt.Errorf("skill registry differs: %s engine %.12s, %s release %.12s, %s release %.12s",
			o.to, caps.RegistrySHA256, o.to, want, from, client)
	}
	return engine, nil
}

func lockDrain(ctx context.Context, conn *pgx.Conn, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		var locked bool
		if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock(hashtextextended($1,0))", rollout.DrainLock).Scan(&locked); err != nil {
			return err
		}
		if locked {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("the drain is still running")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// reconciled waits for the standby to attest a boundary that began after writes
// paused, and returns the build generation that holds the old writer's changes.
func (c *coordinator) reconciled(ctx context.Context, state rollout.State, o handoffOptions, fenced bool) (int64, error) {
	since := state.SteppedAt
	deadline := time.Now().Add(o.timeout)
	for {
		targets, err := rollout.Targets(ctx, c.pool)
		if err != nil {
			return 0, err
		}
		t := targets[o.to]
		var missing string
		switch {
		case fenced:
			// A previous attempt already reconciled and fenced this epoch.
			// Its attestation must still be valid at commit.
			return t.Builds, nil
		case t.Error != "":
			missing = "follower: " + t.Error
		case t.AttestedEpoch != state.Epoch || t.BoundaryAt == nil || !t.BoundaryAt.After(since):
			missing = "no boundary attested since writes paused; is the standby drain running?"
		case !o.rollback && unaudited(t, o.maxRepairs) != "":
			// No audit runs while writes are paused, so waiting cannot help.
			return 0, errors.New(unaudited(t, o.maxRepairs))
		default:
			c.logf("%s reconciled through source position %d; %d removals and %d returns verified since capture",
				o.to, t.AttestedSeq, t.CheckedHidden, t.CheckedShown)
			return t.Builds, nil
		}
		if time.Now().After(deadline) {
			return 0, errors.New("standby did not reconcile in time: " + missing)
		}
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// unaudited explains why the standby's full audits do not yet allow a promotion.
func unaudited(t rollout.Target, maxRepairs int) string {
	if t.AuditPasses >= 1 && t.AuditLastFound <= maxRepairs {
		return ""
	}
	return fmt.Sprintf("no clean full audit (%d passes, the last repaired %d, allowed %d)", t.AuditPasses, t.AuditLastFound, maxRepairs)
}

// release voids the replaced writer's claims: it can neither deliver nor
// acknowledge them now, and waiting out its lease would delay the new writer.
func release(ctx context.Context, tx pgx.Tx) error {
	for _, table := range []string{"search_outbox", "search_delete_outbox"} {
		if _, err := tx.Exec(ctx, "UPDATE "+table+" SET claimed_at=NULL WHERE claimed_at IS NOT NULL"); err != nil {
			return fmt.Errorf("release claims: %w", err)
		}
	}
	return nil
}

// requeue hands the new writer's unapplied changes to its drain through the
// ordinary queues. Their marks stay until that drain has applied them, so a
// change recorded while this runs cannot be lost.
func requeue(ctx context.Context, tx pgx.Tx, release string) error {
	if _, err := tx.Exec(ctx, `
		WITH pending AS MATERIALIZED (
			SELECT d.job_id, COALESCE(j.posted_at, j.created_at) AS posted,
				j.id IS NOT NULL AND j.closed_at IS NULL AND j.duplicate_of IS NULL AND NOT j.is_private AS listed
			FROM searchdb_dirty d LEFT JOIN jobs j ON j.id = d.job_id
			WHERE d.target = $1
		), upserts AS (
			INSERT INTO search_outbox (job_id, job_posted_at)
			SELECT job_id, posted FROM pending WHERE listed ORDER BY job_id
			ON CONFLICT (job_id) DO UPDATE SET attempts=0, claimed_at=NULL, failed_at=NULL, last_error=''
		)
		INSERT INTO search_delete_outbox (job_id)
		SELECT job_id FROM pending WHERE NOT listed ORDER BY job_id
		ON CONFLICT (job_id) DO UPDATE SET attempts=0, claimed_at=NULL, failed_at=NULL, last_error=''`, release); err != nil {
		return fmt.Errorf("requeue standby changes: %w", err)
	}
	return nil
}
