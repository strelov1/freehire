package job

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/strelov1/freehire/internal/platform/json"

	"github.com/strelov1/freehire/internal/platform/db"
)

// jobFromRow is the anti-corruption mapping: it turns a persistence row (pgtype
// scalars, JSONB enrichment) into a domain Job (domain types, decoded enrichment).
// This unit test pins the mapping without a database.
func TestJobFromRow_MapsPersistenceToDomain(t *testing.T) {
	created := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	posted := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	closed := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)

	row := db.Job{
		ID:                 55,
		Source:             "greenhouse",
		ExternalID:         "acme:42",
		Title:              "Senior Go Developer",
		Company:            "Acme",
		CompanySlug:        "acme",
		PublicSlug:         "senior-go-developer-acme-abc",
		Location:           "Berlin, Germany",
		Countries:          []string{"de"},
		Skills:             []string{"go", "postgresql"},
		WorkMode:           "onsite",
		Seniority:          "senior",
		Category:           "backend",
		ExperienceYearsMin: pgtype.Int4{Int32: 5, Valid: true},
		Enrichment:         json.RawMessage(`{"summary":"Great role","countries":["es"],"work_mode":"remote"}`),
		EnrichmentVersion:  1,
		CreatedBy:          pgtype.Int8{Int64: 7, Valid: true},
		PostedAt:           pgtype.Timestamptz{Time: posted, Valid: true},
		CreatedAt:          pgtype.Timestamptz{Time: created, Valid: true},
		EnrichedAt:         pgtype.Timestamptz{Time: created, Valid: true},
		ClosedAt:           pgtype.Timestamptz{Time: closed, Valid: true},
	}

	j, err := jobFromRow(row)
	if err != nil {
		t.Fatalf("jobFromRow: %v", err)
	}
	f := j.Fields()

	if f.ID != 55 || f.Source != "greenhouse" || f.ExternalID != "acme:42" {
		t.Errorf("identity = %d/%q/%q", f.ID, f.Source, f.ExternalID)
	}
	if f.Seniority != "senior" || f.Category != "backend" || f.WorkMode != "onsite" {
		t.Errorf("dict facets = %q/%q/%q", f.Seniority, f.Category, f.WorkMode)
	}
	if f.ExperienceYearsMin == nil || *f.ExperienceYearsMin != 5 {
		t.Errorf("ExperienceYearsMin = %v, want 5", f.ExperienceYearsMin)
	}
	// Enrichment JSONB is decoded into the typed, RAW LLM payload (pre-fold).
	if f.Enrichment.Summary != "Great role" || len(f.Enrichment.Countries) != 1 || f.Enrichment.Countries[0] != "es" {
		t.Errorf("decoded enrichment = %+v", f.Enrichment)
	}
	if f.EnrichmentVersion != 1 {
		t.Errorf("EnrichmentVersion = %d, want 1", f.EnrichmentVersion)
	}
	// Provenance: created_by set → manually added.
	if !f.ManuallyAdded {
		t.Error("ManuallyAdded should be true when created_by is set")
	}
	// Nullable timestamps become *time.Time.
	if f.PostedAt == nil || !f.PostedAt.Equal(posted) {
		t.Errorf("PostedAt = %v, want %v", f.PostedAt, posted)
	}
	if f.CreatedAt == nil || !f.CreatedAt.Equal(created) {
		t.Errorf("CreatedAt = %v", f.CreatedAt)
	}
	// A closed row maps to a closed aggregate.
	if j.IsOpen() {
		t.Error("row with closed_at should map to a closed Job")
	}
	if f.ClosedAt == nil || !f.ClosedAt.Equal(closed) {
		t.Errorf("ClosedAt = %v, want %v", f.ClosedAt, closed)
	}
}

// An empty enrichment JSONB decodes to the zero Enrichment, not an error.
func TestJobFromRow_EmptyEnrichment(t *testing.T) {
	j, err := jobFromRow(db.Job{ID: 1, Source: "manual", ExternalID: "1", Title: "Engineer"})
	if err != nil {
		t.Fatalf("jobFromRow: %v", err)
	}
	if s := j.Fields().Enrichment.Summary; s != "" {
		t.Errorf("empty enrichment Summary = %q, want empty", s)
	}
	if !j.IsOpen() {
		t.Error("row with null closed_at should map to an open Job")
	}
	if j.Fields().ManuallyAdded {
		t.Error("ManuallyAdded should be false when created_by is null")
	}
}

