package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/meilisearch/meilisearch-go"

	"github.com/strelov1/freehire/internal/platform/config"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/pgerr"
	"github.com/strelov1/freehire/internal/search/rollout"
	"github.com/strelov1/freehire/internal/search/search"
	"github.com/strelov1/freehire/internal/search/searchdrain"
)

const (
	// followBudget bounds the delivery and audit work of one round, so the
	// heartbeat and attestation keep moving under load.
	followBudget = 3 * time.Second
	auditPage    = 256
	// maxSkipped bounds the jobs one batch may drop as unindexable. More than
	// that points at the engine or the projection, so the batch stays pending.
	maxSkipped = 100
	// timeCrossingsPass is cmd/reindex's cursor: the writer's queues hold every
	// posting that aged out of search before it.
	timeCrossingsPass = "search-time-crossings"
)

var errLostLock = errors.New("lost the follow lock")

// jobFault is an indexing failure the jobs in the batch may cause.
type jobFault struct{ err error }

func (f jobFault) Error() string { return f.err.Error() }
func (f jobFault) Unwrap() error { return f.err }

// follower keeps the standby release current from PostgreSQL. Capture triggers
// and the gateway record what changed; each round rebuilds those documents from
// current rows, then attests how far the standby has caught up.
type follower struct {
	pool    *pgxpool.Pool
	conn    *pgx.Conn // holds the follow lock
	release string
	route   string // the gateway's route to the standby
	key     string
	client  *search.Client
	batch   int
	// expired names the writer's freshness expiry last repeated, and the build
	// it was repeated on.
	expired string
	// boundary is the point the next attestation covers.
	boundary *followBoundary
}

// followBoundary covers every change committed before at: marks up to revision,
// and writer acknowledgements up to source position seq.
type followBoundary struct {
	epoch, seq, revision int64
	source               string
	marking              []string // transactions still drawing earlier revisions
	state                string   // the standby's state identity
	at                   time.Time
	passed               bool // those transactions have ended
}

func newFollower(ctx context.Context, pool *pgxpool.Pool, release, gateway, key string) (*follower, error) {
	conn, err := pgx.ConnectConfig(ctx, pool.Config().ConnConfig.Copy())
	if err != nil {
		return nil, err
	}
	var locked bool
	err = conn.QueryRow(ctx, "SELECT pg_try_advisory_lock(hashtextextended('freehire/searchdb-follow/' || $1, 0))", release).Scan(&locked)
	if err == nil && !locked {
		err = fmt.Errorf("another follower of %s is running", release)
	}
	if err != nil {
		_ = conn.Close(ctx)
		return nil, err
	}
	route := strings.TrimRight(gateway, "/") + "/r/" + release
	return &follower{pool: pool, conn: conn, release: release, route: route, key: key,
		client: search.NewClient(route, key), batch: config.LoadSearchDrain().BatchSize}, nil
}

func (f *follower) close() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = f.conn.Close(ctx)
}

// round applies pending changes, attests the standby and advances its audit.
// busy reports that more work is waiting.
func (f *follower) round(ctx context.Context, state rollout.State) (busy bool, err error) {
	if f.conn.IsClosed() {
		return false, errLostLock
	}
	if err := f.conn.Ping(ctx); err != nil {
		return false, fmt.Errorf("%w: %w", errLostLock, err)
	}
	targets, err := rollout.Targets(ctx, f.pool)
	if err != nil {
		return false, err
	}
	target, ok := targets[f.release]
	if !ok || !target.Capture {
		return false, fmt.Errorf("%s is not registered as a standby", f.release)
	}
	if !target.Built {
		// The first build copies everything; changes since capture wait for it.
		return false, f.beat(ctx, nil)
	}
	defer func() {
		if ctx.Err() == nil {
			err = errors.Join(err, f.beat(ctx, err))
		}
	}()
	defer f.pulse(ctx)()

	caps, err := f.capabilities(ctx)
	if err != nil {
		return false, err
	}
	if err := f.sameState(ctx, target, caps); err != nil {
		return false, err
	}
	// One token per round: a follower that stalled and resumed is refused.
	token, err := rollout.StandbyToken(ctx, f.pool, state.Epoch)
	if err != nil {
		return false, err
	}
	ctx = search.WithRolloutHeader(ctx, rollout.FenceHeader, strconv.FormatUint(token, 10))

	if err := f.expire(ctx, target.Builds, caps.Instance); err != nil {
		return false, err
	}

	if b := f.boundary; b == nil || b.epoch != state.Epoch || b.state != caps.State.ID {
		if f.boundary, err = f.takeBoundary(ctx, state.Epoch, caps.State.ID); err != nil {
			return false, err
		}
	}

	deadline := time.Now().Add(followBudget)
	for {
		if err := f.passBoundary(ctx); err != nil {
			return false, err
		}
		delivered, err := f.deliver(ctx, target.Builds, caps)
		if err != nil {
			return false, err
		}
		if delivered < f.batch {
			break
		}
		if time.Now().After(deadline) {
			busy = true
			break
		}
		if err := f.beat(ctx, nil); err != nil {
			return false, err
		}
	}
	if f.boundary.passed {
		var behind bool
		if err := f.pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM searchdb_dirty WHERE target=$1 AND first_revision<=$2)",
			f.release, f.boundary.revision).Scan(&behind); err != nil {
			return false, err
		}
		if !behind {
			if err := f.attest(ctx, caps, target.Builds); err != nil {
				return false, err
			}
		}
	}
	return busy, f.audit(ctx, deadline, target.Builds)
}

