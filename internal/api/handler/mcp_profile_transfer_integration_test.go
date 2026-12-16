//go:build integration

// The profile export and import over MCP, on real rows: one account's document loads into
// another whole or in parts, the bank import adds and never deletes, a repeat changes
// nothing, and an achievement the model inferred does not come back publishable.
package handler

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/go-faster/jx"
	"github.com/strelov1/freehire/internal/platform/json"

	"github.com/strelov1/freehire/internal/candidate/experience"
	"github.com/strelov1/freehire/internal/candidate/resume"
	"github.com/strelov1/freehire/internal/identity/auth"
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
	if _, err := profiles.SetTitles(ctx, source, []string{"Backend Engineer"}); err != nil {
		t.Fatal(err)
	}
	if _, err := resumes.SetCandidateOwned(ctx, source, resume.Owned{Headline: "Backend engineer", HeadlineSet: true, SummarySet: true, LanguagesSet: true, TotalYears: 7, TotalYearsSet: true}); err != nil {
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
	if !slices.Equal(p.Skills, src.Skills) || !slices.Equal(p.ExcludedCompanies, []string{"acme-spam"}) ||
		!slices.Equal(p.Titles, []string{"Backend Engineer"}) {
		t.Fatalf("imported profile = %+v", p)
	}
	if atoms, _ := bank.ListAtoms(ctx, target); len(atoms) != 0 {
		t.Fatalf("profile-only import wrote %d achievements", len(atoms))
	}

	// Part two: the rest of the document, from the candidate's own session; then the whole of
	// it again over MCP changes nothing.
	session := context.WithValue(ctx, auth.LocalsUserID, target) //nolint:staticcheck // Fiber Locals keys are plain strings
	rest, err := json.Marshal(map[string]any{"about": doc["about"], "experience": doc["experience"]})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.transferH.ImportProfile(session, jx.Raw(rest)); err != nil {
		t.Fatalf("session import: %v", err)
	}
	again := into.ok("call_tool", importArgs(doc))
	counters := again["experience"].(map[string]any)
	if counters["achievements_created"] != float64(0) || counters["achievements_skipped"] != float64(3) || counters["employments_created"] != float64(0) {
		t.Fatalf("repeat import = %v, want everything matched", again)
	}

	// The candidate's session keeps the labels, never raising the model's claim.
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

	// Over MCP the agent is the author: nothing lands publishable, whatever the file says.
	viaAgent := seedAccount(t, pool, "export-agent@example.test", false)
	newMCPToolCaller(t, h, viaAgent).ok("call_tool", importArgs(map[string]any{"experience": doc["experience"]}))
	agentAtoms, err := bank.ListAtoms(ctx, viaAgent)
	if err != nil {
		t.Fatal(err)
	}
	if len(agentAtoms) != 3 {
		t.Fatalf("agent import = %d achievements, want 3", len(agentAtoms))
	}
	for _, a := range agentAtoms {
		if a.Provenance != experience.ProvenanceAgentInferred {
			t.Errorf("%q imported over MCP as %q, want agent_inferred", a.Claim, a.Provenance)
		}
	}
	owned, err := resumes.CandidateOwned(ctx, target)
	if err != nil {
		t.Fatal(err)
	}
	if owned.Headline != "Backend engineer" || owned.TotalYears != 7 {
		t.Fatalf("imported about = %+v", owned)
	}
	// The source's deliberate clears travel as clears, not as "nothing to say".
	if !owned.SummarySet || !owned.LanguagesSet || owned.CertificationsSet {
		t.Fatalf("imported clears = %+v, want summary and languages owned empty, certifications untouched", owned)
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

// Review regressions, on real rows with the bank folding achievement skills into the profile
// as production wires it.
func TestProfileImport_KeepsExplicitSkillsRefusesWholeListsAndReportsPartialBanks(t *testing.T) {
	pool := startPostgres(t)
	ctx := context.Background()
	queries := db.New(pool)
	profiles := userprofile.New(userprofile.NewQueriesRepository(queries))
	bank := experience.NewStore(experience.NewQueriesRepository(queries)).SetProfileSkills(profiles)
	profileH := newProfileHandlers(profiles, resume.New(nil, resume.NewQueriesRepository(queries)), bank)
	h := newProfileTransferHandlers(profileH, bank)
	importAs := func(user int64, doc map[string]any) (profileImportReport, error) {
		raw, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		var report profileImportReport
		resp, err := h.ImportProfile(context.WithValue(ctx, auth.LocalsUserID, user), jx.Raw(raw)) //nolint:staticcheck // Fiber Locals keys are plain strings
		if err == nil {
			if err := json.Unmarshal(resp.Data, &report); err != nil {
				t.Fatal(err)
			}
		}
		return report, err
	}
	goAchievement := map[string]any{"unplaced": []any{map[string]any{"claim": "Built Go services", "skills": []string{"go"}}}}

	// An explicit profile.skills wins over the skills new achievements bring along...
	explicit := seedAccount(t, pool, "import-skills@example.test", false)
	if _, err := importAs(explicit, map[string]any{"profile": map[string]any{"skills": []string{}}, "experience": goAchievement}); err != nil {
		t.Fatal(err)
	}
	if p, err := profiles.Get(ctx, explicit); err != nil || len(p.Skills) != 0 {
		t.Fatalf("skills after explicit [] = %v (%v), want empty", p.Skills, err)
	}
	// ...and without one the bank still folds its skills in.
	folded := seedAccount(t, pool, "import-fold@example.test", false)
	if _, err := profiles.Save(ctx, folded, nil, nil, nil, nil, nil, nil); err != nil { // the fold updates an existing profile
		t.Fatal(err)
	}
	if _, err := importAs(folded, map[string]any{"experience": goAchievement}); err != nil {
		t.Fatal(err)
	}
	if p, err := profiles.Get(ctx, folded); err != nil || !slices.Contains(p.Skills, "go") {
		t.Fatalf("skills after bank-only import = %v (%v), want go folded in", p.Skills, err)
	}

	// A refused excluded-companies list leaves the stored one as it was.
	withExclusion := seedAccount(t, pool, "import-exclude@example.test", false)
	if _, err := profiles.ExcludeCompany(ctx, withExclusion, "acme"); err != nil {
		t.Fatal(err)
	}
	if _, err := importAs(withExclusion, map[string]any{"profile": map[string]any{"excluded_companies": []string{strings.Repeat("x", 101)}}}); err == nil {
		t.Fatal("an over-long company slug was accepted")
	}
	if p, err := profiles.Get(ctx, withExclusion); err != nil || !slices.Equal(p.ExcludedCompanies, []string{"acme"}) {
		t.Fatalf("excluded companies after a refused import = %v (%v), want [acme]", p.ExcludedCompanies, err)
	}

	// So does a refused title list, and the preferences sent beside it are not written either.
	if _, err := profiles.SetTitles(ctx, withExclusion, []string{"Product Owner"}); err != nil {
		t.Fatal(err)
	}
	sixTitles := []string{"A", "B", "C", "D", "E", "F"}
	if _, err := importAs(withExclusion, map[string]any{"profile": map[string]any{"titles": sixTitles, "seniorities": []string{"senior"}}}); err == nil {
		t.Fatal("six titles were accepted")
	}
	if p, err := profiles.Get(ctx, withExclusion); err != nil || !slices.Equal(p.Titles, []string{"Product Owner"}) || len(p.Seniorities) != 0 {
		t.Fatalf("profile after a refused title import = %+v (%v), want titles [Product Owner] and no seniority", p, err)
	}

	// A bank that fails midway reports what it stored before the failure.
	partial := seedAccount(t, pool, "import-partial@example.test", false)
	report, err := importAs(partial, map[string]any{"experience": map[string]any{"employments": []any{
		map[string]any{"kind": "job", "company": "Acme", "role": "Engineer", "achievements": []any{map[string]any{"claim": "Shipped the billing rewrite"}}},
		map[string]any{"kind": "bogus", "company": "Initech", "role": "Engineer"},
	}}})
	if err != nil {
		t.Fatalf("partial bank import = %v, want a report", err)
	}
	if report.Failed[sectionExperience] == "" || report.Experience == nil ||
		report.Experience.EmploymentsCreated != 1 || report.Experience.AtomsCreated != 1 {
		t.Fatalf("partial bank report = %+v", report)
	}
}
