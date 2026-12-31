// Package moderation contains the moderator-authored job use cases: create a
// hand-curated vacancy and edit an existing one. It owns validation and the
// deterministic derivation (via jobderive); the Repository owns persistence (the
// transactional create + enrichment enqueue, and the source-scoped update). The HTTP
// handler stays thin: it translates the wire body into these inputs and renders the
// returned row.
package moderation

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/strelov1/freehire/internal/dict/vocab"
	"github.com/strelov1/freehire/internal/job/job"
	"github.com/strelov1/freehire/internal/job/jobderive"
	"github.com/strelov1/freehire/internal/platform/htmltext"
)

// Sentinel errors. ErrInvalid wraps every validation failure (the handler maps it to
// 400, surfacing the wrapped message); ErrJobNotFound is the missing-or-non-manual edit
// target (mapped to 404).
var (
	// ErrInvalid wraps validation failures. Its text is user-facing: the handler
	// surfaces the wrapped message in the 400 body, so it carries no package prefix.
	ErrInvalid     = errors.New("invalid request")
	ErrJobNotFound = errors.New("moderation: job not found")
	// ErrOwnedElsewhere is an employer Create (CreateInput.Employer set) whose identity
	// already belongs to a posting created outside the author's company team: nothing was
	// written.
	ErrOwnedElsewhere = errors.New("moderation: this posting belongs to another employer")
	// ErrNoCompany is an employer Create whose author, when the write ran, no longer acted
	// for the company the write was prepared for (removed, the account deleted, or moved to
	// another company).
	ErrNoCompany = errors.New("moderation: the author acts for no company")
)

// defaultSource is the origin recorded when the moderator does not name one. The URL is
// the external id, so re-creating the same URL under the same source is an idempotent
// upsert. Manual provenance is tracked by created_by, not by this value.
const defaultSource = "manual"

// CreateInput is the moderator-supplied content for a new vacancy. URL (the dedup key),
// Title, and Company are required; the rest is optional. Source is the posting's real
// origin (e.g. "workatastartup"); empty defaults to "manual".
//
// ExternalID is for a caller that mints the posting's identity itself because the posting
// lives nowhere else — an employer vacancy taking applications on freehire. When it is set,
// URL must be empty: the minted id is the dedup key and the url column stays blank, which
// is the honest value for a posting with no outside page. Every other caller leaves it
// empty and the URL is the identity, as before.
//
// The structured facets are the values a submitter/moderator states explicitly. Regions,
// Cities, WorkMode, Skills, EmploymentType, and Seniority override the dictionary
// derivation (see jobderive), and the Salary* fields become an authoritative manual
// salary on the job. All are optional and sanitized before use (unknown enum values
// dropped, non-positive salary dropped), so a malformed value degrades to derivation
// rather than corrupting the job.
type CreateInput struct {
	URL         string
	ExternalID  string
	Source      string
	Title       string
	Company     string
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

	// Employer, when set, makes this an employer's write for their company team: an existing
	// posting at the same identity is updated only if that team created it (employer_team),
	// otherwise nothing is written and Create returns ErrOwnedElsewhere. The write also holds
	// the author's users row, the company-account row and the author's membership row FOR KEY
	// SHARE for its transaction — the order a user deletion takes them — so removing the member or
	// deleting the account waits for it and then hands over or detaches the new posting too;
	// an author who no longer acts for Employer.CompanySlug gets ErrNoCompany. A moderator,
	// who may edit any manual job, leaves it zero.
	Employer EmployerOwner
}

// EmployerOwner names the employer an employer write is for: the author and the company
// they acted for when the write was prepared. The zero value is a moderator write.
type EmployerOwner struct {
	UserID      int64
	CompanySlug string
}