// expire repeats the writer's last freshness expiry, which edits documents
// where they are and marks no job. A new engine process gets it again.
func (f *follower) expire(ctx context.Context, builds int64, instance string) error {
	stored, err := db.New(f.pool).GetMarkerPassCursor(ctx, search.FreshExpiryPass)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && stored == "" {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read the writer's freshness expiry: %w", err)
	}
	done := fmt.Sprintf("%d %s %s", builds, instance, stored)
	if done == f.expired {
		return nil
	}
	at, err := time.Parse(time.RFC3339Nano, stored)
	if err != nil {
		return fmt.Errorf("parse the writer's freshness expiry %q: %w", stored, err)
	}
	if err := f.client.RepeatFreshExpiry(ctx, at); err != nil {
		return fmt.Errorf("repeat the writer's freshness expiry: %w", err)
	}
	f.expired = done
	return nil
}

func (f *follower) takeBoundary(ctx context.Context, epoch int64, state string) (*followBoundary, error) {
	b := &followBoundary{epoch: epoch, state: state}
	// statement_timestamp precedes both reads, so everything committed before it
	// is covered.
	err := f.pool.QueryRow(ctx, `
		SELECT statement_timestamp(), source, high_water,
			COALESCE(pg_sequence_last_value('searchdb_revision'), 0)
		FROM searchdb_origin WHERE singleton`).Scan(&b.at, &b.source, &b.seq, &b.revision)
	if err != nil {
		return nil, fmt.Errorf("take boundary: %w", err)
	}
	// Read after the sequence: a transaction that drew a revision up to the
	// boundary either holds the mark lock now or has ended.
	err = f.pool.QueryRow(ctx, "SELECT COALESCE(array_agg(virtualtransaction), '{}') "+markHolders, rollout.MarkLock).Scan(&b.marking)
	if err != nil {
		return nil, fmt.Errorf("take boundary: %w", err)
	}
	return b, nil
}

// markHolders selects the holders of the mark lock named by $1.
const markHolders = `FROM pg_locks WHERE locktype = 'advisory' AND objsubid = 1 AND granted
	AND database = (SELECT oid FROM pg_database WHERE datname = current_database())
	AND (classid::bigint << 32 | objid::bigint) = hashtextextended($1, 0)`

// passBoundary waits, without blocking, for marks drawn before the boundary to
// commit.
func (f *follower) passBoundary(ctx context.Context) error {
	if f.boundary.passed {
		return nil
	}
	return f.pool.QueryRow(ctx, "SELECT NOT EXISTS (SELECT 1 "+markHolders+" AND virtualtransaction = ANY($2::text[]))",
		rollout.MarkLock, f.boundary.marking).Scan(&f.boundary.passed)
}

