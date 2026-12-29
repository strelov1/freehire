// Package rollout holds the source-side state of a blue-green SearchDB upgrade
// (migrations/0360_searchdb_bluegreen.sql) shared by the gateway, the
// coordinator and the drain.
package rollout

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/strelov1/freehire/internal/platform/pgerr"
)

// Phases of an upgrade.
const (
	Idle      = "idle"
	Preparing = "preparing"
	Canary    = "canary"
	Promoting = "promoting"
)

// Headers of the gateway and engine protocol.
const (
	ReleaseHeader = "X-SearchDB-Release"
	EpochHeader   = "X-SearchDB-Epoch"
	FenceHeader   = "X-SearchDB-Fence"
	// ReadHeader set to "writer" keeps a read on the writer: a maintenance pass
	// must read back what it is editing.
	ReadHeader = "X-SearchDB-Read"
	// UnfencedHeader carries the epoch of a gateway write while nothing fences the
	// engine yet: a detach retires it, so a copy delayed past it is refused.
	UnfencedHeader = "X-SearchDB-Unfenced"
)

// Advisory lock keys. Forwarded writes and drain acknowledgements hold WriteLock
// shared; an ownership change takes it exclusively, so it waits for them.
// DrainLock is the one cmd/search-drain already takes around a whole run.
const (
	WriteLock       = "freehire/searchdb-write"
	DrainLock       = "freehire/searchdb-drain"
	CoordinatorLock = "freehire/searchdb-coordinator"
	// MarkLock is shared by every transaction drawing a mark revision
	// (searchdb_mark), so a boundary waits for those and no others.
	MarkLock = "freehire/searchdb-mark"
)

// ErrNotInstalled reports a database without rollout state.
var ErrNotInstalled = errors.New("SearchDB rollout is not initialised: apply the migrations and run search-rollout init")

// State is the single rollout row.
type State struct {
	Writer    string    `json:"writer"`
	Candidate string    `json:"candidate,omitempty"`
	Epoch     int64     `json:"epoch"`
	Share     int       `json:"share"`
	SteppedAt time.Time `json:"steppedAt"`
	Phase     string    `json:"phase"`
	Note      string    `json:"note,omitempty"`
	Fenced    bool      `json:"fenced"`
	// Detached: the gateway takes no writes until init or prepare.
	Detached  bool `json:"detached,omitempty"`
	Interrupt bool `json:"interrupt,omitempty"`
	// Revision grows with every change of routing or canary step.
	Revision int64 `json:"revision"`
	// CandidateProven: the candidate was the writer and handed over by a
	// successful promotion. Only then may it stand in for a failed writer.
	CandidateProven bool `json:"candidateProven"`
	// Withdrawn: the gateway took the candidate out of reads.
	Withdrawn bool `json:"withdrawn,omitempty"`
	// WriteGeneration is the low half of the writer's fence token.
	WriteGeneration int64 `json:"writeGeneration"`
}

// Active reports an upgrade in progress, when a second target must stay correct.
func (s State) Active() bool { return s.Phase != Idle }

