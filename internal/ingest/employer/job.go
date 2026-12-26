package employer

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/yuin/goldmark"
	gmhtml "github.com/yuin/goldmark/renderer/html"

	"github.com/strelov1/freehire/internal/ingest/applyform"
	"github.com/strelov1/freehire/internal/ingest/moderation"
	"github.com/strelov1/freehire/internal/job/job"
	"github.com/strelov1/freehire/internal/job/jobderive"
	"github.com/strelov1/freehire/internal/platform/htmltext"
)

// jobSource is the source identity every vacancy this package writes carries — never
// editable per-posting, unlike moderation's Source (which defaults to "manual" but accepts
// the posting's real origin). See employer-job-authoring's spec.
const jobSource = job.EmployerSource

// ErrJobNotFound is a missing, not-owned, or not-employer-authored edit/close target.
var ErrJobNotFound = errors.New("employer: vacancy not found")

// ErrURLTaken is a create whose URL already identifies a vacancy a DIFFERENT employer
// account owns — refused rather than silently taken over. Re-creating under the same URL by
// its OWN owner is not an error; see CreateVacancy.
var ErrURLTaken = errors.New("employer: this URL is already used by another employer's vacancy")

// ApplyMode is how a candidate applies to a vacancy, chosen when it is created and fixed
// after: the mode is carried by the vacancy's external id (job.IsDirectApply), which is
// never recomputed.
type ApplyMode string

const (
	// ApplyExternal links out to the employer's own page — the vacancy's URL. The zero
	// value means this, so a caller that predates the choice keeps its behaviour.
	ApplyExternal ApplyMode = "external"
	// ApplyFreehire takes applications on freehire. The vacancy has no URL and carries
	// the employer's own questions.
	ApplyFreehire ApplyMode = "freehire"
)

// resolve maps the zero value to ApplyExternal and refuses a word it does not know.
func (m ApplyMode) resolve() (ApplyMode, error) {
	switch m {
	case "", ApplyExternal:
		return ApplyExternal, nil
	case ApplyFreehire:
		return ApplyFreehire, nil
	}
	return "", fmt.Errorf("%w: apply mode must be %q or %q", ErrInvalid, ApplyExternal, ApplyFreehire)
}

func modeOf(f job.Fields) ApplyMode {
	if job.IsDirectApply(f.Source, f.ExternalID) {
		return ApplyFreehire
	}
	return ApplyExternal
}

