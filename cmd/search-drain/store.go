package main

import (
	"context"
	"log"
	"slices"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/pgconv"
	"github.com/strelov1/freehire/internal/search/searchdrain"
)

// dbStore adapts the generated queries + pool to searchdrain.Store.
type dbStore struct {
	recovery *drainRecovery
	pool     *pgxpool.Pool
	q        *db.Queries
	marks    claimedMarks
}

func newDBStore(pool *pgxpool.Pool) *dbStore {
	return &dbStore{pool: pool, q: db.New(pool)}
}

func (s *dbStore) Claim(ctx context.Context, batch, leaseSeconds int) ([]searchdrain.Claimed, error) {
	rows, err := s.q.ClaimSearchOutboxBatch(ctx, db.ClaimSearchOutboxBatchParams{
		LeaseSeconds: int32(leaseSeconds),
		BatchSize:    int32(batch),
	})
	if err != nil {
		return nil, err
	}
	out := make([]searchdrain.Claimed, len(rows))
	for i, r := range rows {
		out[i] = searchdrain.Claimed{OutboxID: r.ID, JobID: r.JobID, ClaimedAt: r.ClaimedAt.Time}
	}
	return out, s.marks.read(ctx, s.pool, s.recovery, out)
}

func (s *dbStore) Jobs(ctx context.Context, ids []int64) ([]db.Job, error) {
	return s.q.GetJobsByIDs(ctx, ids)
}

// claimedMarks remembers, for each claimed outbox entry, the rollout mark of
// this release that its wave covers.
type claimedMarks map[int64]claimMark

func (m *claimedMarks) read(ctx context.Context, pool *pgxpool.Pool, recovery *drainRecovery, entries []searchdrain.Claimed) error {
	if recovery == nil || len(entries) == 0 {
		return nil
	}
	jobs := make([]int64, len(entries))
	for i, e := range entries {
		jobs[i] = e.JobID
	}
	revisions, err := recovery.role.marks(ctx, pool, jobs)
	if err != nil {
		return err
	}
	if *m == nil {
		*m = claimedMarks{}
	}
	for _, e := range entries {
		if revision, ok := revisions[e.JobID]; ok {
			(*m)[e.OutboxID] = claimMark{e.JobID, revision}
		} else {
			delete(*m, e.OutboxID)
		}
	}
	return nil
}

func (m claimedMarks) of(entries []searchdrain.Claimed) []claimMark {
	var marks []claimMark
	for _, e := range entries {
		if mark, ok := m[e.OutboxID]; ok {
			marks = append(marks, mark)
		}
	}
	return marks
}

func (m claimedMarks) release(entries []searchdrain.Claimed) {
	if len(m) == 0 {
		return
	}
	for _, e := range entries {
		delete(m, e.OutboxID)
	}
}

// completeChunk is how many entries one statement completes. It compares their jobs with what the
// wave read right before it deletes them, so little time is left for a change to slip in between, and
// a crawler that meets an entry on its way out waits for one chunk, not for the wave.
const completeChunk = 1000

func (s *dbStore) Complete(ctx context.Context, entries []searchdrain.Claimed) error {
	var kept int64
	defer func() {
		if kept > 0 {
			log.Printf("search-drain: %d of %d jobs changed while their wave was in flight and stay queued", kept, len(entries))
		}
	}()
	for chunk := range slices.Chunk(entries, completeChunk) {
		var arg db.CompleteSearchOutboxParams
		for _, e := range chunk {
			arg.Ids = append(arg.Ids, e.OutboxID)
			arg.JobIds = append(arg.JobIds, e.JobID)
			arg.ClaimedAt = append(arg.ClaimedAt, pgconv.Instant(e.ClaimedAt))
			arg.JobsUpdatedAt = append(arg.JobsUpdatedAt, pgconv.Instant(e.JobUpdatedAt))
		}
		var n int64
		err := s.recovery.complete(ctx, s.q, chunk, s.marks.of(chunk), func(q *db.Queries) error {
			var err error
			n, err = q.CompleteSearchOutbox(ctx, arg)
			return err
		})
		if err != nil {
			return err
		}
		s.marks.release(chunk)
		kept += n
	}
	return nil
}

func (s *dbStore) Fail(ctx context.Context, outboxID int64, errMsg string, maxAttempts int) (bool, error) {
	defer delete(s.marks, outboxID)
	row, err := s.q.RecordSearchOutboxFailure(ctx, db.RecordSearchOutboxFailureParams{
		LastError:   errMsg,
		MaxAttempts: int32(maxAttempts),
		ID:          outboxID,
	})
	if err != nil {
		return false, err
	}
	return row.FailedAt.Valid, nil
}

// deletionStore adapts the generated queries + pool to searchdrain.DeletionStore. It is a
// separate type because the two queues are different tables with the same shape, and one
// type would need Claim/Complete/Fail twice under invented names.
type deletionStore struct {
	recovery *drainRecovery
	pool     *pgxpool.Pool
	q        *db.Queries
	marks    claimedMarks
}

func newDeletionStore(pool *pgxpool.Pool) *deletionStore {
	return &deletionStore{pool: pool, q: db.New(pool)}
}

func (s *deletionStore) Claim(ctx context.Context, batch, leaseSeconds int) ([]searchdrain.Claimed, error) {
	rows, err := s.q.ClaimSearchDeleteOutboxBatch(ctx, db.ClaimSearchDeleteOutboxBatchParams{
		LeaseSeconds: int32(leaseSeconds),
		BatchSize:    int32(batch),
	})
	if err != nil {
		return nil, err
	}
	out := make([]searchdrain.Claimed, len(rows))
	for i, r := range rows {
		out[i] = searchdrain.Claimed{OutboxID: r.ID, JobID: r.JobID}
	}
	return out, s.marks.read(ctx, s.pool, s.recovery, out)
}

func (s *deletionStore) Complete(ctx context.Context, entries []searchdrain.Claimed) error {
	for chunk := range slices.Chunk(entries, completeChunk) {
		ids := make([]int64, len(chunk))
		for i, e := range chunk {
			ids[i] = e.OutboxID
		}
		if err := s.recovery.complete(ctx, s.q, chunk, s.marks.of(chunk), func(q *db.Queries) error {
			return q.CompleteSearchDeleteOutbox(ctx, ids)
		}); err != nil {
			return err
		}
		s.marks.release(chunk)
	}
	return nil
}

func (s *deletionStore) Fail(ctx context.Context, outboxID int64, errMsg string, maxAttempts int) (bool, error) {
	defer delete(s.marks, outboxID)
	// The statement owns the dead-letter threshold and returns the decision, so this does
	// not recompute it — the same shape as dbStore.Fail above.
	failedAt, err := s.q.RecordSearchDeleteOutboxFailure(ctx, db.RecordSearchDeleteOutboxFailureParams{
		LastError:   errMsg,
		MaxAttempts: int32(maxAttempts),
		ID:          outboxID,
	})
	if err != nil {
		return false, err
	}
	return failedAt.Valid, nil
}