// deliver applies one batch of marked jobs and clears the marks that did not
// change while it did so, unless a new build replaced the index meanwhile. seen
// is what the standby reported when the round began.
func (f *follower) deliver(ctx context.Context, builds int64, seen rollout.Capabilities) (int, error) {
	// Read before the jobs: a mark drawn after this read keeps its row.
	passed := f.boundary.passed
	rows, err := f.pool.Query(ctx,
		"SELECT job_id, revision FROM searchdb_dirty WHERE target=$1 ORDER BY first_revision LIMIT $2",
		f.release, f.batch)
	if err != nil {
		return 0, err
	}
	var ids, revisions []int64
	var id, revision int64
	if _, err := pgx.ForEachRow(rows, []any{&id, &revision}, func() error {
		ids, revisions = append(ids, id), append(revisions, revision)
		return nil
	}); err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, nil
	}
	skips := maxSkipped
	if err := f.isolate(ctx, ids, &skips); err != nil {
		return 0, err
	}
	// Confirmed before the marks go: a copy of the state from before this
	// delivery then shows a lower count, and a restart during it keeps them.
	if _, err := f.confirm(ctx, builds, seen); err != nil {
		return 0, err
	}
	// Once the boundary passed, this delivery covers every change before it,
	// so a job marked again no longer holds the attestation back, and its
	// oldest unapplied change is newer than the boundary.
	covered := int64(-1)
	if passed {
		covered = f.boundary.revision
	}
	_, err = f.pool.Exec(ctx, `
		WITH seen AS MATERIALIZED (
			SELECT d.job_id, d.revision = s.revision AS unchanged FROM searchdb_dirty d
			JOIN unnest($2::bigint[], $3::bigint[]) AS s(job_id, revision) ON s.job_id = d.job_id
			WHERE d.target = $1 AND EXISTS (SELECT 1 FROM searchdb_target WHERE release = $1 AND builds = $5)
			FOR UPDATE OF d SKIP LOCKED
		), cleared AS (
			DELETE FROM searchdb_dirty d USING seen WHERE d.target = $1 AND d.job_id = seen.job_id AND seen.unchanged
		)
		UPDATE searchdb_dirty d SET first_revision = $4 + 1, changed_at = GREATEST(d.changed_at, $6) FROM seen
		WHERE d.target = $1 AND d.job_id = seen.job_id AND NOT seen.unchanged AND d.first_revision <= $4`,
		f.release, ids, revisions, covered, builds, f.boundary.at)
	return len(ids), err
}

// isolate applies jobs, halving a batch that one bad job fails, like the
// writer's drain. A job that cannot be indexed is skipped: the standby keeps
// what it holds, as the writer does, and the audit reports any difference.
func (f *follower) isolate(ctx context.Context, ids []int64, skips *int) error {
	err := f.apply(ctx, ids)
	var fault jobFault
	if !errors.As(err, &fault) {
		return err
	}
	if len(ids) > 1 {
		mid := len(ids) / 2
		if err := f.isolate(ctx, ids[:mid], skips); err != nil {
			return err
		}
		return f.isolate(ctx, ids[mid:], skips)
	}
	if *skips == 0 {
		return fmt.Errorf("more than %d jobs fail to index: %w", maxSkipped, fault.err)
	}
	*skips--
	log.Printf("search-drain: %s: skipping job %d, which fails to index: %v", f.release, ids[0], fault.err) //nolint:gosec // a checked release name
	return nil
}

// apply rebuilds the standby's documents of these jobs from current rows, the
// way the two queues do on the writer. Removals are never skipped.
func (f *follower) apply(ctx context.Context, ids []int64) error {
	q := db.New(f.pool)
	jobs, err := q.GetJobsByIDs(ctx, ids)
	if err != nil {
		if err = fmt.Errorf("read marked jobs: %w", err); !pgerr.IsDataCorrupted(err) {
			return err
		}
		if len(ids) == 1 {
			return f.removeDamaged(ctx, ids[0], err)
		}
		return jobFault{err}
	}
	byID := make(map[int64]db.Job, len(jobs))
	for _, job := range jobs {
		byID[job.ID] = job
	}
	var live []db.Job
	var closed, duplicates, removed []int64
	for _, id := range ids {
		job, ok := byID[id]
		switch {
		case !ok || job.IsPrivate:
			removed = append(removed, id)
		case job.ClosedAt.Valid || job.DuplicateOf.Valid:
			if job.ClosedAt.Valid {
				closed = append(closed, id)
			}
			if job.DuplicateOf.Valid {
				duplicates = append(duplicates, id)
			}
		default:
			live = append(live, job)
		}
	}
	removals, err := submitRemovals(ctx, f.client, closed, duplicates, removed)
	if err != nil {
		return err
	}
	wait, indexErr := searchIndexer{client: f.client, q: q}.IndexBatch(ctx, live)
	if err := removals(ctx); err != nil {
		return errors.Join(err, indexErr)
	}
	if indexErr == nil {
		indexErr = wait(ctx)
	}
	return faultOfJobs(ctx, indexErr)
}

