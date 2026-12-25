package employer

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/strelov1/freehire/internal/platform/json"

	"github.com/strelov1/freehire/internal/ingest/applyform"
	"github.com/strelov1/freehire/internal/job/job"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/pgconv"
	"github.com/strelov1/freehire/internal/platform/pgerr"
)

// Compile-time proof that QueriesRepository satisfies both Repository and JobRepository —
// one adapter for the whole package, matching Service's own single-type shape.
var (
	_ Repository    = (*QueriesRepository)(nil)
	_ JobRepository = (*QueriesRepository)(nil)
)

// QueriesRepository adapts *db.Queries to Repository. Every write is a single
// INSERT/UPDATE/DELETE except Update, which needs the pool for its own transaction — see
// Update's own doc comment for why (the same reason moderation.QueriesRepository carries one).
type QueriesRepository struct {
	q    *db.Queries
	pool *pgxpool.Pool
}

// NewQueriesRepository constructs a QueriesRepository.
func NewQueriesRepository(q *db.Queries, pool *pgxpool.Pool) *QueriesRepository {
	return &QueriesRepository{q: q, pool: pool}
}

// InsertPending reserves the slug, under the per-user actor lock (LockEmployerActor) that
// keeps a concurrent invitation acceptance from making the same user a member elsewhere.
func (r *QueriesRepository) InsertPending(ctx context.Context, userID int64, companySlug, companyName, workEmail string) (Account, error) {
	var row db.CompanyAccount
	err := r.asActor(ctx, userID, func(q *db.Queries) error {
		var err error
		row, err = q.InsertPendingCompanyAccount(ctx, db.InsertPendingCompanyAccountParams{
			UserID:      userID,
			CompanySlug: companySlug,
			CompanyName: companyName,
			WorkEmail:   workEmail,
		})
		return err
	})
	if name, ok := pgerr.UniqueViolationConstraint(err); ok {
		if name == "company_accounts_pkey" {
			return Account{}, ErrAlreadyHasAccount
		}
		return Account{}, ErrCompanyAlreadyClaimed
	}
	// No row: the user is a member of another company's team.
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrAlreadyHasAccount
	}
	if err != nil {
		return Account{}, err
	}
	return fromRow(row), nil
}

// GetByUserID reads the account the user acts for, as its claimant or as a member. A
// member's Account is the company's, with WorkEmail set to the member's own address.
func (r *QueriesRepository) GetByUserID(ctx context.Context, userID int64) (Account, error) {
	row, err := r.q.GetCompanyAccountForUser(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrNotFound
	}
	if err != nil {
		return Account{}, err
	}
	return Account{
		UserID:           row.UserID,
		CompanySlug:      row.CompanySlug,
		CompanyName:      row.CompanyName,
		WorkEmail:        row.ActingEmail,
		Member:           row.Member,
		Role:             row.Role,
		Status:           Status(row.Status),
		VerifiedAt:       pgconv.TimePtr(row.VerifiedAt),
		EmailConfirmedAt: pgconv.TimePtr(row.EmailConfirmedAt),
		CreatedAt:        row.CreatedAt.Time,
	}, nil
}

func (r *QueriesRepository) ListPending(ctx context.Context) ([]PendingAccount, error) {
	rows, err := r.q.ListPendingCompanyAccounts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]PendingAccount, len(rows))
	for i, row := range rows {
		out[i] = PendingAccount{Account: fromRow(row.CompanyAccount), Website: row.Website}
	}
	return out, nil
}

func (r *QueriesRepository) ConfirmEmail(ctx context.Context, userID int64) (Account, error) {
	row, err := r.q.ConfirmCompanyAccountEmail(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrClaimNotPending
	}
	if err != nil {
		return Account{}, err
	}
	return fromRow(row), nil
}

func (r *QueriesRepository) Activate(ctx context.Context, userID int64) (Account, error) {
	row, err := r.q.ActivateCompanyAccount(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrClaimNotPending
	}
	if err != nil {
		return Account{}, err
	}
	return fromRow(row), nil
}

func (r *QueriesRepository) Revoke(ctx context.Context, userID int64) (Account, error) {
	row, err := r.q.RevokeCompanyAccount(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrNotFound
	}
	if err != nil {
		return Account{}, err
	}
	return fromRow(row), nil
}

func (r *QueriesRepository) DeletePending(ctx context.Context, userID int64) error {
	n, err := r.q.DeleteCompanyAccount(ctx, userID)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrClaimNotPending
	}
	return nil
}

// ResolveCanonicalSlug reads company_slug_aliases by candidate: a no-match (candidate names
// no retired alias) is the ordinary case, not an error, so it returns candidate unchanged.
func (r *QueriesRepository) ResolveCanonicalSlug(ctx context.Context, candidate string) (string, error) {
	canonical, err := r.q.GetCompanySlugAlias(ctx, candidate)
	if errors.Is(err, pgx.ErrNoRows) {
		return candidate, nil
	}
	if err != nil {
		return "", err
	}
	return canonical, nil
}