// questionsForm builds the stored form, mapping a refusal onto this package's ErrInvalid
// so the handler renders it as a 400 like every other validation failure.
func questionsForm(qs []applyform.EmployerQuestion) (applyform.Form, error) {
	form, err := applyform.FreehireForm(qs)
	if err != nil {
		return applyform.Form{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	return form, nil
}

// Minter mints a live vacancy from validated content. moderation.Service satisfies it —
// the same seam internal/ingest/submission already uses to mint an approved submission,
// reused here so Create's validation, derivation, upsert, and enrichment enqueue are not
// duplicated for a third write path.
type Minter interface {
	Create(ctx context.Context, actorID int64, in moderation.CreateInput) (job.Job, job.Extras, error)
}

// JobRepository is the persistence contract for an employer's own vacancies, expressed in
// the job package's domain types. "Own" is the company team's (employer_team, migration
// 0271): every actor-scoped method reaches the vacancies anyone in actorID's team created.
type JobRepository interface {
	// Teammates reports whether otherID is actorID or acts for the same company.
	Teammates(ctx context.Context, actorID, otherID int64) (bool, error)
	// BySlug loads a vacancy by its public slug, scoped to the jobSource-authored postings of
	// actorID's team; ErrJobNotFound for anything else (missing, another company's, another
	// source's, or private).
	BySlug(ctx context.Context, actorID int64, slug string) (job.Job, job.Extras, error)
	// ListMine returns the dashboard list: the vacancies actorID's team created through this
	// path (open and closed) and the open ones of its company collected from other sources,
	// open first, newest first.
	ListMine(ctx context.Context, actorID int64) ([]job.Job, []job.Extras, error)
	// SaveForm stores (replacing) the questions of an on-site vacancy as its apply_forms
	// row. The vacancy is one this account already owns: a fresh mint, or a BySlug load.
	SaveForm(ctx context.Context, j job.Job, form applyform.Form) error
	// Update writes the full resulting row, scoped the same way BySlug reads.
	Update(ctx context.Context, actorID int64, slug string, f job.Fields) (job.Job, job.Extras, error)
	// Close soft-closes the vacancy (closed_reason='employer_closed'). Idempotent: closing
	// an already-closed vacancy is a no-op, not an error — ownership is the caller's job
	// (via a preceding BySlug), not this method's.
	Close(ctx context.Context, actorID int64, slug string) error
	// Delete soft-deletes the vacancy for good (closed_reason='employer_deleted'): it leaves
	// every list and the public page, and Reopen does not bring it back. Ownership is the
	// caller's job, as for Close.
	Delete(ctx context.Context, actorID int64, slug string) error
	// Reopen undoes a close this account made (closed_reason='employer_closed') and
	// reports whether there was one to undo; ownership is the caller's job, as for Close.
	Reopen(ctx context.Context, actorID int64, slug string) (bool, error)
}

// VacancyInput is the employer-supplied content for a new vacancy. Title is required, and
// so is URL in the external apply mode (Validate lives on moderation.CreateInput, which
// Create ultimately builds and delegates to — see CreateVacancy). In the freehire mode
// there is no URL and Questions are the employer's own. Company is deliberately absent: it
// is always the account's own locked company name, never request content.
type VacancyInput struct {
	ApplyMode   ApplyMode
	Questions   []applyform.EmployerQuestion
	URL         string
	Title       string
	Location    string
	Remote      bool
	Description string
	PostedAt    *time.Time

	Skills         []string
	Regions        []string
	Cities         []string
	WorkMode       string
	EmploymentType string
	Seniority      string
	SalaryMin      *int
	SalaryMax      *int
	SalaryCurrency string
	SalaryPeriod   string
}

// VacancyPatch is a partial edit: a nil field is left unchanged. URL and the company
// identity are not present — see employer-job-authoring's spec for why neither is editable.
// ApplyMode may restate the vacancy's mode but never change it; Questions replaces the
// questions of an on-site vacancy and is refused on an external one.
type VacancyPatch struct {
	ApplyMode   *ApplyMode
	Questions   *[]applyform.EmployerQuestion
	Title       *string
	Location    *string
	Remote      *bool
	Description *string
	PostedAt    *time.Time
}

func (p VacancyPatch) validate() error {
	if p.Title != nil && strings.TrimSpace(*p.Title) == "" {
		return fmt.Errorf("%w: title must not be empty", ErrInvalid)
	}
	if err := moderation.CheckLocation(stringOr(p.Location, "")); err != nil {
		return err
	}
	if p.Description != nil {
		return requireDescription(*p.Description)
	}
	return nil
}

// descriptionMarkdown renders the employer's description, written as Markdown or plain text in
// the dashboard's textarea, to the HTML every description is stored and shown as. Hard wraps
// keep a single line break a break; raw HTML passes through for the sanitizer downstream, so a
// client that already sends HTML keeps working.
var descriptionMarkdown = goldmark.New(goldmark.WithRendererOptions(gmhtml.WithHardWraps(), gmhtml.WithUnsafe()))

// descriptionHTML is descriptionMarkdown applied to one description. A render error (it writes
// to memory, so in practice none) keeps the text as given.
func descriptionHTML(md string) string {
	var b strings.Builder
	if err := descriptionMarkdown.Convert([]byte(md), &b); err != nil {
		return md
	}
	return b.String()
}

// requireDescription refuses a vacancy whose description reads as nothing once its markup
// is stripped. Search keeps such a posting out (search.DescriptionMissing), so an employer
// would publish it and never find it again; refusing it here is the honest version of that.
func requireDescription(description string) error {
	if strings.TrimSpace(htmltext.ToText(description)) == "" {
		return fmt.Errorf("%w: a description is required", ErrInvalid)
	}
	return nil
}

// ListVacancies returns userID's dashboard list: the vacancies its team published through
// this path and the open ones of its company collected from other sources (read-only for the
// employer), open first. Gated on ActiveAccount like every other employer capability except MyAccount
// itself.
func (s *Service) ListVacancies(ctx context.Context, userID int64) ([]job.Job, []job.Extras, error) {
	if _, err := s.ActiveAccount(ctx, userID); err != nil {
		return nil, nil, err
	}
	return s.jobs.ListMine(ctx, userID)
}

// CreateVacancy publishes a new vacancy for userID's own claimed company, or idempotently
// updates/reopens it when in.URL already identifies a vacancy of the SAME company team (see
// employer-job-authoring's "re-creating reopens" requirement — UpsertManualJob's own
// ON CONFLICT clears closed_at, so no separate reopen path is needed). A URL already owned
// by a DIFFERENT company is refused as ErrURLTaken, never overwritten: the mint sets
// moderation.CreateInput.Employer, so the ownership check is made inside the upsert
// itself (its conflict updates only a row of the caller's team). No pre-check races it, and
// no change of team membership between a check and the write can cross companies.
func (s *Service) CreateVacancy(ctx context.Context, userID int64, in VacancyInput) (job.Job, job.Extras, error) {
	mode, err := in.ApplyMode.resolve()
	if err != nil {
		return job.Job{}, job.Extras{}, err
	}
	// Rendered before the check, so it reads what search will index ("---" is only an <hr>).
	in.Description = descriptionHTML(in.Description)
	if err := requireDescription(in.Description); err != nil {
		return job.Job{}, job.Extras{}, err
	}
	acc, err := s.managementAccount(ctx, userID)
	if err != nil {
		return job.Job{}, job.Extras{}, err
	}
	if mode == ApplyFreehire {
		return s.createOnSite(ctx, userID, acc, in)
	}
	if len(in.Questions) > 0 {
		return job.Job{}, job.Extras{}, fmt.Errorf("%w: only a vacancy taking applications on freehire has questions", ErrInvalid)
	}
	if strings.TrimSpace(in.URL) == "" {
		return job.Job{}, job.Extras{}, fmt.Errorf("%w: url is required", ErrInvalid)
	}

	j, extras, err := s.minter.Create(ctx, userID, in.createInput(userID, acc, in.URL, ""))
	if errors.Is(err, moderation.ErrOwnedElsewhere) {
		return job.Job{}, job.Extras{}, ErrURLTaken
	}
	if errors.Is(err, moderation.ErrNoCompany) {
		return job.Job{}, job.Extras{}, ErrNotActive
	}
	if err != nil {
		return job.Job{}, job.Extras{}, err
	}
	return j, extras, nil
}

// createOnSite mints a vacancy that takes applications on freehire: a fresh
// freehire:<uuid> identity with no URL, then its questions. Neither of CreateVacancy's
// Owner checks applies — they guard a URL two employers could both name, and a UUID is
// one nobody else can. The questions are validated before the mint so a malformed form
// never leaves a vacancy behind. A failed form write after the mint closes the vacancy it
// just made: there is no URL to upsert on, so the employer's retry mints a second one,
// and the first must not stay live beside it asking none of the questions.
func (s *Service) createOnSite(ctx context.Context, userID int64, acc Account, in VacancyInput) (job.Job, job.Extras, error) {
	if in.URL != "" {
		return job.Job{}, job.Extras{}, fmt.Errorf("%w: a vacancy taking applications on freehire has no url", ErrInvalid)
	}
	form, err := questionsForm(in.Questions)
	if err != nil {
		return job.Job{}, job.Extras{}, err
	}
	j, extras, err := s.minter.Create(ctx, userID, in.createInput(userID, acc, "", job.DirectApplyPrefix+uuid.NewString()))
	if errors.Is(err, moderation.ErrNoCompany) {
		return job.Job{}, job.Extras{}, ErrNotActive
	}
	if err != nil {
		return job.Job{}, job.Extras{}, err
	}
	if err := s.jobs.SaveForm(ctx, j, form); err != nil {
		if closeErr := s.jobs.Close(ctx, userID, j.Fields().PublicSlug); closeErr != nil {
			return job.Job{}, job.Extras{}, fmt.Errorf("save questions: %w (and closing the vacancy failed: %v)", err, closeErr)
		}
		return job.Job{}, job.Extras{}, fmt.Errorf("save questions: %w", err)
	}
	return j, extras, nil
}

// createInput is the mint request for this account's vacancy: exactly one of url and
// externalID is set, by the apply mode.
func (in VacancyInput) createInput(actorID int64, acc Account, url, externalID string) moderation.CreateInput {
	return moderation.CreateInput{
		// The upsert may update an existing row only if this account's team created it.
		Employer:    moderation.EmployerOwner{UserID: actorID, CompanySlug: acc.CompanySlug},
		URL:         url,
		ExternalID:  externalID,
		Source:      jobSource,
		Title:       in.Title,
		Company:     acc.CompanyName,
		Location:    in.Location,
		Remote:      in.Remote,
		Description: in.Description,
		PostedAt:    in.PostedAt,

		Skills:         in.Skills,
		Regions:        in.Regions,
		Cities:         in.Cities,
		WorkMode:       in.WorkMode,
		EmploymentType: in.EmploymentType,
		Seniority:      in.Seniority,
		SalaryMin:      in.SalaryMin,
		SalaryMax:      in.SalaryMax,
		SalaryCurrency: in.SalaryCurrency,
		SalaryPeriod:   in.SalaryPeriod,
	}
}

// UpdateVacancy loads userID's own vacancy, overlays the supplied (nil-means-unchanged)
// fields, and re-derives the deterministic facets from the merged content — the same shape
// moderation.Service.Update uses, but through JobRepository's actor-scoped read/write rather
// than moderation's "any manually-authored job" ones. The company identity, URL, and
// external id are never touched.
func (s *Service) UpdateVacancy(ctx context.Context, userID int64, slug string, patch VacancyPatch) (job.Job, job.Extras, error) {
	// Rendered before validation, so the emptiness check reads what search will index.
	if patch.Description != nil {
		rendered := descriptionHTML(*patch.Description)
		patch.Description = &rendered
	}
	if err := patch.validate(); err != nil {
		return job.Job{}, job.Extras{}, err
	}
	if _, err := s.managementAccount(ctx, userID); err != nil {
		return job.Job{}, job.Extras{}, err
	}

	cur, _, err := s.jobs.BySlug(ctx, userID, slug)
	if err != nil {
		return job.Job{}, job.Extras{}, err
	}
	curF := cur.Fields()
	form, replaceForm, err := patch.formEdit(modeOf(curF))
	if err != nil {
		return job.Job{}, job.Extras{}, err
	}

	title := stringOr(patch.Title, curF.Title)
	location := stringOr(patch.Location, curF.Location)
	// Sanitize a supplied description before persisting (stored XSS), matching every other
	// manual write path; re-sanitizing the already-clean current value is idempotent.
	description := htmltext.Sanitize(stringOr(patch.Description, curF.Description))
	remote := curF.Remote
	if patch.Remote != nil {
		remote = *patch.Remote
	}
	postedAt := curF.PostedAt
	if patch.PostedAt != nil {
		postedAt = patch.PostedAt
	}

	// The posting keeps the company it was created under: reading it from the account here
	// would let an edit that races a change of team write another company's name and slug.
	f, err := deriveEmployer(curF.ExternalID, title, curF.Company, curF.CompanySlug, location, description, remote)
	if err != nil {
		return job.Job{}, job.Extras{}, err
	}
	f.Remote = remote
	f.PostedAt = postedAt
	j, extras, err := s.jobs.Update(ctx, userID, slug, f)
	if err != nil || !replaceForm {
		return j, extras, err
	}
	if err := s.jobs.SaveForm(ctx, j, form); err != nil {
		return job.Job{}, job.Extras{}, fmt.Errorf("save questions: %w", err)
	}
	return j, extras, nil
}

// formEdit checks the patch's apply mode and questions against the vacancy's current
// mode, and builds the replacement form when the patch carries one. Restating the current
// mode is allowed; changing it is not, since the mode is the vacancy's identity.
func (p VacancyPatch) formEdit(cur ApplyMode) (form applyform.Form, replace bool, err error) {
	if p.ApplyMode != nil {
		mode, err := p.ApplyMode.resolve()
		if err != nil {
			return applyform.Form{}, false, err
		}
		if mode != cur {
			return applyform.Form{}, false, fmt.Errorf("%w: the apply mode of a vacancy cannot change", ErrInvalid)
		}
	}
	if p.Questions == nil {
		return applyform.Form{}, false, nil
	}
	if cur != ApplyFreehire {
		return applyform.Form{}, false, fmt.Errorf("%w: only a vacancy taking applications on freehire has questions", ErrInvalid)
	}
	form, err = questionsForm(*p.Questions)
	if err != nil {
		return applyform.Form{}, false, err
	}
	return form, true, nil
}

// CloseVacancy soft-closes userID's own vacancy. The ownership/existence check happens via
// BySlug before Close ever runs, so Close itself only has idempotency left to handle — an
// already-closed vacancy closes again with no error, matching every other closer in the
// catalogue (see job-lifecycle).
func (s *Service) CloseVacancy(ctx context.Context, userID int64, slug string) error {
	if _, err := s.managementAccount(ctx, userID); err != nil {
		return err
	}
	if _, _, err := s.jobs.BySlug(ctx, userID, slug); err != nil {
		return err
	}
	return s.jobs.Close(ctx, userID, slug)
}

// DeleteVacancy soft-deletes userID's own vacancy. Like CloseVacancy, ownership and existence
// are settled by BySlug (own team, source 'employer'), so a collected vacancy of the same
// company is ErrJobNotFound here, never deletable. An already-deleted one is not found either.
func (s *Service) DeleteVacancy(ctx context.Context, userID int64, slug string) error {
	if _, err := s.managementAccount(ctx, userID); err != nil {
		return err
	}
	if _, _, err := s.jobs.BySlug(ctx, userID, slug); err != nil {
		return err
	}
	return s.jobs.Delete(ctx, userID, slug)
}

// ReopenVacancy undoes userID's own close of their vacancy. Only a close the employer made
// is theirs to undo — one a moderator or the liveness probe made stays closed — and an
// open vacancy has nothing to undo; both are refused as invalid. It exists because a
// vacancy taking applications on freehire has no URL, so CreateVacancy's re-create-reopens
// path cannot reach it.
func (s *Service) ReopenVacancy(ctx context.Context, userID int64, slug string) error {
	if _, err := s.managementAccount(ctx, userID); err != nil {
		return err
	}
	if _, _, err := s.jobs.BySlug(ctx, userID, slug); err != nil {
		return err
	}
	reopened, err := s.jobs.Reopen(ctx, userID, slug)
	if err != nil {
		return err
	}
	if !reopened {
		return fmt.Errorf("%w: only a vacancy you closed can be reopened", ErrInvalid)
	}
	return nil
}

// deriveEmployer builds the Job aggregate through the same shared primitives
// moderation.go's own private derive() wraps (job.New / jobderive.Input) — not that private
// function itself, which stays scoped to moderation's own CreateInput/UpdatePatch shapes.
// An edit carries no structured facet overrides: every facet re-derives from content, the
// same as moderation.Service.Update's own edit path.
func deriveEmployer(externalID, title, company, companySlug, location, description string, remote bool) (job.Fields, error) {
	workMode := ""
	if remote {
		workMode = "remote"
	}
	j, err := job.New(job.Draft{
		Input: jobderive.Input{
			Source:      jobSource,
			ExternalID:  externalID,
			Title:       title,
			Company:     company,
			Location:    location,
			Description: description,
			WorkMode:    workMode,
		},
		// The account's own company identity, never re-derived from its display name.
		CanonicalCompanySlug: companySlug,
	})
	if err != nil {
		return job.Fields{}, err
	}
	return j.Fields(), nil
}

// stringOr returns *p when set, else fallback — the nil-means-unchanged merge, matching
// moderation.Service.Update's own helper of the same name.
func stringOr(p *string, fallback string) string {
	if p != nil {
		return *p
	}
	return fallback
}

// Teammates reports whether otherID is userID or acts for the same company.
func (s *Service) Teammates(ctx context.Context, userID, otherID int64) (bool, error) {
	return s.jobs.Teammates(ctx, userID, otherID)
}
