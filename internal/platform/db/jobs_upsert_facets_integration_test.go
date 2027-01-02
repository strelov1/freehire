//go:build integration

// Integration tests for the description-derived facets UpsertJob keeps across a failed
// detail fetch (an empty incoming description keeps the stored body) and refreshes on a
// real description edit or on a bodyless posting's title/location edit. This is SQL
// behavior, verifiable only against a real Postgres.
// Run with: go test -tags=integration ./internal/platform/db/
package db

import (
	"context"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
)

func TestUpsertJobEmptyDescriptionKeepsStoredFacets(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	truncate(t, pool)

	first := ingestParams("acme:facets", "Staff Backend Engineer")
	first.Description = "We are hiring a Staff Backend Engineer. 5+ years of Go and PostgreSQL, English C1, bachelor degree. Remote in Berlin, Germany."
	first.Skills = []string{"go", "postgresql"}
	first.PostingLanguage = "en"
	first.EmploymentType = "full_time"
	first.EducationLevel = "bachelor"
	first.EnglishLevel = "c1"
	first.ExperienceYearsMin = pgtype.Int4{Int32: 5, Valid: true}
	first.Countries = []string{"de"}
	first.Regions = []string{"europe"}
	first.Cities = []string{"berlin"}
	first.Metros = []string{"berlin"}
	first.WorkMode = "remote"
	first.Seniority = "staff"
	first.Category = "backend"
	first.IsTech = pgtype.Bool{Bool: true, Valid: true}
	first.RoleFingerprint = pgtype.Text{String: "role-fp-1", Valid: true}

	if _, err := ingestUpsert(ctx, q, first); err != nil {
		t.Fatalf("initial upsert: %v", err)
	}

	failed := ingestParams("acme:facets", "Staff Backend Engineer")
	failed.Description = ""
	failed.Skills = nil
	failed.PostingLanguage = ""
	failed.EmploymentType = ""
	failed.EducationLevel = ""
	failed.EnglishLevel = ""
	failed.ExperienceYearsMin = pgtype.Int4{}
	failed.Countries = nil
	failed.Regions = nil
	failed.Cities = nil
	failed.Metros = nil
	failed.WorkMode = ""
	failed.Seniority = ""
	failed.Category = ""
	failed.IsTech = pgtype.Bool{}
	failed.RoleFingerprint = pgtype.Text{}

	kept, err := ingestUpsert(ctx, q, failed)
	if err != nil {
		t.Fatalf("re-ingest with empty description: %v", err)
	}
	if kept.Description != first.Description {
		t.Errorf("description = %q, want the kept stored body", kept.Description)
	}
	if !slices.Equal(kept.Skills, first.Skills) {
		t.Errorf("skills = %v, want kept %v", kept.Skills, first.Skills)
	}
	if kept.PostingLanguage != first.PostingLanguage {
		t.Errorf("posting_language = %q, want kept %q", kept.PostingLanguage, first.PostingLanguage)
	}
	if kept.EmploymentType != first.EmploymentType {
		t.Errorf("employment_type = %q, want kept %q", kept.EmploymentType, first.EmploymentType)
	}
	if kept.EducationLevel != first.EducationLevel {
		t.Errorf("education_level = %q, want kept %q", kept.EducationLevel, first.EducationLevel)
	}
	if kept.EnglishLevel != first.EnglishLevel {
		t.Errorf("english_level = %q, want kept %q", kept.EnglishLevel, first.EnglishLevel)
	}
	if kept.ExperienceYearsMin != first.ExperienceYearsMin {
		t.Errorf("experience_years_min = %+v, want kept %+v", kept.ExperienceYearsMin, first.ExperienceYearsMin)
	}
	if !slices.Equal(kept.Countries, first.Countries) {
		t.Errorf("countries = %v, want kept %v", kept.Countries, first.Countries)
	}
	if !slices.Equal(kept.Regions, first.Regions) {
		t.Errorf("regions = %v, want kept %v", kept.Regions, first.Regions)
	}
	if !slices.Equal(kept.Cities, first.Cities) {
		t.Errorf("cities = %v, want kept %v", kept.Cities, first.Cities)
	}
	if !slices.Equal(kept.Metros, first.Metros) {
		t.Errorf("metros = %v, want kept %v", kept.Metros, first.Metros)
	}
	if kept.WorkMode != first.WorkMode {
		t.Errorf("work_mode = %q, want kept %q", kept.WorkMode, first.WorkMode)
	}
	if kept.Seniority != first.Seniority {
		t.Errorf("seniority = %q, want kept %q", kept.Seniority, first.Seniority)
	}
	if kept.Category != first.Category {
		t.Errorf("category = %q, want kept %q", kept.Category, first.Category)
	}
	if kept.IsTech != first.IsTech {
		t.Errorf("is_tech = %+v, want kept %+v", kept.IsTech, first.IsTech)
	}
	if kept.RoleFingerprint != first.RoleFingerprint {
		t.Errorf("role_fingerprint = %+v, want kept %+v", kept.RoleFingerprint, first.RoleFingerprint)
	}

	edited := ingestParams("acme:facets", "Lead Data Engineer")
	edited.Description = "Lead Data Engineer with 8+ years of Rust. Hybrid in Warsaw, Poland."
	edited.Skills = []string{"rust"}
	edited.PostingLanguage = "de"
	edited.EmploymentType = "contract"
	edited.EducationLevel = "master"
	edited.EnglishLevel = "b2"
	edited.ExperienceYearsMin = pgtype.Int4{Int32: 8, Valid: true}
	edited.Countries = []string{"pl"}
	edited.Regions = []string{"eu"}
	edited.Cities = []string{"warsaw"}
	edited.Metros = []string{"warsaw"}
	edited.WorkMode = "hybrid"
	edited.Seniority = "lead"
	edited.Category = "data"
	edited.IsTech = pgtype.Bool{Bool: false, Valid: true}
	edited.RoleFingerprint = pgtype.Text{String: "role-fp-2", Valid: true}

	replaced, err := ingestUpsert(ctx, q, edited)
	if err != nil {
		t.Fatalf("re-ingest with an edited description: %v", err)
	}
	if replaced.Description != edited.Description {
		t.Errorf("description = %q, want replaced %q", replaced.Description, edited.Description)
	}
	if !slices.Equal(replaced.Skills, edited.Skills) {
		t.Errorf("skills = %v, want replaced %v", replaced.Skills, edited.Skills)
	}
	if replaced.PostingLanguage != edited.PostingLanguage {
		t.Errorf("posting_language = %q, want replaced %q", replaced.PostingLanguage, edited.PostingLanguage)
	}
	if replaced.EmploymentType != edited.EmploymentType {
		t.Errorf("employment_type = %q, want replaced %q", replaced.EmploymentType, edited.EmploymentType)
	}
	if replaced.EducationLevel != edited.EducationLevel {
		t.Errorf("education_level = %q, want replaced %q", replaced.EducationLevel, edited.EducationLevel)
	}
	if replaced.EnglishLevel != edited.EnglishLevel {
		t.Errorf("english_level = %q, want replaced %q", replaced.EnglishLevel, edited.EnglishLevel)
	}
	if replaced.ExperienceYearsMin != edited.ExperienceYearsMin {
		t.Errorf("experience_years_min = %+v, want replaced %+v", replaced.ExperienceYearsMin, edited.ExperienceYearsMin)
	}
	if !slices.Equal(replaced.Countries, edited.Countries) {
		t.Errorf("countries = %v, want replaced %v", replaced.Countries, edited.Countries)
	}
	if !slices.Equal(replaced.Regions, edited.Regions) {
		t.Errorf("regions = %v, want replaced %v", replaced.Regions, edited.Regions)
	}
	if !slices.Equal(replaced.Cities, edited.Cities) {
		t.Errorf("cities = %v, want replaced %v", replaced.Cities, edited.Cities)
	}
	if !slices.Equal(replaced.Metros, edited.Metros) {
		t.Errorf("metros = %v, want replaced %v", replaced.Metros, edited.Metros)
	}
	if replaced.WorkMode != edited.WorkMode {
		t.Errorf("work_mode = %q, want replaced %q", replaced.WorkMode, edited.WorkMode)
	}
	if replaced.Seniority != edited.Seniority {
		t.Errorf("seniority = %q, want replaced %q", replaced.Seniority, edited.Seniority)
	}
	if replaced.Category != edited.Category {
		t.Errorf("category = %q, want replaced %q", replaced.Category, edited.Category)
	}
	if replaced.IsTech != edited.IsTech {
		t.Errorf("is_tech = %+v, want replaced %+v", replaced.IsTech, edited.IsTech)
	}
	if replaced.RoleFingerprint != edited.RoleFingerprint {
		t.Errorf("role_fingerprint = %+v, want replaced %+v", replaced.RoleFingerprint, edited.RoleFingerprint)
	}
}

