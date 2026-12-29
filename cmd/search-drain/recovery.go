package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/pgerr"
	"github.com/strelov1/freehire/internal/search/search"
	"github.com/strelov1/freehire/internal/search/searchdrain"
)

type drainRecovery struct {
	role                  writerRole // acknowledges only while it owns writes
	unaudited             bool
	conn                  *pgx.Conn
	endpoint, key, source string
	uid                   string              // the jobs index the position belongs to
	start                 search.JobsPosition // what the engine holds now
	next, offset          int64               // audit cursors
	savedAt               time.Time
	ackErr, auditErr      error
	restarted             bool  // the engine is not the one this run brought up to date
	rebuildErr            error // why a rebuilt index was not published; the run goes on
}

var (
	// positionSaveInterval spaces the position saves of a long run, so a crash
	// does not make the next one replay everything the run acknowledged.
	positionSaveInterval = 30 * time.Second
	// auditBudget is how long one run compares the catalogues.
	auditBudget = 10 * time.Second
)

const auditPageSize = 256

// recoveryOption changes what a recovery does.
type recoveryOption func(*drainRecovery)

// withoutAudit leaves the audit to a later pass of a -follow drain.
func withoutAudit(r *drainRecovery) { r.unaudited = true }

// beginRecovery takes the writer lock, publishes a rebuilt index if one waits
// (rebuilt.go), applies to the live index whatever PostgreSQL acknowledged since
// its saved position, opens reads and audits a slice of both catalogues. A
// loadedAt of 0 or more says where a freshly loaded index starts. The same
// connection owns the lock and every acknowledgement transaction: losing it
// stops acknowledgements, even if a second worker has taken over.
func beginRecovery(ctx context.Context, pool *pgxpool.Pool, endpoint, key string, client *search.Client,
	loadedAt int64, opt searchdrain.RunOptions, options ...recoveryOption) (*drainRecovery, error) {
	conn, err := pgx.ConnectConfig(ctx, pool.Config().ConnConfig.Copy())
	if err != nil {
		return nil, err
	}
	r := &drainRecovery{conn: conn, endpoint: endpoint, key: key, uid: search.LiveJobs}
	for _, set := range options {
		set(r)
	}
	if err = r.prepare(ctx, pool, client, loadedAt, opt); err != nil {
		r.close()
		return nil, err
	}
	return r, nil
}

func (r *drainRecovery) close() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = r.conn.Close(ctx)
}

func (r *drainRecovery) prepare(ctx context.Context, pool *pgxpool.Pool, client *search.Client,
	loadedAt int64, opt searchdrain.RunOptions) error {
	var locked bool
	if err := r.conn.QueryRow(ctx, "SELECT pg_try_advisory_lock(hashtextextended('freehire/searchdb-drain',0))").Scan(&locked); err != nil {
		return err
	}
	if !locked {
		return errors.New("another SearchDB drain is running")
	}
	var high int64
	if err := r.conn.QueryRow(ctx, "SELECT source, high_water FROM searchdb_origin WHERE singleton").Scan(&r.source, &high); err != nil {
		return err
	}
	// Before the live index is read: that one may be unusable, and publishing is what mends it.
	if err := r.publishRebuilt(ctx, pool, high, opt); err != nil {
		return err
	}
	var err error
	if r.start, err = search.ReadJobsPosition(ctx, r.endpoint, r.key, r.uid); err != nil {
		return err
	}
	if err := r.checkHistory(high); err != nil {
		return err
	}
	from := r.start.Seq
	switch {
	case r.start.Source != "" && loadedAt >= 0:
		return errors.New("-loaded-at is only for an index with no saved position, drop the flag")
	case r.start.Source == "" && loadedAt < 0:
		return errors.New("SearchDB jobs were never loaded: run cmd/reindex first, or pass -loaded-at after importing a dump")
	case loadedAt > high:
		return fmt.Errorf("-loaded-at %d is past the Postgres history, which ends at %d", loadedAt, high)
	case r.start.Source == "":
		from = loadedAt
	}
	r.next, r.offset = r.start.After, r.start.Offset

	var replayed, rejected int
	// With no gap, a restarted or just loaded index is current as it is.
	if from == high && (r.start.Guarded || r.start.Source == "") {
		err = r.save(ctx, high, true)
	} else {
		replayed, rejected, err = r.catchUp(ctx, newReplayer(client, pool, opt), from, high, opt)
	}
	if err != nil {
		return err
	}
	repairs := 0
	if !r.unaudited {
		repairs = r.audit(ctx, pool, opt.Stop)
	}
	// Before anything is claimed: a run without its mirror ends there, and a
	// publication whose reply got lost must not replace what is acknowledged next.
	if err := r.save(ctx, high, true); err != nil {
		return err
	}
	log.Printf("SearchDB recovery: position=%d source_position=%d replay_ids=%d rejected_ids=%d audit_after=%d repair_ids=%d",
		from, high, replayed, rejected, r.next, repairs)
	return nil
}