// Validate enforces the required fields and that the URL is an absolute http(s) link
// (the URL is the dedup key, so it must be well-formed and stable). It is exported so the
// submission queue validates contributed content against the same contract a moderator
// create uses — one source of truth for "what is a valid vacancy".
func (in CreateInput) Validate() error {
	minted := in.ExternalID != ""
	switch {
	case minted && strings.TrimSpace(in.ExternalID) == "":
		return fmt.Errorf("%w: external id must not be blank", ErrInvalid)
	case minted && in.URL != "":
		return fmt.Errorf("%w: a vacancy with its own identity takes no url", ErrInvalid)
	case !minted && strings.TrimSpace(in.URL) == "":
		return fmt.Errorf("%w: url is required", ErrInvalid)
	}
	if strings.TrimSpace(in.Title) == "" {
		return fmt.Errorf("%w: title is required", ErrInvalid)
	}
	if strings.TrimSpace(in.Company) == "" {
		return fmt.Errorf("%w: company is required", ErrInvalid)
	}
	if err := CheckLocation(in.Location); err != nil {
		return err
	}
	if minted {
		return nil
	}
	u, err := url.Parse(in.URL)
	// err is checked first so u is non-nil before the scheme/host checks (short-circuit).
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%w: url must be an absolute http(s) URL", ErrInvalid)
	}
	return nil
}

// UpdatePatch is a partial edit: a nil field is left unchanged. The source identity is
// not editable, so URL is absent here.
type UpdatePatch struct {
	Title       *string
	Company     *string
	Location    *string
	Remote      *bool
	Description *string
	PostedAt    *time.Time
}

// validate rejects an edit that would blank a required field: a supplied (non-nil)
// title or company must not be empty, mirroring Create's required-field guard. URL is
// the immutable identity and is not editable here, so it is not checked.
func (p UpdatePatch) validate() error {
	if p.Title != nil && strings.TrimSpace(*p.Title) == "" {
		return fmt.Errorf("%w: title must not be empty", ErrInvalid)
	}
	if p.Company != nil && strings.TrimSpace(*p.Company) == "" {
		return fmt.Errorf("%w: company must not be empty", ErrInvalid)
	}
	return CheckLocation(stringOr(p.Location, ""))
}

// MaxLocation is the longest location, in characters, a person may give a posting: twice what the names
// of all 27 EU countries take.
const MaxLocation = 500

// CheckLocation refuses a location over MaxLocation.
func CheckLocation(location string) error {
	if utf8.RuneCountInString(location) > MaxLocation {
		return fmt.Errorf("%w: location takes at most %d characters", ErrInvalid, MaxLocation)
	}
	return nil
}

// Repository is the persistence contract, expressed in the Job aggregate rather than the
// generated db rows. Create runs the upsert and enrichment enqueue atomically; BySlug loads
// a moderator-authored job (ErrJobNotFound when missing or not moderator-created); Update
// writes the full resulting row, scoped to created_by IS NOT NULL. Create and Update take
// the derived job.Fields plus the acting moderator; the adapter builds the db params from
// them. All three return the persisted aggregate and its read-only Extras.
type Repository interface {
	// ResolveCompany files a posting under the employer its company was merged into.
	ResolveCompany(ctx context.Context, f *job.Fields) error
	// Create upserts the posting; for an employer write (owner non-zero) an existing row is
	// updated only when the author's company team created it, else ErrOwnedElsewhere.
	Create(ctx context.Context, f job.Fields, actorID int64, owner EmployerOwner) (job.Job, job.Extras, error)
	BySlug(ctx context.Context, slug string) (job.Job, job.Extras, error)
	Update(ctx context.Context, slug string, f job.Fields, actorID int64) (job.Job, job.Extras, error)
}

// Service implements the moderator-authored job use cases.
type Service struct {
	repo Repository
}

// New creates a Service backed by the given Repository.
func New(repo Repository) *Service {
	return &Service{repo: repo}
}