// Target is what one release's engine has confirmed.
type Target struct {
	Release            string     `db:"release" json:"release"`
	Capture            bool       `db:"capture" json:"capture"`
	Built              bool       `db:"built" json:"built"`
	Builds             int64      `db:"builds" json:"builds"`
	StateID            string     `db:"state_id" json:"stateId"`
	StateTasks         int64      `db:"state_tasks" json:"stateTasks"`
	StateInstance      string     `db:"state_instance" json:"stateInstance"`
	AttestedEpoch      int64      `db:"attested_epoch" json:"attestedEpoch"`
	AttestedSeq        int64      `db:"attested_seq" json:"attestedSeq"`
	AttestedRevision   int64      `db:"attested_revision" json:"attestedRevision"`
	BoundaryAt         *time.Time `db:"boundary_at" json:"boundaryAt"`
	HeartbeatAt        *time.Time `db:"heartbeat_at" json:"heartbeatAt"`
	AuditAfter         int64      `db:"audit_after" json:"auditAfter"`
	AuditOffset        int64      `db:"audit_offset" json:"auditOffset"`
	AuditIDsDone       bool       `db:"audit_ids_done" json:"auditIdsDone"`
	AuditIndexDone     bool       `db:"audit_index_done" json:"auditIndexDone"`
	AuditFound         int        `db:"audit_found" json:"auditFound"`
	AuditPasses        int        `db:"audit_passes" json:"auditPasses"`
	AuditLastFound     int        `db:"audit_last_found" json:"auditLastFound"`
	CheckedHidden      int64      `db:"checked_hidden" json:"checkedHidden"`
	CheckedShown       int64      `db:"checked_shown" json:"checkedShown"`
	Error              string     `db:"error" json:"error,omitempty"`
	CompaniesBuiltAt   *time.Time `db:"companies_built_at" json:"companiesBuiltAt"`
	SuggestionsBuiltAt *time.Time `db:"suggestions_built_at" json:"suggestionsBuiltAt"`
}

const targetColumns = `release, capture, built, builds, state_id, state_tasks, state_instance, attested_epoch,
	attested_seq, attested_revision, boundary_at, heartbeat_at, audit_after, audit_offset, audit_ids_done,
	audit_index_done, audit_found, audit_passes, audit_last_found, checked_hidden, checked_shown, error,
	companies_built_at, suggestions_built_at`

// Lost reports that an engine no longer holds what was recorded of t's state: it
// was replaced, or restored from a copy made before. A restored copy's own writes
// can carry its count past the recorded one, so after a restart the count it
// opened with has to reach it too.
func (t Target) Lost(c Capabilities) bool {
	return t.StateID != "" && (c.State.ID != t.StateID || c.State.Tasks < t.StateTasks ||
		c.Instance != t.StateInstance && c.State.Opened < t.StateTasks)
}

// Restored reports a lost state that keeps its identity: a copy of it, which
// cannot be told from the original once written to.
func (t Target) Restored(c Capabilities) bool { return t.Lost(c) && c.State.ID == t.StateID }

// ResetAudit restarts a standby's full audit, and ForgetBuilds voids everything
// built on a state that was replaced; both are searchdb_target assignments.
const (
	ResetAudit = "audit_after=0, audit_offset=0, audit_ids_done=false, audit_index_done=false, " +
		"audit_found=0, audit_passes=0, audit_last_found=0"
	ForgetBuilds = "built=false, builds=builds+1, attested_epoch=0, companies_built_at=NULL, " +
		"suggestions_built_at=NULL, " + ResetAudit
)

// Querier is a pool, a connection or a transaction.
type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

const loadState = `SELECT writer, COALESCE(candidate,''), epoch, share, stepped_at, phase, note,
	fenced, detached, interrupt, revision, candidate_proven, withdrawn, write_generation FROM searchdb_rollout WHERE singleton`

// Load reads the rollout row.
func Load(ctx context.Context, q Querier) (State, error) { return load(ctx, q, loadState) }

// LoadForUpdate reads the row and keeps others from changing it until the
// transaction of q ends.
func LoadForUpdate(ctx context.Context, q Querier) (State, error) {
	return load(ctx, q, loadState+" FOR UPDATE")
}

func load(ctx context.Context, q Querier, query string) (State, error) {
	var s State
	err := q.QueryRow(ctx, query).Scan(&s.Writer, &s.Candidate, &s.Epoch, &s.Share, &s.SteppedAt, &s.Phase, &s.Note,
		&s.Fenced, &s.Detached, &s.Interrupt, &s.Revision, &s.CandidateProven, &s.Withdrawn, &s.WriteGeneration)
	if errors.Is(err, pgx.ErrNoRows) || pgerr.IsUndefinedTable(err) {
		return State{}, ErrNotInstalled
	}
	return s, err
}