// A bodyless posting derives its facets from the title and location, so a title or
// location edit must refresh them even though both incoming and stored descriptions are
// empty.
func TestUpsertJobBodylessPostingRefreshesFacetsFromTitleAndLocation(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	truncate(t, pool)

	first := ingestParams("acme:bodyless", "Senior Backend Engineer")
	first.Description = ""
	first.Location = "Berlin, Germany"
	first.Countries = []string{"de"}
	first.Regions = []string{"europe"}
	first.Cities = []string{"berlin"}
	first.Metros = []string{"berlin"}
	first.WorkMode = "remote"
	first.Seniority = "senior"
	first.Category = "backend"
	first.IsTech = pgtype.Bool{Bool: true, Valid: true}
	first.RoleFingerprint = pgtype.Text{String: "role-fp-1", Valid: true}

	if _, err := ingestUpsert(ctx, q, first); err != nil {
		t.Fatalf("initial bodyless upsert: %v", err)
	}

	edited := ingestParams("acme:bodyless", "Staff Data Analyst")
	edited.Description = ""
	edited.Location = "Warsaw, Poland"
	edited.Countries = []string{"pl"}
	edited.Regions = []string{"eu"}
	edited.Cities = []string{"warsaw"}
	edited.Metros = []string{"warsaw"}
	edited.WorkMode = "hybrid"
	edited.Seniority = "staff"
	edited.Category = "data"
	edited.IsTech = pgtype.Bool{Bool: false, Valid: true}
	edited.RoleFingerprint = pgtype.Text{String: "role-fp-2", Valid: true}

	got, err := ingestUpsert(ctx, q, edited)
	if err != nil {
		t.Fatalf("re-ingest with new title and location: %v", err)
	}
	if got.Location != edited.Location {
		t.Errorf("location = %q, want %q", got.Location, edited.Location)
	}
	if !slices.Equal(got.Countries, edited.Countries) {
		t.Errorf("countries = %v, want refreshed %v", got.Countries, edited.Countries)
	}
	if !slices.Equal(got.Regions, edited.Regions) {
		t.Errorf("regions = %v, want refreshed %v", got.Regions, edited.Regions)
	}
	if !slices.Equal(got.Cities, edited.Cities) {
		t.Errorf("cities = %v, want refreshed %v", got.Cities, edited.Cities)
	}
	if !slices.Equal(got.Metros, edited.Metros) {
		t.Errorf("metros = %v, want refreshed %v", got.Metros, edited.Metros)
	}
	if got.WorkMode != edited.WorkMode {
		t.Errorf("work_mode = %q, want refreshed %q", got.WorkMode, edited.WorkMode)
	}
	if got.Seniority != edited.Seniority {
		t.Errorf("seniority = %q, want refreshed %q", got.Seniority, edited.Seniority)
	}
	if got.Category != edited.Category {
		t.Errorf("category = %q, want refreshed %q", got.Category, edited.Category)
	}
	if got.IsTech != edited.IsTech {
		t.Errorf("is_tech = %+v, want refreshed %+v", got.IsTech, edited.IsTech)
	}
	if got.RoleFingerprint != edited.RoleFingerprint {
		t.Errorf("role_fingerprint = %+v, want refreshed %+v", got.RoleFingerprint, edited.RoleFingerprint)
	}
}
