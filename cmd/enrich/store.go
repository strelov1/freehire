package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/strelov1/freehire/internal/platform/json"

	"github.com/strelov1/freehire/internal/ai/enrich"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/outbox"
	"github.com/strelov1/freehire/internal/platform/pgconv"
)

// dbStore adapts the generated queries + connection pool to enrich.Store. It is the
// only place the runner's domain operations meet the DB layer; the success path
// (SetJobEnrichment + DeleteEnrichmentEntry) runs in one transaction here.
type dbStore struct {
	pool           *pgxpool.Pool
	q              *db.Queries
	includeNonTech bool
}

func newDBStore(pool *pgxpool.Pool, includeNonTech bool) *dbStore {
	return &dbStore{pool: pool, q: db.New(pool), includeNonTech: includeNonTech}
}

// enqueueChunk is how many jobs one EnqueuePendingJobs call queues: small enough that each
// commits in seconds, so ingest's enqueue never waits long on its keys.
const enqueueChunk = 5000

// enqueuePassChunks bounds the catalogue pass one run advances. The pass used to restart from
// the newest id every hourly run and read every open posting (~900 chunks, ~25 minutes of disk
// reads an hour); now each run takes this slice and the pass resumes where the last run left it,
// a full lap in about fifteen runs. New postings do not wait for the lap: the top pass covers them.
const enqueuePassChunks = 60

// Cursor names in marker_pass_cursors.
const (
	// enqueueTopCursor is the highest job id the last top pass covered.
	enqueueTopCursor = "enrich-enqueue-top"
	// enqueueSweepCursor is where the catalogue pass resumes: the lowest id it took ("" = the top).
	enqueueSweepCursor = "enrich-enqueue-sweep"
	// reapCursor is the queue job_id the reap resumes after ("" = the start).
	reapCursor = "enrich-reap"
)

// Enqueue queues what a run should consider, in committed chunks, so a run stopped mid-way keeps
// what it queued. Two walks, both newest-first:
//   - the top pass, everything written since the last run's top pass (id above its cursor), so a
//     fresh posting is queued on the next run;
//   - a bounded slice of the catalogue pass, which catches what the top pass cannot: an older
//     posting that became eligible later (a body hydrated afterwards, a target version bump).
func (s *dbStore) Enqueue(ctx context.Context, targetVersion int) (int64, error) {
	top, err := s.q.MaxJobID(ctx)
	if err != nil {
		return 0, err
	}
	floor, err := s.cursor(ctx, enqueueTopCursor)
	if err != nil {
		return 0, err
	}
	total, _, err := s.enqueueWalk(ctx, targetVersion, 0, floor, math.MaxInt)
	if err != nil {
		return total, err
	}
	if err := s.setCursor(ctx, enqueueTopCursor, top); err != nil {
		return total, err
	}

	before, err := s.cursor(ctx, enqueueSweepCursor)
	if err != nil {
		return total, err
	}
	n, next, err := s.enqueueWalk(ctx, targetVersion, before, 0, enqueuePassChunks)
	total += n
	if err != nil {
		return total, err
	}
	return total, s.setCursor(ctx, enqueueSweepCursor, next)
}

// enqueueWalk queues chunks below before (0 = the top) and above floor, at most maxChunks of
// them, and returns where a later walk resumes: 0 once nothing is left below.
func (s *dbStore) enqueueWalk(ctx context.Context, targetVersion int, before, floor int64, maxChunks int) (int64, int64, error) {
	var total int64
	for range maxChunks {
		r, err := s.q.EnqueuePendingJobs(ctx, db.EnqueuePendingJobsParams{
			BeforeID:       before,
			AboveID:        floor,
			TargetVersion:  int32(targetVersion), //nolint:gosec // enrich.Version, a small constant
			IncludeNonTech: s.includeNonTech,
			ChunkSize:      enqueueChunk,
		})
		if err != nil {
			return total, before, err
		}
		total += r.Enqueued
		if r.LastID == 0 {
			return total, 0, nil
		}
		before = r.LastID
	}
	return total, before, nil
}

// cursor reads a resume point; an absent or empty one is 0.
func (s *dbStore) cursor(ctx context.Context, name string) (int64, error) {
	v, err := s.q.GetMarkerPassCursor(ctx, name)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && v == "") {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	id, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("cursor %s: %w", name, err)
	}
	return id, nil
}

func (s *dbStore) setCursor(ctx context.Context, name string, id int64) error {
	return s.q.SetMarkerPassCursor(ctx, db.SetMarkerPassCursorParams{Pass: name, AfterCompany: strconv.FormatInt(id, 10)})
}

// Claim takes a wave of queue entries, jobs with no dictionary category first: the model's
// answer is the only category those postings get, so they go ahead of the rest of the queue.
// The rest of the wave comes from the general freshest-first claim. The two claims commit
// separately; an entry the first took carries a fresh lease, so the second cannot take it again.
func (s *dbStore) Claim(ctx context.Context, batch, leaseSeconds int) ([]enrich.Claimed, error) {
	first, err := s.q.ClaimUncategorizedEnrichmentBatch(ctx, db.ClaimUncategorizedEnrichmentBatchParams{
		LeaseSeconds: int32(leaseSeconds),
		BatchSize:    int32(batch),
	})
	if err != nil {
		return nil, err
	}
	out := make([]enrich.Claimed, 0, batch)
	for _, r := range first {
		out = append(out, enrich.Claimed{OutboxID: r.ID, JobID: r.JobID, TargetVersion: int(r.TargetVersion)})
	}
	if len(out) >= batch {
		return out, nil
	}

	rest, err := s.q.ClaimEnrichmentBatch(ctx, db.ClaimEnrichmentBatchParams{
		LeaseSeconds: int32(leaseSeconds),     //nolint:gosec // the lease is a few hundred seconds
		BatchSize:    int32(batch - len(out)), //nolint:gosec // smaller than batch, which the first claim already took as int32
	})
	if err != nil {
		// The first claim committed; its entries return to the queue when their lease expires.
		return nil, err
	}
	for _, r := range rest {
		out = append(out, enrich.Claimed{OutboxID: r.ID, JobID: r.JobID, TargetVersion: int(r.TargetVersion)})
	}
	return out, nil
}

