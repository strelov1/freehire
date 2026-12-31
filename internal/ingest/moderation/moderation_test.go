package moderation_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/dict/normalize"
	"github.com/strelov1/freehire/internal/ingest/moderation"
	"github.com/strelov1/freehire/internal/job/job"
	"github.com/strelov1/freehire/internal/platform/db"
)

// fakeRepo captures the domain inputs it is handed and returns canned aggregates, so the
// tests can assert what the service derived without a database.
type fakeRepo struct {
	created     job.Fields
	createActor int64
	updated     job.Fields
	updateSlug  string
	updateActor int64

	createCalled bool
	updateCalled bool

	bySlugJob job.Job
	bySlugErr error

	merged     map[string]string // retired company slug -> the slug it moved to
	resolveErr error

	ret job.Job
}

func (f *fakeRepo) ResolveCompany(_ context.Context, fields *job.Fields) error {
	if to := f.merged[fields.CompanySlug]; to != "" {
		fields.CompanySlug = to
	}
	return f.resolveErr
}

func (f *fakeRepo) Create(_ context.Context, fields job.Fields, actorID int64, _ moderation.EmployerOwner) (job.Job, job.Extras, error) {
	f.created, f.createActor, f.createCalled = fields, actorID, true
	return f.ret, job.Extras{}, nil
}

func (f *fakeRepo) BySlug(_ context.Context, _ string) (job.Job, job.Extras, error) {
	return f.bySlugJob, job.Extras{}, f.bySlugErr
}

func (f *fakeRepo) Update(_ context.Context, slug string, fields job.Fields, actorID int64) (job.Job, job.Extras, error) {
	f.updated, f.updateSlug, f.updateActor, f.updateCalled = fields, slug, actorID, true
	return f.ret, job.Extras{}, nil
}

// mustJob hydrates a db row into the aggregate for the BySlug fixtures (the load path used
// by Update), failing the test on a malformed row.
func mustJob(t *testing.T, r db.Job) job.Job {
	t.Helper()
	j, _, err := job.FromRow(r)
	if err != nil {
		t.Fatalf("FromRow: %v", err)
	}
	return j
}

