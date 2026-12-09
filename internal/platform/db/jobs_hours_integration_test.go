//go:build integration

package db

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
)

// The weekly hours are read from the description, so UpsertJob keeps them across a failed
// detail fetch (an empty incoming description keeps the stored body) and replaces them,
// down to NULL, once a real body says otherwise. jobs_read serves both columns.
func TestUpsertJobHoursPerWeekFollowTheKeptDescription(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	truncate(t, pool)

	twenty := pgtype.Int4{Int32: 20, Valid: true}
	p := ingestParams("acme:hours", "Support Agent")
	p.Description = "20 hours per week."
	p.HoursPerWeekMin, p.HoursPerWeekMax = twenty, twenty
	first, err := ingestUpsert(ctx, q, p)
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if first.HoursPerWeekMin != twenty || first.HoursPerWeekMax != twenty {
		t.Fatalf("stored hours = %+v..%+v, want 20..20", first.HoursPerWeekMin, first.HoursPerWeekMax)
	}

	failed := ingestParams("acme:hours", "Support Agent")
	failed.Description = ""
	second, err := ingestUpsert(ctx, q, failed)
	if err != nil {
		t.Fatalf("re-ingest with empty description: %v", err)
	}
	if second.HoursPerWeekMin != twenty || second.HoursPerWeekMax != twenty {
		t.Errorf("after a failed fetch hours = %+v..%+v, want the kept 20..20", second.HoursPerWeekMin, second.HoursPerWeekMax)
	}

	edited := ingestParams("acme:hours", "Support Agent")
	edited.Description = "Full-time role."
	third, err := ingestUpsert(ctx, q, edited)
	if err != nil {
		t.Fatalf("re-ingest with an edited description: %v", err)
	}
	if third.HoursPerWeekMin.Valid || third.HoursPerWeekMax.Valid {
		t.Errorf("after an edit stating no week hours = %+v..%+v, want NULL", third.HoursPerWeekMin, third.HoursPerWeekMax)
	}

	if err := q.UpdateJobDerived(ctx, UpdateJobDerivedParams{
		ID:                  third.ID,
		HoursPerWeekMax:     pgtype.Int4{Int32: 30, Valid: true},
		RequirementsDerived: []byte("[]"),
		RoleFingerprint:     third.RoleFingerprint,
		CompanySlug:         third.CompanySlug,
	}); err != nil {
		t.Fatalf("update derived: %v", err)
	}
	got, err := q.GetJob(ctx, third.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.HoursPerWeekMin.Valid || got.HoursPerWeekMax != (pgtype.Int4{Int32: 30, Valid: true}) {
		t.Errorf("after backfill hours = %+v..%+v, want NULL..30", got.HoursPerWeekMin, got.HoursPerWeekMax)
	}
}

// A bodyless posting (no stored description) reads its hours from the title alone, so a
// title edit that drops or changes them must reach the row even though the incoming
// description is empty as well.
func TestUpsertJobHoursPerWeekFollowTheTitleOfABodylessPosting(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	truncate(t, pool)

	twenty := pgtype.Int4{Int32: 20, Valid: true}
	p := ingestParams("acme:titlehours", "Support Agent (20 hrs/week)")
	p.Description = ""
	p.HoursPerWeekMin, p.HoursPerWeekMax = twenty, twenty
	if _, err := ingestUpsert(ctx, q, p); err != nil {
		t.Fatalf("upsert: %v", err)
	}

	retitled := ingestParams("acme:titlehours", "Support Agent")
	retitled.Description = ""
	got, err := ingestUpsert(ctx, q, retitled)
	if err != nil {
		t.Fatalf("re-ingest with a new title: %v", err)
	}
	if got.HoursPerWeekMin.Valid || got.HoursPerWeekMax.Valid {
		t.Errorf("after the title dropped its hours = %+v..%+v, want NULL", got.HoursPerWeekMin, got.HoursPerWeekMax)
	}
}