// checkHistory refuses a position that PostgreSQL's log cannot continue.
func (r *drainRecovery) checkHistory(high int64) error {
	p := r.start
	if p.Instance == "" || p.Seq < 0 || p.After < 0 || p.Offset < 0 || p.Seq > high ||
		(p.Source != "" && p.Source != r.source) || (p.Source == "" && p.Seq != 0) {
		return errors.New("SearchDB generation and Postgres history disagree")
	}
	return nil
}

// catchUp applies the log from after from through high, saving the position
// after every page so an interrupted run resumes there. No new revisions are
// acknowledged meanwhile: this run holds the writer lock.
func (r *drainRecovery) catchUp(ctx context.Context, replay replayer, from, high int64,
	opt searchdrain.RunOptions) (replayed, rejected int, err error) {
	for cursor := from; cursor < high; {
		if opt.Stop != nil && opt.Stop() {
			return replayed, rejected, errDrainPaused
		}
		ids, next, err := r.ackedPage(ctx, cursor, high, opt.BatchSize)
		if err != nil {
			return replayed, rejected, err
		}
		if next <= cursor {
			return replayed, rejected, errors.New("incomplete SearchDB recovery history")
		}
		refused, err := r.replayPage(ctx, replay, ids, opt.Stop)
		if err != nil {
			return replayed, rejected, fmt.Errorf("replay after position %d: %w", cursor, err)
		}
		// Those move to the ordinary queue, with its attempt budget, so they cannot keep reads closed.
		if err := r.enqueue(ctx, refused, true); err != nil {
			return replayed, rejected, err
		}
		cursor, replayed, rejected = next, replayed+len(ids), rejected+len(refused)
		if err := r.save(ctx, cursor, cursor == high); err != nil {
			return replayed, rejected, err
		}
		log.Printf("SearchDB recovery: %s replayed through position %d of %d", r.uid, cursor, high)
	}
	return replayed, rejected, nil
}

// ackedPage reads up to limit IDs acknowledged after cursor, and the position of
// the last one. Without any, next is cursor.
func (r *drainRecovery) ackedPage(ctx context.Context, cursor, high int64, limit int) (ids []int64, next int64, err error) {
	rows, err := r.conn.Query(ctx,
		"SELECT job_id, seq FROM searchdb_acked WHERE seq>$1 AND seq<=$2 ORDER BY seq LIMIT $3", cursor, high, limit)
	if err != nil {
		return nil, 0, err
	}
	var id, seq int64
	next = cursor
	_, err = pgx.ForEachRow(rows, []any{&id, &seq}, func() error {
		ids, next = append(ids, id), seq
		return nil
	})
	return ids, next, err
}