// removeDamaged takes a job whose row cannot be read out of the standby's search
// if its flags say so: they read none of the damaged columns. A job search still
// shows keeps what the standby holds, like on the writer.
func (f *follower) removeDamaged(ctx context.Context, id int64, damage error) error {
	var private, closed, duplicate bool
	err := f.pool.QueryRow(ctx, `
		SELECT j.id IS NULL OR j.is_private, j.closed_at IS NOT NULL, j.duplicate_of IS NOT NULL
		FROM (SELECT $1::bigint AS id) r LEFT JOIN jobs j ON j.id = r.id`, id).Scan(&private, &closed, &duplicate)
	if err != nil {
		return fmt.Errorf("read the flags of damaged job %d: %w", id, err)
	}
	if !private && !closed && !duplicate {
		return jobFault{damage}
	}
	only := func(is bool) []int64 {
		if is {
			return []int64{id}
		}
		return nil
	}
	removals, err := submitRemovals(ctx, f.client, only(closed && !private), only(duplicate && !private), only(private))
	if err != nil {
		return err
	}
	return faultOfJobs(ctx, removals(ctx))
}

// faultOfJobs marks an indexing failure the jobs themselves may cause. An
// unavailable engine, a refused token or a skipped wave says nothing about them.
func faultOfJobs(ctx context.Context, err error) error {
	var api *meilisearch.Error
	if err == nil || ctx.Err() != nil || errors.Is(err, searchdrain.ErrSkipWave) && !errors.Is(err, searchdrain.ErrSplitWave) ||
		search.IsUnavailable(err) ||
		errors.As(err, &api) && slices.Contains([]int{http.StatusUnauthorized, http.StatusForbidden, http.StatusConflict}, api.StatusCode) {
		return err
	}
	return jobFault{err}
}

// attest records that the standby holds every change up to the boundary, and
// lets its guard serve reads.
func (f *follower) attest(ctx context.Context, seen rollout.Capabilities, builds int64) error {
	b := f.boundary
	hidden, shown, repairs, err := f.verifyVisibility(ctx, b.at)
	if err != nil {
		return err
	}
	if repairs > 0 {
		// The next boundary covers the repairs, so it cannot pass before them.
		f.boundary = nil
		log.Printf("search-drain: %s: repairing %d removals or returns", f.release, repairs) //nolint:gosec // a checked release name
		return nil
	}
	current, err := search.ReadJobsPosition(ctx, f.route, f.key, search.LiveJobs)
	if err != nil {
		return err
	}
	// This opens reads, so it must be the process that took the deliveries: it
	// still ran after the position was read, and the engine refuses a position
	// read before a restart.
	if _, err := f.confirm(ctx, builds, seen); err != nil {
		return err
	}
	if _, err := search.SaveJobsPosition(ctx, f.route, f.key, search.LiveJobs,
		search.JobsCheckpoint{From: current, Source: b.source, Seq: b.seq, Ready: true}); err != nil {
		return err
	}
	// The process that took the deliveries, and nothing but it, is attested.
	caps, err := f.confirm(ctx, builds, seen)
	if err != nil {
		return err
	}
	_, err = f.pool.Exec(ctx, `
		UPDATE searchdb_target SET attested_epoch=$2, attested_seq=$3, attested_revision=$4, boundary_at=$5,
			state_id=$6, state_tasks=GREATEST(state_tasks, $7), state_instance=$11,
			checked_hidden=checked_hidden+$8, checked_shown=checked_shown+$9
		WHERE release=$1 AND capture AND built AND builds=$10 AND EXISTS (SELECT 1 FROM searchdb_rollout WHERE epoch=$2)`,
		f.release, b.epoch, b.seq, b.revision, b.at, caps.State.ID, caps.State.Tasks, hidden, shown, builds, caps.Instance)
	if err == nil {
		f.boundary = nil
	}
	return err
}

