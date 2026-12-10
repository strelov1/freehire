package jobderive

import "testing"

// The weekly hours come from the title and the description, title first; a posting that
// states no weekly figure leaves both ends nil, "part-time" included.
func TestDerive_HoursPerWeek(t *testing.T) {
	derive := func(title, desc string) (min, max *int) {
		d := Derive(Input{Title: title, Company: "Acme", Source: "greenhouse", ExternalID: "1", Description: desc})
		return d.HoursPerWeekMin, d.HoursPerWeekMax
	}
	if lo, hi := derive("Support Agent (20 hrs/week)", "<p>Some weeks reach 30 hours per week.</p>"); lo == nil || hi == nil || *lo != 20 || *hi != 20 {
		t.Fatalf("title statement: hours = %v..%v, want 20..20", lo, hi)
	}
	if lo, hi := derive("Barista", "<p>Up to 30 hours a week.</p>"); lo != nil || hi == nil || *hi != 30 {
		t.Fatalf("ceiling: hours = %v..%v, want nil..30", lo, hi)
	}
	if lo, hi := derive("Part-time Barista", "<p>A part-time role paying $18/hour.</p>"); lo != nil || hi != nil {
		t.Fatalf("part-time alone: hours = %v..%v, want none", lo, hi)
	}
}