// A job row's manual-salary columns project onto Fields.ManualSalary, and a row with no
// manual salary (NULL salary_min_manual) yields a nil ManualSalary.
func TestJobFromRow_ProjectsManualSalary(t *testing.T) {
	row := db.Job{
		ID:                   7,
		Source:               "manual",
		ExternalID:           "https://acme.example/jobs/1",
		Title:                "Senior Go Developer",
		Company:              "Acme",
		PublicSlug:           "senior-go-developer-acme-abc",
		SalaryMinManual:      pgtype.Int4{Int32: 90000, Valid: true},
		SalaryMaxManual:      pgtype.Int4{Int32: 120000, Valid: true},
		SalaryCurrencyManual: "EUR",
		SalaryPeriodManual:   "year",
	}
	j, err := jobFromRow(row)
	if err != nil {
		t.Fatalf("jobFromRow: %v", err)
	}
	ms := j.Fields().ManualSalary
	if ms == nil {
		t.Fatal("ManualSalary = nil, want a value")
	}
	if ms.Min == nil || *ms.Min != 90000 || ms.Max == nil || *ms.Max != 120000 || ms.Currency != "EUR" || ms.Period != "year" {
		t.Errorf("ManualSalary = %+v, want 90000-120000 EUR year", ms)
	}

	none, err := jobFromRow(db.Job{ID: 8, Source: "manual", ExternalID: "u", Title: "t", Company: "c", PublicSlug: "s"})
	if err != nil {
		t.Fatalf("jobFromRow(none): %v", err)
	}
	if none.Fields().ManualSalary != nil {
		t.Errorf("ManualSalary = %v, want nil for a row with no manual salary", none.Fields().ManualSalary)
	}
}

// A source salary stating only a ceiling ("up to 60k") still projects onto Fields.SourceSalary,
// with the minimum left open; with neither bound the projection is nil.
func TestJobFromRow_ProjectsMaxOnlySourceSalary(t *testing.T) {
	j, err := jobFromRow(db.Job{
		ID: 7, Source: "greenhouse", ExternalID: "acme:1", Title: "Engineer", Company: "Acme", PublicSlug: "s",
		SalaryMaxSource:      pgtype.Int4{Int32: 60000, Valid: true},
		SalaryCurrencySource: "GBP",
		SalaryPeriodSource:   "year",
	})
	if err != nil {
		t.Fatalf("jobFromRow: %v", err)
	}
	ss := j.Fields().SourceSalary
	if ss == nil {
		t.Fatal("SourceSalary = nil, want a max-only salary")
	}
	if ss.Min != nil || ss.Max == nil || *ss.Max != 60000 || ss.Currency != "GBP" || ss.Period != "year" {
		t.Errorf("SourceSalary = %+v, want max 60000 GBP year with no min", ss)
	}

	none, err := jobFromRow(db.Job{ID: 8, Source: "greenhouse", ExternalID: "acme:2", Title: "Engineer", Company: "Acme", PublicSlug: "s2"})
	if err != nil {
		t.Fatalf("jobFromRow(none): %v", err)
	}
	if none.Fields().SourceSalary != nil {
		t.Errorf("SourceSalary = %+v, want nil for a row with no source salary", none.Fields().SourceSalary)
	}
}

// The aggregate carries jobs.is_private, so a caller holding a loaded Job can ask whether
// it is the private jd-tailor-intake posting instead of hoping the query it came from
// remembered the predicate. created_by is deliberately set on the private row: it is the
// SUBMITTER there, so ManuallyAdded alone cannot tell the two provenances apart — that
// conflation is what let the moderator edit path reach a private JD.
func TestJobFromRow_ProjectsPrivate(t *testing.T) {
	private, err := jobFromRow(db.Job{
		ID: 9, Source: "pasted", ExternalID: "uuid", Title: "Pasted job description",
		PublicSlug: "pasted-job-description-acme-9f2c",
		CreatedBy:  pgtype.Int8{Int64: 42, Valid: true},
		IsPrivate:  true,
	})
	if err != nil {
		t.Fatalf("jobFromRow(private): %v", err)
	}
	if !private.Fields().Private {
		t.Error("Private = false, want true for a row with is_private set")
	}
	if !private.Fields().ManuallyAdded {
		t.Error("ManuallyAdded = false: created_by is set on a private row too, which is the point")
	}

	public, err := jobFromRow(db.Job{ID: 10, Source: "greenhouse", ExternalID: "gh:1", Title: "t", PublicSlug: "s"})
	if err != nil {
		t.Fatalf("jobFromRow(public): %v", err)
	}
	if public.Fields().Private {
		t.Error("Private = true, want false for an ordinary crawled row")
	}
}