func TestCreate_DerivesAndPersists(t *testing.T) {
	repo := &fakeRepo{}
	svc := moderation.New(repo)

	const url = "https://acme.example/jobs/1"
	_, _, err := svc.Create(context.Background(), 7, moderation.CreateInput{
		URL:         url,
		Title:       "Senior Go Developer",
		Company:     "Acme",
		Location:    "Germany",
		Description: "We use Golang.",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !repo.createCalled {
		t.Fatal("repo.Create was not called")
	}
	got := repo.created
	if got.ExternalID != url || got.URL != url {
		t.Errorf("external_id/url = %q/%q, want both %q", got.ExternalID, got.URL, url)
	}
	if want := normalize.JobSlug("Senior Go Developer", "Acme", "manual", url); got.PublicSlug != want {
		t.Errorf("PublicSlug = %q, want %q", got.PublicSlug, want)
	}
	if got.CompanySlug != normalize.Slug("Acme") {
		t.Errorf("CompanySlug = %q", got.CompanySlug)
	}
	if len(got.Countries) == 0 || got.Countries[0] != "de" {
		t.Errorf("Countries = %v, want [de]", got.Countries)
	}
	if len(got.Skills) != 1 || got.Skills[0] != "go" {
		t.Errorf("Skills = %v, want [go]", got.Skills)
	}
	// The acting moderator is stamped onto both created_by and updated_by by the adapter.
	if repo.createActor != 7 {
		t.Errorf("actor = %d, want 7", repo.createActor)
	}
	if got.Source != "manual" {
		t.Errorf("Source = %q, want manual (default when none given)", got.Source)
	}
}

func TestCreate_SourceIsRecordedAndSlugsFromIt(t *testing.T) {
	repo := &fakeRepo{}
	const url = "https://www.workatastartup.com/jobs/96572"
	_, _, err := moderation.New(repo).Create(context.Background(), 7, moderation.CreateInput{
		URL:     url,
		Source:  "workatastartup",
		Title:   "Senior Frontend Engineer",
		Company: "Dalus",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if repo.created.Source != "workatastartup" {
		t.Errorf("Source = %q, want workatastartup", repo.created.Source)
	}
	// The public slug is minted from the real source, not the literal "manual".
	if want := normalize.JobSlug("Senior Frontend Engineer", "Dalus", "workatastartup", url); repo.created.PublicSlug != want {
		t.Errorf("PublicSlug = %q, want %q", repo.created.PublicSlug, want)
	}
}

func TestCreate_SanitizesDescription(t *testing.T) {
	// Moderator descriptions are bulk-imported from scraped pages and rendered with
	// {@html}, so the service must strip active markup before persisting (stored XSS).
	repo := &fakeRepo{}
	_, _, err := moderation.New(repo).Create(context.Background(), 7, moderation.CreateInput{
		URL:         "https://acme.example/jobs/1",
		Title:       "Dev",
		Company:     "Acme",
		Description: `<p>Build it.</p><script>alert(document.cookie)</script><img src=x onerror=alert(1)>`,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if got := repo.created.Description; strings.Contains(got, "<script>") || strings.Contains(got, "onerror") {
		t.Errorf("description not sanitized: %q", got)
	}
	if !strings.Contains(repo.created.Description, "Build it.") {
		t.Errorf("sanitizer dropped legitimate content: %q", repo.created.Description)
	}
}

func TestUpdate_SanitizesDescription(t *testing.T) {
	repo := &fakeRepo{bySlugJob: mustJob(t, db.Job{Source: "manual", ExternalID: "https://acme.example/jobs/1", Title: "Dev", PublicSlug: "s", Description: "old"})}
	evil := `<script>alert(1)</script><b>new</b>`
	_, _, err := moderation.New(repo).Update(context.Background(), 9, "s", moderation.UpdatePatch{Description: &evil})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if got := repo.updated.Description; strings.Contains(got, "<script>") {
		t.Errorf("description not sanitized on update: %q", got)
	}
}

// A caller that mints its own identity (an employer vacancy taking applications on
// freehire) has no URL: the minted id becomes the dedup key, the url column stays empty,
// and the public slug derives from the minted id.
func TestCreate_MintedExternalIDReplacesURL(t *testing.T) {
	repo := &fakeRepo{}
	const id = "freehire:0b6f2c1e"
	_, _, err := moderation.New(repo).Create(context.Background(), 7, moderation.CreateInput{
		ExternalID: id,
		Source:     "employer",
		Title:      "Backend Engineer",
		Company:    "Acme",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	got := repo.created
	if got.ExternalID != id || got.URL != "" {
		t.Errorf("external_id/url = %q/%q, want %q/\"\"", got.ExternalID, got.URL, id)
	}
	if want := normalize.JobSlug("Backend Engineer", "Acme", "employer", id); got.PublicSlug != want {
		t.Errorf("PublicSlug = %q, want %q", got.PublicSlug, want)
	}
}

func TestCreate_ValidationRejects(t *testing.T) {
	cases := []struct {
		name string
		in   moderation.CreateInput
	}{
		{"missing url", moderation.CreateInput{Title: "T", Company: "C"}},
		{"missing title", moderation.CreateInput{URL: "https://x/1", Company: "C"}},
		{"missing company", moderation.CreateInput{URL: "https://x/1", Title: "T"}},
		{"non-http url", moderation.CreateInput{URL: "ftp://x/1", Title: "T", Company: "C"}},
		{"relative url", moderation.CreateInput{URL: "/jobs/1", Title: "T", Company: "C"}},
		{"minted id beside a url", moderation.CreateInput{ExternalID: "freehire:1", Source: "employer", URL: "https://x/1", Title: "T", Company: "C"}},
		{"blank minted id", moderation.CreateInput{ExternalID: "   ", Title: "T", Company: "C"}},
		// A minted id exists only for a posting that takes applications here; anything else
		// would be a row with no outside page AND no way to apply.
		{"minted id under the default source", moderation.CreateInput{ExternalID: "freehire:1", Title: "T", Company: "C"}},
		{"minted id without the prefix", moderation.CreateInput{ExternalID: "abc", Source: "employer", Title: "T", Company: "C"}},
		{"location over the limit", moderation.CreateInput{URL: "https://x/1", Title: "T", Company: "C", Location: strings.Repeat("ü", moderation.MaxLocation+1)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepo{}
			_, _, err := moderation.New(repo).Create(context.Background(), 7, tc.in)
			if !errors.Is(err, moderation.ErrInvalid) {
				t.Errorf("err = %v, want ErrInvalid", err)
			}
			if repo.createCalled {
				t.Error("repo.Create should not be called on invalid input")
			}
		})
	}
}

func TestUpdate_MergesAndRederives(t *testing.T) {
	repo := &fakeRepo{
		bySlugJob: mustJob(t, db.Job{
			Source:      "manual",
			ExternalID:  "https://acme.example/jobs/1",
			Title:       "Old Title",
			Company:     "Acme",
			Location:    "Remote",
			Description: "old",
			PublicSlug:  "old-title-acme-abcd1234",
		}),
	}
	svc := moderation.New(repo)

	newLoc := "Germany"
	_, _, err := svc.Update(context.Background(), 9, "old-title-acme-abcd1234", moderation.UpdatePatch{
		Location: &newLoc,
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if !repo.updateCalled {
		t.Fatal("repo.Update was not called")
	}
	got := repo.updated
	// Unsupplied fields keep their current values.
	if got.Title != "Old Title" || got.Company != "Acme" {
		t.Errorf("unchanged fields drifted: title=%q company=%q", got.Title, got.Company)
	}
	// The edited location re-derives geography.
	if got.Location != "Germany" || len(got.Countries) == 0 || got.Countries[0] != "de" {
		t.Errorf("location/geo not re-derived: loc=%q countries=%v", got.Location, got.Countries)
	}
	// Identity is preserved: the adapter is asked to write under the original slug.
	if repo.updateSlug != "old-title-acme-abcd1234" {
		t.Errorf("update slug = %q, want unchanged identity", repo.updateSlug)
	}
	if repo.updateActor != 9 {
		t.Errorf("update actor = %d, want 9", repo.updateActor)
	}
}

func TestCreate_RemoteDerivesWorkMode(t *testing.T) {
	repo := &fakeRepo{}
	_, _, err := moderation.New(repo).Create(context.Background(), 7, moderation.CreateInput{
		URL:      "https://acme.example/jobs/r",
		Title:    "Dev",
		Company:  "Acme",
		Location: "Berlin", // no remote marker in the text
		Remote:   true,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if repo.created.WorkMode != "remote" {
		t.Errorf("WorkMode = %q, want remote (derived from the remote flag)", repo.created.WorkMode)
	}
}

func TestUpdate_ValidationRejects(t *testing.T) {
	blank, tooLong := "", strings.Repeat("ü", moderation.MaxLocation+1)
	for name, patch := range map[string]moderation.UpdatePatch{
		"blanked company":         {Company: &blank},
		"location over the limit": {Location: &tooLong},
	} {
		t.Run(name, func(t *testing.T) {
			repo := &fakeRepo{}
			_, _, err := moderation.New(repo).Update(context.Background(), 9, "slug", patch)
			if !errors.Is(err, moderation.ErrInvalid) {
				t.Errorf("err = %v, want ErrInvalid", err)
			}
			if repo.updateCalled {
				t.Error("repo.Update should not be called when validation fails")
			}
		})
	}
}

func TestUpdate_NotFoundPropagates(t *testing.T) {
	repo := &fakeRepo{bySlugErr: moderation.ErrJobNotFound}
	_, _, err := moderation.New(repo).Update(context.Background(), 9, "missing", moderation.UpdatePatch{})
	if !errors.Is(err, moderation.ErrJobNotFound) {
		t.Errorf("err = %v, want ErrJobNotFound", err)
	}
	if repo.updateCalled {
		t.Error("repo.Update should not be called when the job is not found")
	}
}

// Explicit structured facets on the create input win over dictionary derivation, and a
// supplied salary is carried onto the job as an authoritative manual salary.
func TestCreate_AppliesExplicitStructuredFacetsAndManualSalary(t *testing.T) {
	repo := &fakeRepo{}
	min, max := 90000, 120000
	_, _, err := moderation.New(repo).Create(context.Background(), 7, moderation.CreateInput{
		URL:            "https://acme.example/jobs/1",
		Title:          "Senior Go Developer",
		Company:        "Acme",
		Location:       "Remote - Germany", // would derive eu
		Description:    "We use Golang.",
		Regions:        []string{"north_america"},
		Cities:         []string{"Austin"},
		WorkMode:       "hybrid",
		Skills:         []string{"kubernetes"},
		SalaryMin:      &min,
		SalaryMax:      &max,
		SalaryCurrency: "EUR",
		SalaryPeriod:   "year",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	got := repo.created
	if !reflect.DeepEqual(got.Regions, []string{"north_america"}) {
		t.Errorf("Regions = %v, want [north_america] (explicit wins)", got.Regions)
	}
	if !reflect.DeepEqual(got.Cities, []string{"Austin"}) {
		t.Errorf("Cities = %v, want [Austin] (explicit wins)", got.Cities)
	}
	if got.WorkMode != "hybrid" {
		t.Errorf("WorkMode = %q, want hybrid (explicit wins)", got.WorkMode)
	}
	// Skills are a union: the explicit "kubernetes" plus the dictionary's "go".
	if !slices.Contains(got.Skills, "kubernetes") || !slices.Contains(got.Skills, "go") {
		t.Errorf("Skills = %v, want to contain both kubernetes and go", got.Skills)
	}
	if got.ManualSalary == nil || got.ManualSalary.Min == nil || *got.ManualSalary.Min != 90000 ||
		got.ManualSalary.Max == nil || *got.ManualSalary.Max != 120000 ||
		got.ManualSalary.Currency != "EUR" || got.ManualSalary.Period != "year" {
		t.Errorf("ManualSalary = %+v, want 90000-120000 EUR year", got.ManualSalary)
	}
}

// Unknown work-mode and region values are dropped (not persisted verbatim): work_mode
// falls back to derivation, and an out-of-vocabulary region is filtered out.
func TestCreate_DropsUnknownWorkModeAndRegion(t *testing.T) {
	repo := &fakeRepo{}
	_, _, err := moderation.New(repo).Create(context.Background(), 7, moderation.CreateInput{
		URL:         "https://acme.example/jobs/2",
		Title:       "Go Developer",
		Company:     "Acme",
		Location:    "Germany",
		Description: "We use Golang.",
		Regions:     []string{"north_america", "atlantis"},
		WorkMode:    "teleport",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	got := repo.created
	if !reflect.DeepEqual(got.Regions, []string{"north_america"}) {
		t.Errorf("Regions = %v, want [north_america] (unknown 'atlantis' dropped)", got.Regions)
	}
	if got.WorkMode == "teleport" {
		t.Errorf("WorkMode = %q, want the unknown value dropped (derivation fallback)", got.WorkMode)
	}
}

// Explicit employment_type/seniority on the create input win over dictionary derivation,
// the same override precedence work_mode already gets.
func TestCreate_AppliesExplicitEmploymentTypeAndSeniority(t *testing.T) {
	repo := &fakeRepo{}
	_, _, err := moderation.New(repo).Create(context.Background(), 7, moderation.CreateInput{
		URL:            "https://acme.example/jobs/3",
		Title:          "Developer", // title dictionary alone would not say "lead"
		Company:        "Acme",
		Description:    "Join our team.",
		EmploymentType: "contract",
		Seniority:      "lead",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	got := repo.created
	if got.EmploymentType != "contract" {
		t.Errorf("EmploymentType = %q, want contract (explicit wins)", got.EmploymentType)
	}
	if got.Seniority != "lead" {
		t.Errorf("Seniority = %q, want lead (explicit wins)", got.Seniority)
	}
}

// An out-of-vocabulary employment_type/seniority is dropped, not persisted verbatim —
// derivation decides instead, the same fallback an unknown work_mode already gets.
func TestCreate_DropsUnknownEmploymentTypeAndSeniority(t *testing.T) {
	repo := &fakeRepo{}
	_, _, err := moderation.New(repo).Create(context.Background(), 7, moderation.CreateInput{
		URL:            "https://acme.example/jobs/4",
		Title:          "Developer",
		Company:        "Acme",
		Description:    "Join our team.",
		EmploymentType: "freelance-ish", // not in vocab.EmploymentTypeValues
		Seniority:      "wizard",        // not in vocab.SeniorityValues
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	got := repo.created
	if got.EmploymentType == "freelance-ish" {
		t.Errorf("EmploymentType = %q, want the unknown value dropped", got.EmploymentType)
	}
	if got.Seniority == "wizard" {
		t.Errorf("Seniority = %q, want the unknown value dropped", got.Seniority)
	}
}

// TestCreate_NeverConsultsAnySubmissionDomainBlocklist is a regression guard for the
// submission-domain blocklist (internal/ingest/submission): that check exists ONLY on the
// public submit path and must never reach a moderator's own hand-authored vacancy — a
// moderator is already the trusted party the blocklist exists to protect the queue from.
// Today this holds structurally (Service and CreateInput.Validate have no blocklist
// dependency at all), so this test's real job is to fail loudly if that ever changes
// without an explicit decision: fakeRepo offers no way to report "blocked", so Create
// succeeding here proves nothing was consulted, not merely that nothing said no.
func TestCreate_NeverConsultsAnySubmissionDomainBlocklist(t *testing.T) {
	repo := &fakeRepo{}
	_, _, err := moderation.New(repo).Create(context.Background(), 7, moderation.CreateInput{
		URL:     "https://gridnaut.site/jobs/moderator-added/",
		Title:   "Developer",
		Company: "Gridnaut Recruiting",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !repo.createCalled {
		t.Fatal("repo.Create was not called for a moderator-authored URL on a would-be-blocked host")
	}
}

func TestCreate_EmployerWriteKeepsTheAccountsCompanySlug(t *testing.T) {
	repo := &fakeRepo{}
	in := moderation.CreateInput{URL: "https://acme.test/jobs/1", Title: "Go Engineer", Company: "Acme Technologies"}
	if _, _, err := moderation.New(repo).Create(context.Background(), 7, in); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if repo.created.CompanySlug != "acme-technologies" {
		t.Fatalf("moderator CompanySlug = %q, want it derived from the name", repo.created.CompanySlug)
	}

	// The registry is not asked about an account's own slug.
	repo.merged = map[string]string{"acme": "elsewhere"}
	in.Employer = moderation.EmployerOwner{UserID: 7, CompanySlug: "acme"}
	if _, _, err := moderation.New(repo).Create(context.Background(), 7, in); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if repo.created.CompanySlug != "acme" {
		t.Errorf("employer CompanySlug = %q, want the account's own slug", repo.created.CompanySlug)
	}
}

func TestCreate_FilesAMergedCompanyUnderThePageItMovedTo(t *testing.T) {
	repo := &fakeRepo{merged: map[string]string{"freedom24": "freedom-24"}}
	in := moderation.CreateInput{URL: "https://acme.test/jobs/1", Title: "Go Engineer", Company: "Freedom24"}
	if _, _, err := moderation.New(repo).Create(context.Background(), 7, in); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if repo.created.CompanySlug != "freedom-24" {
		t.Errorf("CompanySlug = %q, want freedom-24", repo.created.CompanySlug)
	}

	repo = &fakeRepo{resolveErr: errors.New("connection lost")}
	if _, _, err := moderation.New(repo).Create(context.Background(), 7, in); err == nil || repo.createCalled {
		t.Errorf("err = %v, written = %v: want no write when the registry cannot be read", err, repo.createCalled)
	}
}

func TestUpdate_KeepsTheCompanySlugUnlessTheCompanyChanges(t *testing.T) {
	repo := &fakeRepo{
		bySlugJob: mustJob(t, db.Job{
			Source:      "manual",
			ExternalID:  "https://acme.test/jobs/1",
			Title:       "Go Engineer",
			Company:     "Acme Technologies",
			CompanySlug: "acme",
			Description: "d",
			PublicSlug:  "go-engineer-acme-abcd1234",
		}),
	}
	svc := moderation.New(repo)
	// The registry is asked about a new name only: the posting's own slug stays through other edits.
	repo.merged = map[string]string{"acme": "elsewhere", "globex": "globex-group"}

	title := "Senior Go Engineer"
	if _, _, err := svc.Update(context.Background(), 9, "go-engineer-acme-abcd1234", moderation.UpdatePatch{Title: &title}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if repo.updated.CompanySlug != "acme" {
		t.Errorf("CompanySlug = %q after a title edit, want acme", repo.updated.CompanySlug)
	}

	same := "Acme Technologies"
	if _, _, err := svc.Update(context.Background(), 9, "go-engineer-acme-abcd1234", moderation.UpdatePatch{Title: &title, Company: &same}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if repo.updated.CompanySlug != "acme" {
		t.Errorf("CompanySlug = %q after resending the same company, want acme", repo.updated.CompanySlug)
	}

	renamed := "Globex"
	if _, _, err := svc.Update(context.Background(), 9, "go-engineer-acme-abcd1234", moderation.UpdatePatch{Company: &renamed}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if repo.updated.CompanySlug != "globex-group" {
		t.Errorf("CompanySlug = %q after a company change, want globex-group", repo.updated.CompanySlug)
	}
}