// Create validates the input, derives the slugs and dictionary facets, and persists the
// new job (source 'manual', external_id = url, or the caller's minted ExternalID).
// created_by and updated_by are both stamped with the acting moderator: created_by is
// written on insert, updated_by on a re-create of the same URL.
func (s *Service) Create(ctx context.Context, actorID int64, in CreateInput) (job.Job, job.Extras, error) {
	if err := in.Validate(); err != nil {
		return job.Job{}, job.Extras{}, err
	}
	source := strings.TrimSpace(in.Source)
	if source == "" {
		source = defaultSource
	}
	// A minted id is only for a posting that takes applications on freehire. Anything else
	// would store a row with no outside page and no way to apply, which every empty-url
	// guard downstream would then quietly hide.
	if in.ExternalID != "" && !job.IsDirectApply(source, in.ExternalID) {
		return job.Job{}, job.Extras{}, fmt.Errorf("%w: a minted id must be an employer direct-apply id", ErrInvalid)
	}
	// Moderator descriptions are bulk-imported from scraped pages and rendered with
	// {@html}; sanitize to the same allowlist as every other source so no active
	// markup is ever persisted (stored XSS). Done once and reused for derivation.
	description := htmltext.Sanitize(in.Description)
	externalID := in.URL
	if in.ExternalID != "" {
		externalID = in.ExternalID
	}
	// An employer write keeps the company identity its account holds: re-deriving it from the
	// display name would put the posting under another company whenever the two differ
	// (a claim by slug, a merged company). A moderator write derives it as ever.
	f, err := s.derive(ctx, source, externalID, in.Title, in.Company, in.Employer.CompanySlug, in.Location, description, in.Remote, in.structured())
	if err != nil {
		return job.Job{}, job.Extras{}, err
	}
	// job.New's Draft derives the facets but leaves the identity/content fields the manual
	// write also persists unset; carry them onto the derived Fields for the adapter.
	f.URL = in.URL
	f.Remote = in.Remote
	f.PostedAt = in.PostedAt
	return s.repo.Create(ctx, f, actorID, in.Employer)
}

// Update loads the manual job, overlays the supplied (nil-means-unchanged) fields, and
// re-derives the deterministic facets from the merged content — so editing the location,
// description, or company keeps geography/skills/company-slug consistent. The source
// identity (url/external_id/public_slug) is never recomputed, keeping the public slug
// stable. A missing or non-moderator-created slug surfaces ErrJobNotFound.
func (s *Service) Update(ctx context.Context, actorID int64, slug string, p UpdatePatch) (job.Job, job.Extras, error) {
	if err := p.validate(); err != nil {
		return job.Job{}, job.Extras{}, err
	}
	cur, _, err := s.repo.BySlug(ctx, slug)
	if err != nil {
		return job.Job{}, job.Extras{}, err
	}
	curF := cur.Fields()

	title := stringOr(p.Title, curF.Title)
	company := stringOr(p.Company, curF.Company)
	location := stringOr(p.Location, curF.Location)
	// Sanitize a supplied description before persisting (stored XSS); re-sanitizing the
	// already-clean current value is idempotent.
	description := htmltext.Sanitize(stringOr(p.Description, curF.Description))
	remote := curF.Remote
	if p.Remote != nil {
		remote = *p.Remote
	}
	postedAt := curF.PostedAt
	if p.PostedAt != nil {
		postedAt = p.PostedAt
	}

	// External id and source stay the create-time identity; only the dictionary facets
	// re-derive (the recomputed public slug is discarded — identity is immutable, so the
	// adapter writes the passed-in slug, not f.PublicSlug). The edit path re-derives every
	// facet from content and carries no explicit structured overrides.
	// The company slug stays what it is unless the moderator renames the company: an employer
	// posting is pinned to its account's slug, which the display name need not normalise to.
	// Resending the stored name is not a rename.
	companySlug := curF.CompanySlug
	if company != curF.Company {
		companySlug = ""
	}
	f, err := s.derive(ctx, curF.Source, curF.ExternalID, title, company, companySlug, location, description, remote, structuredFacets{})
	if err != nil {
		return job.Job{}, job.Extras{}, err
	}
	f.Remote = remote
	f.PostedAt = postedAt
	return s.repo.Update(ctx, slug, f, actorID)
}

// structuredFacets are the sanitized explicit signals a create carries into derivation:
// each overrides the dictionary for its facet (work-mode/regions/cities/skills) and the
// salary becomes the job's authoritative manual salary. The zero value (an edit) carries
// no overrides, so derivation decides every facet.
type structuredFacets struct {
	WorkMode       string
	Regions        []string
	Cities         []string
	Skills         []string
	EmploymentType string
	Seniority      string
	Salary         *job.Salary
}