// reapChunk is how many queue entries one DeleteIneligibleEnrichmentOutbox call reads, so each
// statement stays short however long the queue grows.
const reapChunk = 100_000

// reapChunksPerRun bounds the queue one run reads. Each chunk probes jobs for every entry, and
// a multi-million queue read whole every hour was one of the database's largest disk readers;
// claims skip an ineligible entry anyway, so reaping it a few runs later costs nothing.
const reapChunksPerRun = 10

// Reap walks the queue in job_id chunks from where the last run stopped, until it has deleted
// maxRows entries or read reapChunksPerRun chunks, and wraps to the start at the queue's end. A
// chunk cut short by maxRows is read again next run, so its remaining entries are not skipped.
func (s *dbStore) Reap(ctx context.Context, maxRows int) (int64, error) {
	after, err := s.cursor(ctx, reapCursor)
	if err != nil {
		return 0, err
	}
	var reaped int64
	for range reapChunksPerRun {
		r, err := s.q.DeleteIneligibleEnrichmentOutbox(ctx, db.DeleteIneligibleEnrichmentOutboxParams{
			AfterJobID: after,
			ChunkSize:  reapChunk,
			MaxRows:    int32(int64(maxRows) - reaped), //nolint:gosec // bounded by maxRows, an int32-sized limit
		})
		if err != nil {
			return reaped, err
		}
		reaped += r.Deleted
		if reaped >= int64(maxRows) {
			break
		}
		after = r.LastJobID
		if after == 0 {
			break
		}
	}
	return reaped, s.setCursor(ctx, reapCursor, after)
}

func (s *dbStore) Job(ctx context.Context, id int64) (enrich.JobInput, error) {
	j, err := s.q.GetJob(ctx, id)
	if err != nil {
		return enrich.JobInput{}, err
	}
	return enrich.JobInput{
		Title:       j.Title,
		Company:     j.Company,
		Location:    j.Location,
		Remote:      j.Remote,
		Description: j.Description,
		URL:         j.URL,
		// The dictionary-derived country/region columns tell the prompt builder to skip
		// the geo ask when geography is already pinned (see enrich.GeoPinned).
		GeoPinned: enrich.GeoPinned(j.Countries, j.Regions),
		// A curated hint for a hand-picked set of known outsourcing/outstaffing
		// companies (see enrich.CompanyTypeHints); empty for every other company.
		CompanyTypeHint: enrich.CompanyTypeHints[j.CompanySlug],
	}, nil
}

func (s *dbStore) Complete(ctx context.Context, entry enrich.Claimed, payload json.RawMessage) error {
	if entry.TargetVersion < math.MinInt32 || entry.TargetVersion > math.MaxInt32 {
		return fmt.Errorf("enrichment target version is outside the database integer range")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	qtx := s.q.WithTx(tx)
	if _, err := qtx.LockJobForEnrichmentCompletion(ctx, entry.JobID); err != nil {
		return fmt.Errorf("lock enrichment posting: %w", err)
	}
	owns, err := qtx.HasEnrichmentCompletionClaim(ctx, db.HasEnrichmentCompletionClaimParams{OutboxID: entry.OutboxID, JobID: entry.JobID, TargetVersion: int32(entry.TargetVersion)})
	if err != nil {
		return fmt.Errorf("check enrichment claim: %w", err)
	}
	if !owns {
		return tx.Commit(ctx)
	}
	if err := qtx.SetJobEnrichment(ctx, db.SetJobEnrichmentParams{
		Enrichment:        payload,
		EnrichedAt:        pgconv.Instant(time.Now()),
		EnrichmentVersion: int32(entry.TargetVersion),
		ID:                entry.JobID,
	}); err != nil {
		return fmt.Errorf("set enrichment: %w", err)
	}
	// The enrichment.* facets (seniority, salary, category...) live in the search document,
	// so the job goes back on the drain; without it they reached search only at a full rebuild.
	// Requeue, not Enqueue: ingest queued a new job minutes ago, and if the drain has that
	// entry claimed, a DO NOTHING enqueue would be deleted with it, facets unpushed.
	if err := qtx.RequeueSearchOutbox(ctx, entry.JobID); err != nil {
		return fmt.Errorf("enqueue search outbox: %w", err)
	}
	if err := qtx.DeleteEnrichmentEntry(ctx, entry.OutboxID); err != nil {
		return fmt.Errorf("delete outbox entry: %w", err)
	}
	return tx.Commit(ctx)
}

func (s *dbStore) Fail(ctx context.Context, outboxID int64, errMsg string, policy outbox.FailurePolicy) (bool, error) {
	row, err := s.q.RecordEnrichmentFailure(ctx, db.RecordEnrichmentFailureParams{
		LastError:         errMsg,
		PostingAtFault:    policy.AtFault,
		MaxAttempts:       int32(policy.MaxAttempts),
		UpstreamGraceDays: int32(policy.UpstreamGraceDays),
		ID:                outboxID,
	})
	if err != nil {
		return false, err
	}
	return row.FailedAt.Valid, nil
}