// verifyVisibility checks hard deletions, closures and reopenings made before
// the boundary on the standby itself, and marks any it did not apply.
func (f *follower) verifyVisibility(ctx context.Context, before time.Time) (hidden, shown, repairs int64, err error) {
	for {
		rows, err := f.pool.Query(ctx,
			"SELECT job_id, visible, changed_at FROM searchdb_visibility WHERE changed_at < $1 ORDER BY changed_at, job_id LIMIT $2",
			before, auditPage)
		if err != nil {
			return 0, 0, 0, err
		}
		var ids []int64
		var seen []time.Time
		visible := map[int64]bool{}
		var id int64
		var shownNow bool
		var at time.Time
		if _, err := pgx.ForEachRow(rows, []any{&id, &shownNow, &at}, func() error {
			ids, seen, visible[id] = append(ids, id), append(seen, at), shownNow
			return nil
		}); err != nil {
			return 0, 0, 0, err
		}
		if len(ids) == 0 {
			return hidden, shown, repairs, nil
		}
		wrong, err := f.mismatched(ctx, ids)
		if err != nil {
			return 0, 0, 0, err
		}
		marked, err := f.mark(ctx, wrong)
		if err != nil {
			return 0, 0, 0, err
		}
		repairs += marked
		for _, id := range ids {
			switch {
			case slices.Contains(wrong, id):
			case visible[id]:
				shown++
			default:
				hidden++
			}
		}
		if _, err := f.pool.Exec(ctx, `DELETE FROM searchdb_visibility v
			USING unnest($1::bigint[], $2::timestamptz[]) AS s(job_id, changed_at)
			WHERE v.job_id = s.job_id AND v.changed_at = s.changed_at`, ids, seen); err != nil {
			return 0, 0, 0, err
		}
	}
}

// mismatched returns the jobs whose standby document disagrees with their row.
func (f *follower) mismatched(ctx context.Context, ids []int64) ([]int64, error) {
	body := map[string]any{"ids": ids, "fields": []string{"id", "updated_at", "is_closed", "is_duplicate"}, "limit": len(ids)}
	var reply struct{ Results []auditSearchDBDocument }
	if err := search.SearchDBRequest(ctx, f.route, f.key, http.MethodPost, "/indexes/jobs/drain-audit", body, &reply); err != nil {
		return nil, err
	}
	if reply.Results == nil {
		return nil, errors.New("missing SearchDB audit results")
	}
	docs := make(map[int64]auditSearchDBDocument, len(reply.Results))
	for _, doc := range reply.Results {
		docs[doc.ID] = doc
	}
	// As jobs_read, which apply reads: an employer's deletion leaves no document.
	jobs, err := auditedJobs(ctx, f.pool, ids, false)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	var wrong []int64
	for _, id := range ids {
		repair, err := needsRepair(ctx, f.pool, jobs[id], docs[id], now)
		if err != nil {
			return nil, err
		}
		if repair {
			wrong = append(wrong, id)
		}
	}
	return f.awaitingCrossing(ctx, wrong)
}

// awaitingCrossing drops repairs of postings that aged out of search only since
// the writer's last time-crossings pass: the writer shows them until that pass
// queues them, and the standby follows then.
func (f *follower) awaitingCrossing(ctx context.Context, ids []int64) ([]int64, error) {
	if len(ids) == 0 {
		return ids, nil
	}
	q := db.New(f.pool)
	stored, err := q.GetMarkerPassCursor(ctx, timeCrossingsPass)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && stored == "" {
		return ids, nil
	}
	if err != nil {
		return nil, fmt.Errorf("time-crossings cursor: %w", err)
	}
	since, err := time.Parse(time.RFC3339Nano, stored)
	if err != nil {
		return nil, fmt.Errorf("time-crossings cursor %q: %w", stored, err)
	}
	jobs, err := auditedJobs(ctx, f.pool, ids, false)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	waiting := map[int64]bool{}
	for id, job := range jobs {
		if !job.ClosedAt.Valid && !job.DuplicateOf.Valid && !job.IsPrivate &&
			search.Withheld(job.Job, now, unseenWindows) && !search.Withheld(job.Job, since, unseenWindows) {
			waiting[id] = true
		}
	}
	return slices.DeleteFunc(ids, func(id int64) bool { return waiting[id] }), nil
}

