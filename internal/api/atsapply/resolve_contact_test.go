package atsapply

import (
	"testing"
)

// The blocking question labels production attempts parked on (aggregated, 45 days to
// 2026-12-08), each with the answer source that should now cover it.
func TestResolve_ContactAndIdentityLabelsResolveFromProfileFields(t *testing.T) {
	cases := []struct {
		label, id, key, want string
	}{
		{"Location", "1234567", "location", "Lisbon, Portugal"},
		{"Current Location", "field-9876543", "location", "Lisbon, Portugal"},
		{"Where are you currently based?", "question_1", "location", "Lisbon, Portugal"},
		{"Phone", "phone-number", "phone", "+351 900 000 000"},
		{"Phone number", "1234567890", "phone", "+351 900 000 000"},
		{"LinkedIn Profile", "question_6918299009", "linkedin", "https://linkedin.com/in/ada"},
		{"LinkedIn", "e44c00b3-feb7-42d1-a87b-b7cf09659e1f", "linkedin", "https://linkedin.com/in/ada"},
		{"Please provide a link to your LinkedIn profile.", "1234567891", "linkedin", "https://linkedin.com/in/ada"},
		{"Preferred First Name", "question_5", "first_name", "Ada"},
		{"Preferred Name", "question_6", "first_name", "Ada"},
		{"Github Profile", "1234567892", "github", "https://github.com/ada"},
		{"GitHub/GitLab (or equivalent) URL", "1234567893", "github", "https://github.com/ada"},
		{"Website or portfolio", "1234567894", "portfolio", "https://ada.dev"},
		{"Portfolio Link", "1234567895", "portfolio", "https://ada.dev"},
	}
	answers := map[string]string{
		"location": "Lisbon, Portugal", "phone": "+351 900 000 000",
		"linkedin": "https://linkedin.com/in/ada", "github": "https://github.com/ada",
		"portfolio": "https://ada.dev", "first_name": "Ada",
	}
	for _, tc := range cases {
		field := MergedField{ID: tc.id, Label: tc.label, Kind: "text", Required: true}
		plan := Resolve([]MergedField{field}, answers, false)
		if len(plan.Unmapped) != 0 || len(plan.Fields) != 1 || plan.Fields[0].Value != tc.want {
			t.Errorf("%q (id %q): plan = %+v, want it answered from %s", tc.label, tc.id, plan, tc.key)
		}
	}
}

// A label that merely mentions a contact word asks something else, and an optional contact
// field the candidate left empty stays untouched.
func TestResolve_ContactLabelRulesDoNotOverreach(t *testing.T) {
	park := []struct{ label, id string }{
		{"What is your country of residence?", "question_2"},
		{"Which state do you currently reside in?", "question_3"},
		{"What is the first line of your address?", "question_4"},
		{"What is your phone's area code?", "question_5"},
		{"Email Confirmation", "email_confirmation"},
		{"Do you have a valid work permit for Germany?", "question_6"},
	}
	answers := map[string]string{"location": "Lisbon, Portugal", "phone": "+351 900 000 000", "linkedin": "https://linkedin.com/in/ada"}
	for _, tc := range park {
		plan := Resolve([]MergedField{{ID: tc.id, Label: tc.label, Kind: "text", Required: true}}, answers, false)
		if len(plan.Fields) != 0 {
			t.Errorf("%q: filled %q from a contact fact, want parked", tc.label, plan.Fields[0].Value)
		}
	}

	optional := MergedField{ID: "question_9", Label: "Website", Kind: "text"}
	if plan := Resolve([]MergedField{optional}, answers, false); len(plan.Fields) != 0 {
		t.Errorf("an optional Website with no portfolio stated was filled: %+v", plan.Fields)
	}
}

// Greenhouse's own field id for "Preferred First Name" resolves by id as well as by label.
func TestResolve_PreferredNameIDResolvesFromFirstName(t *testing.T) {
	plan := Resolve([]MergedField{{ID: "preferred_name", Label: "Preferred First Name", Kind: "text"}}, map[string]string{"first_name": "Ada"}, false)
	if len(plan.Fields) != 1 || plan.Fields[0].Value != "Ada" {
		t.Fatalf("plan = %+v, want preferred_name filled from first_name", plan)
	}
}
