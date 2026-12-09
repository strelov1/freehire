package cv

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/pgconv"
)

// --- db-backed repository ---

type queriesRepository struct {
	q *db.Queries
	// pool is what WithBaseSeedLock opens its transaction on.
	pool *pgxpool.Pool
}

// NewQueriesRepository adapts the generated *db.Queries to the owner-scoped Repository.
func NewQueriesRepository(q *db.Queries) Repository { return queriesRepository{q: q} }

// NewQueriesRepositoryWithLocks wraps *db.Queries with the pool Store.Tailor serializes on.
// Every wiring that calls Store.Tailor must use it.
func NewQueriesRepositoryWithLocks(q *db.Queries, pool *pgxpool.Pool) Repository {
	return queriesRepository{q: q, pool: pool}
}

// WithBaseSeedLock runs fn in a transaction holding the user's base-CV seed lock, on a
// repository bound to that transaction. Without a pool it runs fn unlocked.
func (r queriesRepository) WithBaseSeedLock(ctx context.Context, userID int64, fn func(Repository) error) error {
	if r.pool == nil {
		return fn(r)
	}
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.q.WithTx(tx)
		if err := q.LockUserBaseCVSeed(ctx, userID); err != nil {
			return err
		}
		return fn(queriesRepository{q: q})
	})
}

func (r queriesRepository) Create(ctx context.Context, userID int64, title, templateID string, data []byte) (db.CreateCVRow, error) {
	return r.q.CreateCV(ctx, db.CreateCVParams{UserID: userID, Title: title, TemplateID: templateID, Data: data})
}

func (r queriesRepository) Get(ctx context.Context, id uuid.UUID, userID int64) (db.GetCVByIDRow, error) {
	return r.q.GetCVByID(ctx, db.GetCVByIDParams{ID: id, UserID: userID})
}

func (r queriesRepository) Delete(ctx context.Context, id uuid.UUID, userID int64) (int64, error) {
	return r.q.DeleteCV(ctx, db.DeleteCVParams{ID: id, UserID: userID})
}

func (r queriesRepository) GetBase(ctx context.Context, userID int64) (db.GetBaseCVByUserRow, error) {
	return r.q.GetBaseCVByUser(ctx, userID)
}

func (r queriesRepository) ListBases(ctx context.Context, userID int64) ([]db.ListBaseCVsByUserRow, error) {
	return r.q.ListBaseCVsByUser(ctx, userID)
}

func (r queriesRepository) Duplicate(ctx context.Context, id uuid.UUID, userID int64, title string) (db.DuplicateBaseCVRow, error) {
	return r.q.DuplicateBaseCV(ctx, db.DuplicateBaseCVParams{ID: id, UserID: userID, Title: title})
}

func (r queriesRepository) CreateTailored(ctx context.Context, userID, jobID int64, baseID uuid.UUID, title, templateID string, data []byte) (db.CreateTailoredCVRow, error) {
	return r.q.CreateTailoredCV(ctx, db.CreateTailoredCVParams{
		UserID: userID, Title: title, TemplateID: templateID, Data: data,
		JobID:    pgtype.Int8{Int64: jobID, Valid: true},
		BaseCvID: pgtype.UUID{Bytes: baseID, Valid: baseID != uuid.Nil},
	})
}

func (r queriesRepository) SetSession(ctx context.Context, id uuid.UUID, userID int64, sessionID string) (int64, error) {
	return r.q.SetCVSession(ctx, db.SetCVSessionParams{
		ID: id, UserID: userID,
		AgentSessionID: pgconv.Text(sessionID),
	})
}

func (r queriesRepository) SetTracerLinks(ctx context.Context, id uuid.UUID, userID int64, enabled bool) (int64, error) {
	return r.q.SetCVTracerLinks(ctx, db.SetCVTracerLinksParams{ID: id, UserID: userID, TracerLinksEnabled: enabled})
}

func (r queriesRepository) ListTailored(ctx context.Context, userID int64) ([]db.ListTailoredCVsByUserRow, error) {
	return r.q.ListTailoredCVsByUser(ctx, userID)
}

func (r queriesRepository) SetAutopilotReport(ctx context.Context, id uuid.UUID, userID int64, report []byte) (int64, error) {
	return r.q.SetCVAutopilotReport(ctx, db.SetCVAutopilotReportParams{ID: id, UserID: userID, AutopilotReport: report})
}

func (r queriesRepository) MergeAutopilotEntry(ctx context.Context, id uuid.UUID, userID int64, entry []byte) (int64, error) {
	return r.q.MergeCVAutopilotEntry(ctx, db.MergeCVAutopilotEntryParams{ID: id, UserID: userID, Entry: entry})
}

func (r queriesRepository) GetTailoredForJob(ctx context.Context, userID, jobID int64) (db.GetTailoredCVForJobRow, error) {
	return r.q.GetTailoredCVForJob(ctx, db.GetTailoredCVForJobParams{
		UserID: userID, JobID: pgtype.Int8{Int64: jobID, Valid: true},
	})
}

func (r queriesRepository) GetAppearanceDefaults(ctx context.Context, userID int64) (db.CvAppearanceDefault, error) {
	return r.q.GetCVAppearanceDefaults(ctx, userID)
}

func (r queriesRepository) UpsertAppearanceDefaults(ctx context.Context, userID int64, templateID string, style, margins []byte) (db.CvAppearanceDefault, error) {
	return r.q.UpsertCVAppearanceDefaults(ctx, db.UpsertCVAppearanceDefaultsParams{
		UserID: userID, TemplateID: templateID, Style: style, Margins: margins,
	})
}