// Targets reads every registered release.
func Targets(ctx context.Context, q Querier) (map[string]Target, error) {
	rows, err := q.Query(ctx, "SELECT "+targetColumns+" FROM searchdb_target")
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByName[Target])
	if err != nil {
		return nil, err
	}
	targets := make(map[string]Target, len(list))
	for _, t := range list {
		targets[t.Release] = t
	}
	return targets, nil
}

// LockWrites waits out an ownership change and holds off the next one until tx ends.
func LockWrites(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock_shared(hashtextextended($1,0))", WriteLock)
	return err
}

// ExcludeWrites waits for every forwarded write and acknowledgement in flight.
// New writes queue behind it, so it gives up rather than stall them for long.
func ExcludeWrites(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, "SET LOCAL lock_timeout = '30s'"); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", WriteLock)
	if pgerr.IsLockNotAvailable(err) {
		return fmt.Errorf("writes are still in flight after 30s (a standby rebuild?): %w", err)
	}
	return err
}

// Mark records a change the standby must apply, committed before the write it
// belongs to leaves for an engine. skip names the release receiving that write:
// its queue consumer clears only marks older than its own read, so a mark drawn
// here would stay on it forever.
func Mark(ctx context.Context, q Querier, ids []int64, hidden bool, skip string) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := q.Exec(ctx, "SELECT searchdb_mark($1::bigint[], $2, NULLIF($3,''))", ids, hidden, skip)
	return err
}

// QueueOrphans puts the writer's pending changes that no queue entry carries,
// such as a source change that queued nothing, into the ordinary queues. Its
// drain applies them and only then clears their marks.
func QueueOrphans(ctx context.Context, q Querier, release string) error {
	_, err := q.Exec(ctx, `
		WITH marked AS (
			SELECT d.job_id, COALESCE(j.posted_at, j.created_at) AS posted,
				j.id IS NOT NULL AND j.closed_at IS NULL AND j.duplicate_of IS NULL AND NOT j.is_private AS listed
			FROM searchdb_dirty d LEFT JOIN jobs j ON j.id = d.job_id
			WHERE d.target = $1
		), orphans AS MATERIALIZED (
			SELECT * FROM marked m
			WHERE NOT EXISTS (SELECT 1 FROM search_delete_outbox o WHERE o.job_id = m.job_id)
				AND NOT (m.listed AND EXISTS (SELECT 1 FROM search_outbox o WHERE o.job_id = m.job_id))
			ORDER BY job_id
		), upserts AS (
			INSERT INTO search_outbox (job_id, job_posted_at)
			SELECT job_id, posted FROM orphans WHERE listed ORDER BY job_id
			ON CONFLICT (job_id) DO NOTHING
		)
		INSERT INTO search_delete_outbox (job_id)
		SELECT job_id FROM orphans WHERE NOT listed ORDER BY job_id
		ON CONFLICT (job_id) DO NOTHING`, release)
	if err != nil {
		return fmt.Errorf("queue unqueued changes: %w", err)
	}
	return nil
}

// WriterToken fences every write of an earlier epoch, and every write of an
// earlier generation of this one once the engine takes it.
func WriterToken(epoch, generation int64) uint64 { return uint64(epoch)<<32 | uint64(generation) } //nolint:gosec // non-negative counters

// EpochToken is the lowest token of an epoch, raised to cut off earlier ones.
func EpochToken(epoch int64) uint64 { return uint64(epoch) << 32 } //nolint:gosec // a non-negative counter

// StandbyToken is a fresh token for one delivery round to a standby.
func StandbyToken(ctx context.Context, q Querier, epoch int64) (uint64, error) {
	var low int64
	if err := q.QueryRow(ctx, "SELECT nextval('searchdb_fence_seq')").Scan(&low); err != nil {
		return 0, fmt.Errorf("standby token: %w", err)
	}
	return EpochToken(epoch) | uint64(low), nil //nolint:gosec // a non-negative counter
}