// replayPage applies one page and returns the IDs whose documents were refused.
// A page with such documents is halved, as the drain halves a wave, until the one
// at fault is alone. A removal that fails ends the run: a removed posting must
// not be shown.
func (r *drainRecovery) replayPage(ctx context.Context, replay replayer, ids []int64, stop func() bool) (refused []int64, err error) {
	err = replay.apply(ctx, ids)
	if err == nil || abortsReplay(err) {
		return nil, err
	}
	// An index that was deleted or made anew refuses everything it is sent.
	now, readErr := search.ReadJobsPosition(ctx, r.endpoint, r.key, r.uid)
	if readErr != nil || now.Instance != r.start.Instance {
		return nil, fmt.Errorf("the index is gone: %w", errors.Join(err, readErr))
	}
	if len(ids) > 1 {
		log.Printf("SearchDB recovery: %d jobs failed together, retrying as two halves: %v", len(ids), err)
		mid := len(ids) / 2
		for _, half := range [][]int64{ids[:mid], ids[mid:]} {
			if stop != nil && stop() {
				return nil, errDrainPaused
			}
			more, err := r.replayPage(ctx, replay, half, stop)
			if err != nil {
				return nil, err
			}
			refused = append(refused, more...)
		}
		return refused, nil
	}
	if pgerr.IsDataCorrupted(err) {
		// Whether to hide it reads none of the damaged columns.
		if hideErr := replay.hide(ctx, ids); hideErr != nil {
			return nil, fmt.Errorf("job %d: %w", ids[0], hideErr)
		}
	} else if !errors.Is(err, errDocumentRejected) {
		return nil, fmt.Errorf("job %d: %w", ids[0], err)
	}
	log.Printf("SearchDB recovery: job %d left to the outbox: %v", ids[0], err)
	return ids, nil
}

var errDocumentRejected = errors.New("document rejected")

// abortsReplay reports a failure that says nothing about the documents.
func abortsReplay(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || search.IsUnavailable(err) ||
		errors.Is(err, searchdrain.ErrSkipWave) && !errors.Is(err, searchdrain.ErrSplitWave)
}

// The rollback mirror confirmed these IDs when they were first acknowledged, so
// only the SearchDB index of client gets them again.
func newReplayer(client *search.Client, pool *pgxpool.Pool, opt searchdrain.RunOptions) replayer {
	return replayer{
		index:   searchIndexer{client: client, q: db.New(pool)},
		remove:  facetDeleter{client: client, q: db.New(pool)},
		timeout: opt.CallTimeout,
	}
}

// replayer writes acknowledged jobs to one index. A revision describes a set of
// IDs: each is rebuilt from Postgres, never from an old document that may now be
// private or physically deleted.
type replayer struct {
	index   searchIndexer
	remove  facetDeleter
	timeout time.Duration // of each call; 0 is no bound
}

// apply sends the open, canonical, public jobs as documents and hides every
// other id, removals first, as the drain does.
func (p replayer) apply(ctx context.Context, ids []int64) error {
	var jobs []db.Job
	if err := p.call(ctx, func(ctx context.Context) (err error) {
		jobs, err = p.index.q.GetJobsByIDs(ctx, ids)
		return err
	}); err != nil {
		return fmt.Errorf("load jobs: %w", err)
	}
	show := make([]db.Job, 0, len(jobs))
	shown := make(map[int64]bool, len(jobs))
	for _, job := range jobs {
		if !job.IsPrivate && !job.ClosedAt.Valid && !job.DuplicateOf.Valid {
			show, shown[job.ID] = append(show, job), true
		}
	}
	var hidden []int64
	for _, id := range ids {
		if !shown[id] {
			hidden = append(hidden, id)
		}
	}

	var removed, indexed searchdrain.Wait
	var err error
	if len(hidden) > 0 {
		if removed, err = p.submit(ctx, func(ctx context.Context) (searchdrain.Wait, error) {
			return p.remove.DeleteBatch(ctx, hidden)
		}); err != nil {
			return fmt.Errorf("remove: %w", err)
		}
	}
	if len(show) > 0 {
		if indexed, err = p.submit(ctx, func(ctx context.Context) (searchdrain.Wait, error) {
			return p.index.IndexBatch(ctx, show)
		}); err != nil {
			return fmt.Errorf("%w: %w", errDocumentRejected, err)
		}
	}
	if removed != nil {
		if err := p.call(ctx, removed); err != nil {
			return fmt.Errorf("remove: %w", err)
		}
	}
	if indexed != nil {
		if err := p.call(ctx, indexed); err != nil {
			return fmt.Errorf("%w: %w", errDocumentRejected, err)
		}
	}
	return nil
}

