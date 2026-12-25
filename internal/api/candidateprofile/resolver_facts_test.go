package candidateprofile

import (
	"context"
	"testing"

	"github.com/strelov1/freehire/internal/candidate/cv"
)

// The facts only the application-form resolver reads (atsapply): the English level off the CV's
// own language entry, and the accepted work modes off the job-search profile.
func TestAssemble_ResolverFacts(t *testing.T) {
	cases := []struct {
		name      string
		languages []cv.Language
		english   string
	}{
		{"CEFR code", []cv.Language{{Name: "Portuguese", Level: "Native"}, {Name: "English", Level: "C1"}}, "C1"},
		{"word", []cv.Language{{Name: "english", Level: "Fluent"}}, "Fluent"},
		{"level on its own", []cv.Language{{Level: "English — B2"}}, "B2"},
		{"no level stated", []cv.Language{{Name: "English"}}, ""},
		{"no English", []cv.Language{{Name: "German", Level: "Native"}}, ""},
		{"none at all", nil, ""},
	}
	for _, tc := range cases {
		a := assemblerWith(fakeCV{doc: cv.Document{Languages: tc.languages}, ok: true}, resumeextractZero(), true, "ada@example.test")
		profile, err := a.Assemble(context.Background(), 1)
		if err != nil {
			t.Fatalf("Assemble: %v", err)
		}
		if got := profile.FieldsWithBankedAnswers()["english_level"]; got != tc.english {
			t.Errorf("%s: english_level = %q, want %q", tc.name, got, tc.english)
		}
	}
}

// Work modes come from the job-search profile's location preferences, and only when stated.
func TestAssemble_WorkModesFromTheProfile(t *testing.T) {
	a := assemblerWith(fakeCV{ok: true}, resumeextractZero(), true, "ada@example.test").
		WithProfileLocation(fakeProfiles{prefs: `{"work_modes":["remote","hybrid"],"relocation":{"open":true}}`})
	profile, err := a.Assemble(context.Background(), 1)
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}
	if got := profile.FieldsWithBankedAnswers()["work_modes"]; got != "hybrid, remote" {
		t.Errorf("work_modes = %q, want %q", got, "hybrid, remote")
	}
	if got := profile.FieldsWithBankedAnswers()["relocation_open"]; got != "yes" {
		t.Errorf("relocation_open = %q, want yes — an open relocation flag is a stated fact", got)
	}

	bare := assemblerWith(fakeCV{ok: true}, resumeextractZero(), true, "ada@example.test").
		WithProfileLocation(fakeProfiles{prefs: `{"base":{"country":"br","city":"Florianópolis"}}`})
	profile, err = bare.Assemble(context.Background(), 1)
	if err != nil {
		t.Fatalf("Assemble: %v", err)
	}
	if got := profile.FieldsWithBankedAnswers()["work_modes"]; got != "" {
		t.Errorf("work_modes = %q, want empty when the profile states none", got)
	}
}

// These never reach the extension's autofill model prompt: Fields() marshals into it, and a
// CV language level there would widen its grounding gate for free text.
func TestFields_ResolverFactsStayOutOfTheAutofillPrompt(t *testing.T) {
	for _, key := range []string{"english_level", "work_modes", "relocation_open"} {
		if _, ok := (Profile{}).Fields()[key]; ok {
			t.Errorf("Fields() carries %q — it belongs to the form resolver only", key)
		}
	}
}
