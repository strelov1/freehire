//go:build integration

// The profile export and import over MCP, on real rows: one account's document loads into
// another whole or in parts, the bank import adds and never deletes, a repeat changes
// nothing, and an achievement the model inferred does not come back publishable.
package handler

import (
	"context"
	"slices"
	"testing"

	"github.com/strelov1/freehire/internal/platform/json"

	"github.com/strelov1/freehire/internal/candidate/experience"
	"github.com/strelov1/freehire/internal/candidate/resume"
	"github.com/strelov1/freehire/internal/identity/userprofile"
	"github.com/strelov1/freehire/internal/platform/db"
)

func TestMCPProfileTransfer_RoundTripsWholeAndInParts(t *testing.T) {
	pool := startPostgres(t)
	ctx := context.Background()
	queries := db.New(pool)
	bank := experience.NewStore(experience.NewQueriesRepository(queries))
	profiles := userprofile.New(userprofile.NewQueriesRepository(queries))
	resumes := resume.New(nil, resume.NewQueriesRepository(queries))
	profileH := newProfileHandlers(profiles, resumes, bank)
	h := &assistantHandlers{profile: profileH, experienceH: newExperienceHandlers(bank),
		transferH: newProfileTransferHandlers(profileH, bank)}

	source := seedAccount(t, pool, "export-src@example.test", false)
	target := seedAccount(t, pool, "export-dst@example.test", false)

	// The source: preferences, profile text, one place with a candidate's and a model's claim.
	if _, err := profiles.Save(ctx, source, []string{"backend"}, []string{"go"}, []string{"senior"}, nil, nil,
		&userprofile.LocationPreferences{WorkModes: []string{"remote"}}, "en"); err != nil {
		t.Fatal(err)
	}
	if _, err := profiles.ExcludeCompany(ctx, source, "acme-spam"); err != nil {
		t.Fatal(err)
	}
	if _, err := resumes.SetCandidateOwned(ctx, source, resume.Owned{Headline: "Backend engineer", HeadlineSet: true, TotalYears: 7, TotalYearsSet: true}); err != nil {
		t.Fatal(err)
	}
	place, err := bank.CreateEmployment(ctx, source, experience.Employment{Kind: experience.KindJob, Company: "Acme", Role: "Engineer"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bank.AddAtom(ctx, source, experience.Atom{EmploymentID: &place.ID, Claim: "Cut deploy time from 20 minutes to 2"}, experience.AuthorCandidate); err != nil {
		t.Fatal(err)
	}
	if _, err := bank.AddAtom(ctx, source, experience.Atom{EmploymentID: &place.ID, Claim: "Probably mentored juniors"}, experience.AuthorAgent); err != nil {
		t.Fatal(err)
	}
	if _, err := bank.AddAtom(ctx, source, experience.Atom{Claim: "Spoke at GopherCon"}, experience.AuthorCandidate); err != nil {
		t.Fatal(err)
	}

	doc := newMCPToolCaller(t, h, source).ok("call_tool", map[string]any{"name": "profile_export"})
	if doc["format"] != "freehire.profile" || doc["profile"] == nil || doc["about"] == nil || doc["experience"] == nil {
		t.Fatalf("export = %v, want all three sections", doc)
	}
	onlyBank := newMCPToolCaller(t, h, source).ok("call_tool", map[string]any{"name": "profile_export",
		"arguments": map[string]any{"sections": []string{"experience"}}})
	if onlyBank["profile"] != nil || onlyBank["about"] != nil || onlyBank["experience"] == nil {
		t.Fatalf("sections=experience export = %v", onlyBank)
	}

	into := newMCPToolCaller(t, h, target)
	importArgs := func(v map[string]any) map[string]any {
		return map[string]any{"name": "profile_import", "arguments": v}
	}

	// Part one: the preferences alone. The bank stays empty.
	report := into.ok("call_tool", importArgs(map[string]any{"profile": doc["profile"]}))
	if got := report["imported"]; len(got.([]any)) != 1 {
		t.Fatalf("profile-only import = %v", report)
	}
	p, err := profiles.Get(ctx, target)
	if err != nil {
		t.Fatal(err)
	}
	src, err := profiles.Get(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.Skills, src.Skills) || !slices.Equal(p.ExcludedCompanies, []string{"acme-spam"}) {
		t.Fatalf("imported profile = %+v", p)
	}
	if atoms, _ := bank.ListAtoms(ctx, target); len(atoms) != 0 {
		t.Fatalf("profile-only import wrote %d achievements", len(atoms))
	}

	// Part two: the rest of the document; then the whole of it again changes nothing.
	into.ok("call_tool", importArgs(map[string]any{"about": doc["about"], "experience": doc["experience"]}))
	again := into.ok("call_tool", importArgs(doc))
	counters := again["experience"].(map[string]any)
	if counters["achievements_created"] != float64(0) || counters["achievements_skipped"] != float64(3) || counters["employments_created"] != float64(0) {
		t.Fatalf("repeat import = %v, want everything matched", again)
	}

	atoms, err := bank.ListAtoms(ctx, target)
	if err != nil {
		t.Fatal(err)
	}
	if len(atoms) != 3 {
		t.Fatalf("target bank = %d achievements, want 3", len(atoms))
	}
	for _, a := range atoms {
		want := experience.ProvenanceManual
		if a.Claim == "Probably mentored juniors" {
			want = experience.ProvenanceAgentInferred
		}
		if a.Provenance != want {
			t.Errorf("%q imported as %q, want %q", a.Claim, a.Provenance, want)
		}
	}
	owned, err := resumes.CandidateOwned(ctx, target)
	if err != nil {
		t.Fatal(err)
	}
	if owned.Headline != "Backend engineer" || owned.TotalYears != 7 {
		t.Fatalf("imported about = %+v", owned)
	}

	// The two documents now agree, apart from the stamp.
	back := newMCPToolCaller(t, h, target).ok("call_tool", map[string]any{"name": "profile_export"})
	for _, section := range []string{"profile", "about", "experience"} {
		a, _ := json.Marshal(doc[section])
		b, _ := json.Marshal(back[section])
		if string(a) != string(b) {
			t.Errorf("%s differs after the round trip:\n src %s\n dst %s", section, a, b)
		}
	}
}

func TestMCPProfileImport_RefusesAForeignFormatAndAnEmptyDocument(t *testing.T) {
	pool := startPostgres(t)
	queries := db.New(pool)
	bank := experience.NewStore(experience.NewQueriesRepository(queries))
	profileH := newProfileHandlers(userprofile.New(userprofile.NewQueriesRepository(queries)), resume.New(nil, resume.NewQueriesRepository(queries)), bank)
	h := &assistantHandlers{profile: profileH, transferH: newProfileTransferHandlers(profileH, bank)}
	user := seedAccount(t, pool, "import-bad@example.test", false)
	mcpc := newMCPToolCaller(t, h, user)

	for name, args := range map[string]map[string]any{
		"foreign format": {"format": "jsonresume", "profile": map[string]any{}},
		"empty":          {},
	} {
		if text, failed := mcpc.call("call_tool", map[string]any{"name": "profile_import", "arguments": args}); !failed {
			t.Errorf("%s: import = %q, want it refused", name, text)
		}
	}
}