// hide runs the removal path alone, which leaves a visible job as it is.
func (p replayer) hide(ctx context.Context, ids []int64) error {
	removed, err := p.submit(ctx, func(ctx context.Context) (searchdrain.Wait, error) {
		return p.remove.DeleteBatch(ctx, ids)
	})
	if err != nil {
		return err
	}
	return p.call(ctx, removed)
}

// submit hands one write to the engine under the call timeout.
func (p replayer) submit(ctx context.Context, write func(context.Context) (searchdrain.Wait, error)) (wait searchdrain.Wait, err error) {
	err = p.call(ctx, func(ctx context.Context) (err error) {
		wait, err = write(ctx)
		return err
	})
	return wait, err
}

// call bounds one call. A failure after its context ended carries the context's
// error, so it is never taken for a rejected document.
func (p replayer) call(ctx context.Context, f func(context.Context) error) error {
	if p.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, p.timeout)
		defer cancel()
	}
	err := f(ctx)
	if err != nil && ctx.Err() != nil {
		return fmt.Errorf("%w: %w", ctx.Err(), err)
	}
	return err
}

// audit compares pages of both catalogues from the saved cursors until the
// budget runs out or each walk has reached its end once. It runs with reads
// open: what it finds goes to the queues of this run.
func (r *drainRecovery) audit(ctx context.Context, pool *pgxpool.Pool, stop func() bool) (repairs int) {
	deadline := time.Now().Add(auditBudget)
	var jobsEnded, indexEnded bool
	for (!jobsEnded || !indexEnded) && (stop == nil || !stop()) {
		next, offset, ids, err := auditSearchDB(ctx, pool, r.endpoint, r.key, r.next, r.offset, auditPageSize)
		if err == nil {
			err = r.enqueue(ctx, ids, false)
		}
		if err != nil {
			// The cursors stay on the failed page. The run goes on and exits non-zero.
			r.auditErr = fmt.Errorf("audit: %w", err)
			log.Printf("SearchDB recovery: %v", r.auditErr)
			break
		}
		r.next, r.offset = next, offset
		jobsEnded, indexEnded = jobsEnded || next == 0, indexEnded || offset == 0
		repairs += len(ids)
		if !time.Now().Before(deadline) {
			break
		}
	}
	return repairs
}

var errDrainPaused = errors.New("drain paused")

func (r *drainRecovery) enqueue(ctx context.Context, ids []int64, replay bool) error {
	if len(ids) == 0 {
		return nil
	}
	// Keep all live leases. A confirmed rollback re-arms a previously failed
	// ID once. Audits never reset attempt counts. The removal path rechecks
	// visibility in case a job reopened during recovery.
	_, err := r.conn.Exec(ctx, `
    WITH active AS MATERIALIZED (
        SELECT id, COALESCE(posted_at,created_at) AS posted
        FROM jobs WHERE id=ANY($1::bigint[]) AND NOT is_private AND closed_at IS NULL AND duplicate_of IS NULL
    ), queued AS (
        INSERT INTO search_outbox(job_id,job_posted_at)
        SELECT id,posted FROM active ORDER BY id
        ON CONFLICT (job_id) DO UPDATE SET
            attempts=0, claimed_at=NULL, failed_at=NULL, last_error=''
        WHERE $2::boolean AND search_outbox.failed_at IS NOT NULL
    )
    INSERT INTO search_delete_outbox(job_id)
    SELECT unnest($1::bigint[]) EXCEPT SELECT id FROM active
    ON CONFLICT (job_id) DO UPDATE SET
        attempts=0, claimed_at=NULL, failed_at=NULL, last_error=''
    WHERE $2::boolean AND search_delete_outbox.failed_at IS NOT NULL`, ids, replay)
	return err
}