func (r *QueriesRepository) ExistingCompany(ctx context.Context, slug string) (string, string, bool, error) {
	row, err := r.q.GetCompany(ctx, slug)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, err
	}
	return row.Name, websiteOf(row.CompanyInfo), true, nil
}

func (r *QueriesRepository) SeedCompanyWebsite(ctx context.Context, slug, name, website string) error {
	return r.q.SeedCompanyAccountWebsite(ctx, db.SeedCompanyAccountWebsiteParams{
		Slug:    slug,
		Name:    name,
		Website: website,
	})
}

// UpdateCompanyProfile builds the company_info merge object from Description/Website (only
// the keys the patch actually supplies — an unset field is simply absent from the object,
// so the SQL's merge leaves that key alone) and applies the rest via COALESCE-guarded
// params (nil = unchanged). Industries is applied through the existing SetCompanyIndustries
// separately, only when the patch supplies it — it replaces the whole array, and
// immediately zeroes industries_derived (SetCompanyIndustries' own documented behavior),
// which is correct here too: a company just curated by its own employer must not keep
// matching through a stale derived value.
func (r *QueriesRepository) UpdateCompanyProfile(ctx context.Context, slug string, patch CompanyProfilePatch) error {
	infoPatch := map[string]string{}
	if patch.Description != nil {
		infoPatch["description"] = *patch.Description
	}
	if patch.Website != nil {
		infoPatch["website"] = *patch.Website
	}
	infoJSON, err := json.Marshal(infoPatch)
	if err != nil {
		return err
	}

	if err := r.q.SetCompanyAccountProfile(ctx, db.SetCompanyAccountProfileParams{
		Slug:             slug,
		Tagline:          pgconv.TextFromPtr(patch.Tagline),
		CompanyInfoPatch: infoJSON,
		YearFounded:      pgconv.Int4(patch.YearFounded),
		EmployeeCount:    pgconv.Int4(patch.EmployeeCount),
		HqCountry:        pgconv.TextFromPtr(patch.HqCountry),
		Subindustry:      pgconv.TextFromPtr(patch.Subindustry),
	}); err != nil {
		return err
	}

	if patch.Industries != nil {
		if _, err := r.q.SetCompanyIndustries(ctx, db.SetCompanyIndustriesParams{
			Slug:       slug,
			Industries: patch.Industries,
		}); err != nil {
			return err
		}
	}
	return nil
}

// BySlug loads a job of the actor's company team by its public slug. Scoped in Go, not
// SQL, matching moderation.QueriesRepository.BySlug's own shape: a missing row, a creator
// outside the team, a different source, or (defensively — jobSource rows are never private)
// is_private all collapse to the one ErrJobNotFound the caller cannot distinguish further.
func (r *QueriesRepository) BySlug(ctx context.Context, actorID int64, slug string) (job.Job, job.Extras, error) {
	row, err := r.q.GetJobBySlug(ctx, slug)
	if errors.Is(err, pgx.ErrNoRows) {
		return job.Job{}, job.Extras{}, ErrJobNotFound
	}
	if err != nil {
		return job.Job{}, job.Extras{}, err
	}
	if row.Source != jobSource || !row.CreatedBy.Valid || row.IsPrivate {
		return job.Job{}, job.Extras{}, ErrJobNotFound
	}
	ours, err := r.Teammates(ctx, actorID, row.CreatedBy.Int64)
	if err != nil {
		return job.Job{}, job.Extras{}, err
	}
	if !ours {
		return job.Job{}, job.Extras{}, ErrJobNotFound
	}
	return job.FromRow(row)
}

// Teammates reports whether other is actorID or acts for the same company (employer_team).
func (r *QueriesRepository) Teammates(ctx context.Context, actorID, otherID int64) (bool, error) {
	return r.q.EmployerTeamIncludes(ctx, db.EmployerTeamIncludesParams{ActorID: actorID, OtherID: otherID})
}