// structured sanitizes the create input's explicit facets: an unknown work-mode, region,
// employment-type, or seniority value is dropped (degrading to derivation), blank
// cities/skills are trimmed away, and a salary is present only when a positive bound is
// stated.
func (in CreateInput) structured() structuredFacets {
	return structuredFacets{
		WorkMode:       validEnum(in.WorkMode, vocab.WorkModeValues),
		Regions:        filterVocab(in.Regions, vocab.RegionValues),
		Cities:         nonBlank(in.Cities),
		Skills:         nonBlank(in.Skills),
		EmploymentType: validEnum(in.EmploymentType, vocab.EmploymentTypeValues),
		Seniority:      validEnum(in.Seniority, vocab.SeniorityValues),
		Salary:         manualSalary(in.SalaryMin, in.SalaryMax, in.SalaryCurrency, in.SalaryPeriod),
	}
}

// derive builds the Job aggregate through the factory and returns its projected
// fields — the moderator write path's single door to the deterministic slugs and
// dictionary facets, shared with ingest and Telegram extraction. The structured facets
// override derivation where present; WorkMode also carries the moderator's structured
// remote flag when no explicit work mode was given (job.New cleans the location and
// derives the rest). A blank companySlug is derived from the company's name and resolved
// through the merge registry; a given one is the posting's own and stays. A blank identity or
// title is an error, which the caller's validation already precludes.
func (s *Service) derive(ctx context.Context, source, externalID, title, company, companySlug, location, description string, remote bool, facets structuredFacets) (job.Fields, error) {
	workMode := facets.WorkMode
	if workMode == "" {
		workMode = remoteWorkMode(remote)
	}
	j, err := job.New(job.Draft{
		Input: jobderive.Input{
			Source:         source,
			ExternalID:     externalID,
			Title:          title,
			Company:        company,
			Location:       location,
			Description:    description,
			WorkMode:       workMode,
			Regions:        facets.Regions,
			Cities:         facets.Cities,
			Skills:         facets.Skills,
			EmploymentType: facets.EmploymentType,
			Seniority:      facets.Seniority,
		},
		ManualSalary:         facets.Salary,
		CanonicalCompanySlug: companySlug,
	})
	if err != nil {
		return job.Fields{}, err
	}
	f := j.Fields()
	if companySlug == "" {
		if err := s.repo.ResolveCompany(ctx, &f); err != nil {
			return job.Fields{}, err
		}
	}
	return f, nil
}

// validEnum returns v when it is a member of the allowed vocabulary, else "" — an
// out-of-vocabulary value is dropped so it never overrides derivation with garbage.
func validEnum(v string, allowed []string) string {
	v = strings.TrimSpace(v)
	if slices.Contains(allowed, v) {
		return v
	}
	return ""
}

// filterVocab keeps only the members of in that are in the allowed vocabulary, trimming
// each — unknown values are dropped (the dictionary-facets contract: never emit unknowns).
func filterVocab(in, allowed []string) []string {
	var out []string
	for _, v := range in {
		if v = strings.TrimSpace(v); slices.Contains(allowed, v) {
			out = append(out, v)
		}
	}
	return out
}

// nonBlank trims and drops empty entries, leaving an open-vocabulary list (skills, cities).
func nonBlank(in []string) []string {
	var out []string
	for _, v := range in {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// manualSalary builds the authoritative manual salary, or nil when neither bound is a
// positive figure (the presence signal). The currency is upper-cased and the period is
// dropped unless it is a known salary period.
func manualSalary(min, max *int, currency, period string) *job.Salary {
	lo, hi := positiveOrNil(min), positiveOrNil(max)
	if lo == nil && hi == nil {
		return nil
	}
	return &job.Salary{
		Min:      lo,
		Max:      hi,
		Currency: strings.ToUpper(strings.TrimSpace(currency)),
		Period:   validEnum(period, vocab.SalaryPeriodValues),
	}
}

// positiveOrNil drops a nil or non-positive figure to nil (an unstated bound).
func positiveOrNil(n *int) *int {
	if n == nil || *n <= 0 {
		return nil
	}
	return n
}

// remoteWorkMode maps the moderator's structured remote flag onto a work-mode signal
// (the same role the ATS adapters' workplace-type enum plays): remote=true yields the
// "remote" facet; otherwise the value is left to the location parser's hint.
func remoteWorkMode(remote bool) string {
	if remote {
		return "remote"
	}
	return ""
}

// stringOr returns *p when set, else the fallback — the nil-means-unchanged merge.
func stringOr(p *string, fallback string) string {
	if p != nil {
		return *p
	}
	return fallback
}
