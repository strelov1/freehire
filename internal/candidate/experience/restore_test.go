package experience

import (
	"context"
	"testing"
)

func exportedRingCentral() RestoreEntry {
	return RestoreEntry{
		Employment: ringCentral().Employment,
		Atoms: []Atom{
			{Claim: "Cut p99 checkout latency by 40%", Context: "profiled the hot path", Metrics: []string{"40%"}, Provenance: ProvenanceManual},
			{Claim: "Probably led the migration", Provenance: ProvenanceAgentInferred},
			{Claim: "Typed in with no label"},
			{Claim: "Labelled by a future version", Provenance: "owner_signed"},
		},
	}
}

func TestRestoreKeepsContentAndNeverRaisesStanding(t *testing.T) {
	s, _ := newStore()
	ctx := context.Background()

	got, err := s.Restore(ctx, owner, []RestoreEntry{exportedRingCentral()}, AuthorCandidate, "profile-import")
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if got.EmploymentsCreated != 1 || got.AtomsCreated != 4 {
		t.Fatalf("result = %+v, want 1 employment and 4 atoms created", got)
	}
	atoms, _ := s.ListAtoms(ctx, owner)
	want := map[string]Provenance{
		"Cut p99 checkout latency by 40%": ProvenanceManual,
		"Probably led the migration":      ProvenanceAgentInferred,
		"Typed in with no label":          ProvenanceManual,
		"Labelled by a future version":    ProvenanceAgentInferred,
	}
	for _, a := range atoms {
		if a.Provenance != want[a.Claim] {
			t.Errorf("%q provenance = %q, want %q", a.Claim, a.Provenance, want[a.Claim])
		}
		if a.EmploymentID == nil {
			t.Errorf("%q lost its place", a.Claim)
		}
		if a.SourceRef != "profile-import" {
			t.Errorf("%q source_ref = %q", a.Claim, a.SourceRef)
		}
		if a.Claim == "Cut p99 checkout latency by 40%" && (a.Context != "profiled the hot path" || len(a.Metrics) != 1) {
			t.Errorf("context/metrics not restored: %+v", a)
		}
	}
}

func TestRestoreThroughAnAgentDoorIsAgentInferred(t *testing.T) {
	s, _ := newStore()
	ctx := context.Background()

	if _, err := s.Restore(ctx, owner, []RestoreEntry{exportedRingCentral()}, AuthorAgent, ""); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	atoms, _ := s.ListAtoms(ctx, owner)
	for _, a := range atoms {
		if a.Provenance != ProvenanceAgentInferred {
			t.Errorf("%q provenance = %q, want agent_inferred", a.Claim, a.Provenance)
		}
	}
}

func TestRestoreIsAdditiveAndIdempotent(t *testing.T) {
	s, _ := newStore()
	ctx := context.Background()
	entry := exportedRingCentral()

	// Two halves, then the whole again: the bank ends with each achievement once.
	first := RestoreEntry{Employment: entry.Employment, Atoms: entry.Atoms[:2]}
	second := RestoreEntry{Employment: entry.Employment, Atoms: entry.Atoms[2:]}
	for _, batch := range [][]RestoreEntry{{first}, {second}} {
		if _, err := s.Restore(ctx, owner, batch, AuthorCandidate, ""); err != nil {
			t.Fatalf("Restore: %v", err)
		}
	}
	again, err := s.Restore(ctx, owner, []RestoreEntry{entry}, AuthorCandidate, "")
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if again.AtomsCreated != 0 || again.AtomsSkipped != 4 || again.EmploymentsCreated != 0 {
		t.Errorf("repeat = %+v, want everything skipped", again)
	}
	employments, _ := s.ListEmployments(ctx, owner)
	atoms, _ := s.ListAtoms(ctx, owner)
	if len(employments) != 1 || len(atoms) != 4 {
		t.Errorf("bank = %d places, %d atoms; want 1 and 4", len(employments), len(atoms))
	}
}

func TestRestoreBanksPlacelessAchievements(t *testing.T) {
	s, _ := newStore()
	ctx := context.Background()

	got, err := s.Restore(ctx, owner, []RestoreEntry{{Atoms: []Atom{{Claim: "Spoke at GopherCon"}, {Claim: "   "}}}}, AuthorCandidate, "")
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if got.EmploymentsCreated != 0 || got.AtomsCreated != 1 || got.AtomsSkipped != 1 {
		t.Errorf("result = %+v", got)
	}
	atoms, _ := s.ListAtoms(ctx, owner)
	if len(atoms) != 1 || atoms[0].EmploymentID != nil {
		t.Errorf("atoms = %+v, want one placeless", atoms)
	}
}