// ListMine returns the vacancies of actorID's company: the ones its team authored (open and
// closed) and the open ones collected from other sources, open first. Each row goes through
// the same job.FromRow every other read path uses.
func (r *QueriesRepository) ListMine(ctx context.Context, actorID int64) ([]job.Job, []job.Extras, error) {
	own, err := r.q.ListEmployerJobs(ctx, actorID)
	if err != nil {
		return nil, nil, err
	}
	collected, err := r.q.ListEmployerCollectedJobs(ctx, actorID)
	if err != nil {
		return nil, nil, err
	}
	rows := slices.Concat(own, collected)
	// Open first, then newest first, across the two sets.
	slices.SortStableFunc(rows, func(a, b db.Job) int {
		return cmp.Or(
			cmp.Compare(btoi(a.ClosedAt.Valid), btoi(b.ClosedAt.Valid)),
			b.CreatedAt.Time.Compare(a.CreatedAt.Time),
		)
	})
	jobs := make([]job.Job, len(rows))
	extras := make([]job.Extras, len(rows))
	for i, row := range rows {
		j, x, err := job.FromRow(row)
		if err != nil {
			return nil, nil, err
		}
		jobs[i], extras[i] = j, x
	}
	return jobs, extras, nil
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Update writes the full resulting row for an employer-owned job and enqueues it to
// search_outbox in the SAME transaction — mirroring moderation.QueriesRepository.Update
// exactly (see that method's own comment): an edit changes the title/description/derived
// facets search shows, and writing the row without queueing it would leave Meilisearch
// serving the stale content until the next full `make reindex`, which this repo's own ops
// docs note can be hours away. The query's own created_by/source scope (see
// UpdateEmployerJob) means a slug that is missing, another owner's, or another source's
// affects no row (ErrNoRows -> ErrJobNotFound) — the same belt-and-suspenders BySlug already
// applies on the read side.
func (r *QueriesRepository) Update(ctx context.Context, actorID int64, slug string, f job.Fields) (job.Job, job.Extras, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return job.Job{}, job.Extras{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	qtx := r.q.WithTx(tx)
	id, err := qtx.UpdateEmployerJob(ctx, f.UpdateEmployerParams(slug, actorID))
	if errors.Is(err, pgx.ErrNoRows) {
		return job.Job{}, job.Extras{}, ErrJobNotFound
	}
	if err != nil {
		return job.Job{}, job.Extras{}, err
	}
	if err := qtx.EnqueueSearchOutbox(ctx, id); err != nil {
		return job.Job{}, job.Extras{}, fmt.Errorf("enqueue search outbox: %w", err)
	}
	// The write returns the id only; read the complete row back in the same transaction.
	row, err := qtx.GetJob(ctx, id)
	if err != nil {
		return job.Job{}, job.Extras{}, fmt.Errorf("read back employer job: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return job.Job{}, job.Extras{}, err
	}
	return job.FromRow(row)
}

// SaveForm stores the questions of an on-site vacancy, replacing any it had: apply_forms is
// keyed by job_id, so one vacancy has at most one current form.
func (r *QueriesRepository) SaveForm(ctx context.Context, j job.Job, form applyform.Form) error {
	payload, err := json.Marshal(form)
	if err != nil {
		return fmt.Errorf("encode questions: %w", err)
	}
	return r.q.UpsertApplyForm(ctx, db.UpsertApplyFormParams{
		JobID:    j.Fields().ID,
		Provider: form.Provider,
		Payload:  payload,
	})
}

// Close soft-closes an employer-owned job. closedCount is 0 both when the row does not
// exist/is not owned by actorID and when it was already closed (CloseEmployerJob's own
// closed_at IS NULL guard) — Close does not distinguish the two, because BySlug already ran
// first in every real call path (see Service.CloseVacancy) and settled ownership/existence;
// by the time this runs, 0 can only mean "already closed", which is success, not an error.
func (r *QueriesRepository) Close(ctx context.Context, actorID int64, slug string) error {
	_, err := r.q.CloseEmployerJob(ctx, db.CloseEmployerJobParams{
		PublicSlug: slug,
		ActorID:    actorID,
	})
	return err
}

// Delete soft-deletes an employer-owned job (DeleteEmployerJob). As with Close, ownership was
// settled by BySlug first, so there is nothing to report when no row changed.
func (r *QueriesRepository) Delete(ctx context.Context, actorID int64, slug string) error {
	_, err := r.q.DeleteEmployerJob(ctx, db.DeleteEmployerJobParams{PublicSlug: slug, ActorID: actorID})
	return err
}

// fromRow maps the generated db row to the package domain type.
func fromRow(row db.CompanyAccount) Account {
	return Account{
		UserID:           row.UserID,
		CompanySlug:      row.CompanySlug,
		CompanyName:      row.CompanyName,
		WorkEmail:        row.WorkEmail,
		Status:           Status(row.Status),
		VerifiedAt:       pgconv.TimePtr(row.VerifiedAt),
		EmailConfirmedAt: pgconv.TimePtr(row.EmailConfirmedAt),
		CreatedAt:        row.CreatedAt.Time,
	}
}

// websiteOf reads company_info's "website" key, "" when absent, blank, or the JSON is
// unreadable — an unusable value is never an error here, matching logodomain.Domain's own
// "unusable input is not an error" stance one layer up.
func websiteOf(companyInfo json.RawMessage) string {
	if len(companyInfo) == 0 {
		return ""
	}
	var fields struct {
		Website string `json:"website"`
	}
	if err := json.Unmarshal(companyInfo, &fields); err != nil {
		return ""
	}
	return fields.Website
}

// Reopen undoes this actor's own close (ReopenEmployerJob) and queues the row for search.
func (r *QueriesRepository) Reopen(ctx context.Context, actorID int64, slug string) (bool, error) {
	n, err := r.q.ReopenEmployerJob(ctx, db.ReopenEmployerJobParams{PublicSlug: slug, ActorID: actorID})
	return n > 0, err
}

// asActor runs fn in a transaction holding userID's employer-actor lock, so a claim and an
// invitation acceptance for the same user never both pass their "acts for no company yet"
// checks.
func (r *QueriesRepository) asActor(ctx context.Context, userID int64, fn func(q *db.Queries) error) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := r.q.WithTx(tx)
	if err := q.LockEmployerActor(ctx, userID); err != nil {
		return err
	}
	if err := fn(q); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