// Commit the record of IDs and the removal of the outbox rows together.
// This is called only after the engine has confirmed the batch. Keeping
// only the latest position per ID bounds storage by the number of jobs seen.
func (r *drainRecovery) complete(ctx context.Context, q *db.Queries, entries []searchdrain.Claimed,
	marks []claimMark, ack func(*db.Queries) error) error {
	if r == nil || len(entries) == 0 {
		return ack(q)
	}
	ids := make([]int64, len(entries))
	for i, e := range entries {
		ids[i] = e.JobID
	}
	err := pgx.BeginFunc(ctx, r.conn, func(tx pgx.Tx) error {
		// Lock only while acknowledging, never during an HTTP write. A crawler
		// updating this job now has to enqueue after the old claim is gone.
		// Take locks in a stable order and in the original 1000-entry chunks.
		if _, err := tx.Exec(ctx, "SET LOCAL lock_timeout = '5s'"); err != nil {
			return err
		}
		if err := r.role.check(ctx, tx); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SELECT id FROM jobs WHERE id=ANY($1::bigint[]) ORDER BY id FOR NO KEY UPDATE", ids); err != nil {
			return err
		}
		if err := ack(q.WithTx(tx)); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
        WITH head AS (
            UPDATE searchdb_origin SET high_water=high_water+cardinality($1::bigint[])
            WHERE singleton AND source=$2 RETURNING high_water
        )
        INSERT INTO searchdb_acked(job_id,seq)
        SELECT u.id, head.high_water-u.n+1
        FROM unnest($1::bigint[]) WITH ORDINALITY u(id,n) CROSS JOIN head
        ON CONFLICT(job_id) DO UPDATE SET seq=excluded.seq`, ids, r.source)
		if err == nil && tag.RowsAffected() != int64(len(ids)) {
			return errors.New("SearchDB recovery history disappeared")
		}
		if err != nil {
			return err
		}
		return r.role.clear(ctx, tx, marks)
	})
	if err != nil {
		r.ackErr = fmt.Errorf("outbox acknowledgement: %w", err)
	}
	r.checkpointIfDue(ctx)
	return err
}

// checkpointIfDue saves the position in the middle of a run. A failed save is
// only logged: the last one decides.
//
// An engine that restarted keeps reads closed until a run catches it up. This run
// started from the position of the one before it, so it ends and leaves that to
// the next.
func (r *drainRecovery) checkpointIfDue(ctx context.Context) {
	if time.Since(r.savedAt) < positionSaveInterval {
		return
	}
	r.savedAt = time.Now()
	err := r.checkpoint(ctx)
	if err == nil {
		return
	}
	log.Printf("search-drain: save position: %v", err)
	now, err := search.ReadJobsPosition(ctx, r.endpoint, r.key, r.uid)
	if err != nil {
		return
	}
	if now.Instance != r.start.Instance {
		log.Print("search-drain: the engine restarted, stopping so that the next run catches it up")
		r.restarted = true
		return
	}
	// The save may have arrived and only its reply got lost. No other run writes
	// the position, so this is the one to go on from.
	r.start = now
}

// finish saves the position and returns everything that went wrong.
func (r *drainRecovery) finish(ctx context.Context) error {
	return errors.Join(r.ackErr, r.checkpoint(ctx), r.auditErr)
}

// checkpoint saves everything acknowledged as applied. Waves still queued are
// ordinary lag, as on any running index, and do not keep reads closed. Neither
// does a failed acknowledgement: it was rolled back whole, so the log has none
// of its jobs and the queue still has them all.
func (r *drainRecovery) checkpoint(ctx context.Context) error {
	var seq int64
	if err := r.conn.QueryRow(ctx, "SELECT high_water FROM searchdb_origin WHERE singleton AND source=$1", r.source).Scan(&seq); err != nil {
		return err
	}
	return r.save(ctx, seq, true)
}

// save records that everything acknowledged through seq is in the index, with
// the audit cursors. ready also opens reads; a rebuilt index serves none and is
// never ready. The engine refuses the save after a restart or a promotion, so a
// different server is never marked current.
func (r *drainRecovery) save(ctx context.Context, seq int64, ready bool) error {
	r.savedAt = time.Now()
	saved, err := search.SaveJobsPosition(ctx, r.endpoint, r.key, r.uid, search.JobsCheckpoint{
		From: r.start, Source: r.source, Seq: seq, After: r.next, Offset: r.offset,
		Ready: ready && r.uid == search.LiveJobs})
	if err != nil {
		return err
	}
	r.start = saved
	return nil
}
