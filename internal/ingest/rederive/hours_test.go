package rederive

import (
	"testing"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/strelov1/freehire/internal/platform/db"
)

// A row stored before the hours columns existed reads NULL; the re-derive must see the
// stated week as a change, or backfill-derive would never fill it.
func TestRowDerivesHoursPerWeek(t *testing.T) {
	params, _, _ := Row(db.Job{
		ID: 7, Source: "greenhouse", ExternalID: "acme:1",
		Title: "Support Agent", Company: "Acme",
		Description: "<p>This is a 10-20 hours per week role.</p>",
	}, nil)
	if params.HoursPerWeekMin != (pgtype.Int4{Int32: 10, Valid: true}) || params.HoursPerWeekMax != (pgtype.Int4{Int32: 20, Valid: true}) {
		t.Fatalf("hours = %+v..%+v, want 10..20", params.HoursPerWeekMin, params.HoursPerWeekMax)
	}
	stored := db.Job{RequirementsDerived: []byte("[]")}
	derived := db.UpdateJobDerivedParams{RequirementsDerived: []byte("[]")}
	if FacetsDiffer(derived, stored) {
		t.Fatal("identical rows differ")
	}
	derived.HoursPerWeekMax = pgtype.Int4{Int32: 20, Valid: true}
	if !FacetsDiffer(derived, stored) {
		t.Error("FacetsDiffer missed a moved hours_per_week_max")
	}
}