// mark queues repairs for this standby only, and counts those not already
// waiting to be delivered.
func (f *follower) mark(ctx context.Context, ids []int64) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	tag, err := f.pool.Exec(ctx, `
		WITH marks AS MATERIALIZED (
			SELECT u.job_id, nextval('searchdb_revision') AS revision
			FROM unnest($2::bigint[]) AS u(job_id) ORDER BY u.job_id
		)
		INSERT INTO searchdb_dirty (target, job_id, revision, first_revision, removal)
		SELECT $1, m.job_id, m.revision, m.revision, NOT EXISTS (
			SELECT 1 FROM jobs WHERE id = m.job_id AND closed_at IS NULL AND duplicate_of IS NULL AND NOT is_private)
		FROM marks m
		ON CONFLICT (target, job_id) DO NOTHING`, f.release, ids)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// audit compares PostgreSQL with the standby in both directions, a page at a
// time, and keeps its place across restarts.
func (f *follower) audit(ctx context.Context, deadline time.Time, builds int64) error {
	for {
		// A handoff waits with writes paused for the next boundary; audit later.
		if state, err := rollout.Load(ctx, f.pool); err != nil || state.Phase == rollout.Promoting {
			return err
		}
		targets, err := rollout.Targets(ctx, f.pool)
		if err != nil {
			return err
		}
		t := targets[f.release]
		if t.Builds != builds {
			return nil
		}
		next, nextOffset, repair, err := auditSearchDB(ctx, f.pool, f.route, f.key, t.AuditAfter, t.AuditOffset, auditPage)
		if err != nil {
			return fmt.Errorf("audit: %w", err)
		}
		if repair, err = f.awaitingCrossing(ctx, repair); err != nil {
			return err
		}
		marked, err := f.mark(ctx, repair)
		if err != nil {
			return err
		}
		found := t.AuditFound + int(marked)
		idsDone, indexDone := t.AuditIDsDone || next == 0, t.AuditIndexDone || nextOffset == 0
		passed := idsDone && indexDone
		if passed {
			_, err = f.pool.Exec(ctx, `UPDATE searchdb_target SET audit_after=0, audit_offset=0, audit_ids_done=false,
				audit_index_done=false, audit_found=0, audit_passes=audit_passes+1, audit_last_found=$2
				WHERE release=$1 AND builds=$3`, f.release, found, builds)
		} else {
			_, err = f.pool.Exec(ctx, `UPDATE searchdb_target SET audit_after=$2, audit_offset=$3, audit_ids_done=$4,
				audit_index_done=$5, audit_found=$6 WHERE release=$1 AND builds=$7`,
				f.release, next, nextOffset, idsDone, indexDone, found, builds)
		}
		// One full pass a round at most; the next round starts another.
		if err != nil || passed || time.Now().After(deadline) {
			return err
		}
	}
}

// pulse keeps the heartbeat fresh while a long round runs: the lag of pending
// marks, not this, judges how far behind the standby is. The result stops it.
func (f *follower) pulse(ctx context.Context) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(2 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				// A missed beat only makes the standby look unfit sooner.
				_, _ = f.pool.Exec(ctx, "UPDATE searchdb_target SET heartbeat_at=clock_timestamp() WHERE release=$1", f.release)
			}
		}
	}()
	return func() { cancel(); <-done }
}

// beat records that the follower is alive, and its last failure.
func (f *follower) beat(ctx context.Context, failure error) error {
	if failure == nil {
		_, err := f.pool.Exec(ctx, "UPDATE searchdb_target SET heartbeat_at=clock_timestamp(), error=CASE WHEN built THEN '' ELSE error END WHERE release=$1", f.release)
		return err
	}
	message := failure.Error()
	if len(message) > 500 {
		message = strings.ToValidUTF8(message[:500], "")
	}
	_, err := f.pool.Exec(ctx, "UPDATE searchdb_target SET heartbeat_at=clock_timestamp(), error=$2 WHERE release=$1", f.release, message)
	return err
}
