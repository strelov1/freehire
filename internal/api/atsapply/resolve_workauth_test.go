package atsapply

import (
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/dict/answertopic"
	"github.com/strelov1/freehire/internal/ingest/applyform"
)

// A sponsorship question whose options are STATEMENTS about needing sponsorship, not Yes/No.
// The candidate's own visa_sponsorship_needed names which statement is theirs. Here the
// statements ALSO assert Canadian authorization, so that claim must hold on its own
// (authorized_countries against the posting's country) before either is chosen.
func TestResolve_SponsorshipQuestionWithStatementOptions(t *testing.T) {
	options := []applyform.Option{
		{Label: "I am legally authorized to work in Canada and do not require sponsorship.", Value: "0"},
		{Label: "I require employer sponsorship.", Value: "1"},
	}
	f := MergedField{ID: "question_1", Label: "What is your current work authorization status in Canada?", Kind: "select", Required: true, Options: options}
	cases := map[string]string{"no": "0", "yes": "1"}
	for stored, want := range cases {
		answers := map[string]string{"visa_sponsorship_needed": stored, "authorized_countries": "CA"}
		plan := Resolve([]MergedField{f}, answers, false, Facts{JobCountries: []string{"ca"}})
		if len(plan.Fields) != 1 || plan.Fields[0].Value != want {
			t.Errorf("visa_sponsorship_needed=%s: plan = %+v, want option %s", stored, plan.Fields, want)
		}
	}
	if plan := Resolve([]MergedField{f}, map[string]string{}, false); plan.FullyResolved() {
		t.Errorf("answered with the sponsorship answer unstated: %+v", plan.Fields)
	}
	// Two options that both require sponsorship, or none that does: nothing to map onto.
	ambiguous := f
	ambiguous.Options = []applyform.Option{{Label: "I require employer sponsorship.", Value: "1"}, {Label: "I require sponsorship now.", Value: "2"}}
	if plan := Resolve([]MergedField{ambiguous}, map[string]string{"visa_sponsorship_needed": "yes"}, false); plan.FullyResolved() {
		t.Errorf("two sponsorship statements: picked %q, want parked", plan.Fields[0].Value)
	}
}

// Holding a permit or a visa is not the same fact as needing sponsorship: a candidate who
// needs none would otherwise be declared to hold none.
func TestResolve_PermitPossessionIsNotASponsorshipQuestion(t *testing.T) {
	for _, label := range []string{"Do you have a valid work permit for Germany?", "Do you hold a valid work visa for Germany?"} {
		// Not from the sponsorship answer, in either direction.
		for _, stored := range []string{"yes", "no"} {
			if plan := Resolve([]MergedField{yesNoField(label)}, map[string]string{"visa_sponsorship_needed": stored}, false, Facts{JobCountries: []string{"de"}}); plan.FullyResolved() {
				t.Errorf("%q answered %q from visa_sponsorship_needed=%s", label, plan.Fields[0].Value, stored)
			}
		}
		// It is an authorization question: the stated countries against the posting's.
		plan := Resolve([]MergedField{yesNoField(label)}, map[string]string{"authorized_countries": "DE"}, false, Facts{JobCountries: []string{"de"}})
		if len(plan.Fields) != 1 || plan.Fields[0].Value != "1" {
			t.Errorf("%q: plan = %+v, want Yes from authorized_countries on a German posting", label, plan)
		}
	}
	// Needing one is a sponsorship question, visa word or not.
	plan := Resolve([]MergedField{yesNoField("Do you require a visa to work in Germany?")}, map[string]string{"visa_sponsorship_needed": "no"}, false, Facts{})
	if len(plan.Fields) != 1 || plan.Fields[0].Value != "0" {
		t.Errorf("a visa REQUIREMENT question = %+v, want No from visa_sponsorship_needed", plan.Fields)
	}
}

// Work authorization is answered ONLY from the candidate's stated countries plus THIS
// posting's country, or from their stated sponsorship need. Both are structured facts; no
// model drafts either, and a missing fact parks exactly as before.
func TestResolve_WorkAuthorizationAnswersFromStructuredFacts(t *testing.T) {
	authUS := map[string]string{"authorized_countries": "US", "visa_sponsorship_needed": "no"}
	authBR := map[string]string{"authorized_countries": "BR", "visa_sponsorship_needed": "yes"}
	us := Facts{JobCountries: []string{"us"}}

	cases := []struct {
		name    string
		label   string
		answers map[string]string
		facts   Facts
		want    string // "1" yes, "0" no
	}{
		{"authorized in posting country", "Are you currently authorized to work in the U.S.?", authUS, us, "1"},
		{"authorized, wording 2", "Are you legally authorized to work in the United States?", authUS, us, "1"},
		{"not authorized in posting country", "Are you currently authorized to work in the U.S.?", authBR, us, "0"},
		{"posting spans two countries, one authorized", "Are you legally authorized to work in the United States or Canada?", map[string]string{"authorized_countries": "CA"}, Facts{JobCountries: []string{"us", "ca"}}, "1"},
		{"needs no sponsorship", "Do you now, or will you in the future, require immigration sponsorship to work at Reddit?", authUS, Facts{}, "0"},
		{"needs sponsorship", "Do you now, or in the future, require immigration sponsorship for employment visa status?", authBR, Facts{}, "1"},
		{"plain sponsorship ask", "Do you need visa sponsorship?", authUS, Facts{}, "0"},
	}
	for _, tc := range cases {
		plan := Resolve([]MergedField{yesNoField(tc.label)}, tc.answers, false, tc.facts)
		if len(plan.Unmapped) != 0 || len(plan.Fields) != 1 || plan.Fields[0].Value != tc.want {
			t.Errorf("%s (%q): plan = %+v, want option %q", tc.name, tc.label, plan, tc.want)
		}
	}
}

func TestResolve_WorkAuthorizationParksWithoutAFact(t *testing.T) {
	authUS := map[string]string{"authorized_countries": "US", "visa_sponsorship_needed": "no"}
	cases := []struct {
		name, label string
		answers     map[string]string
		facts       Facts
	}{
		{"nothing stated", "Are you currently authorized to work in the U.S.?", map[string]string{}, Facts{JobCountries: []string{"us"}}},
		{"posting country unknown", "Are you currently authorized to work in the U.S.?", authUS, Facts{}},
		{"sponsorship unstated", "Do you now or in the future require sponsorship?", map[string]string{"authorized_countries": "US"}, Facts{}},
		{"eligibility type asked, not yes/no", "Which best describes your work authorisation status for the location of the posting?", authUS, Facts{JobCountries: []string{"us"}}},
		{"conditional on eligibility", "If you are eligible, please select the status that allows you to work and live in that Country", authUS, Facts{JobCountries: []string{"us"}}},
	}
	for _, tc := range cases {
		f := yesNoField(tc.label)
		if strings.Contains(tc.label, "Which best describes") || strings.Contains(tc.label, "If you are eligible") {
			f.Options = nil
			f.Kind = "select"
		}
		if plan := Resolve([]MergedField{f}, tc.answers, false, tc.facts); plan.FullyResolved() {
			t.Errorf("%s: filled %q, want parked", tc.name, plan.Fields[0].Value)
		}
	}
}

// A country named only inside the question's words is NOT a fact this can use: the location
// dictionary resolves location lines ("Berlin (Germany)"), not sentences, and reading one out
// of prose would be a guess. Only the posting's own countries (jobs.countries) count.
func TestResolve_WorkAuthorizationIgnoresACountryNamedInTheQuestion(t *testing.T) {
	answers := map[string]string{"authorized_countries": "GB"}
	plan := Resolve([]MergedField{yesNoField("Do you currently have the right to work in the UK?")}, answers, false, Facts{})
	if plan.FullyResolved() {
		t.Fatalf("answered from a country parsed out of the question's words: %+v", plan.Fields)
	}
	// The same question on a posting known to be in the UK is answered.
	plan = Resolve([]MergedField{yesNoField("Do you currently have the right to work in the UK?")}, answers, false, Facts{JobCountries: []string{"gb"}})
	if len(plan.Unmapped) != 0 || plan.Fields[0].Value != "1" {
		t.Fatalf("plan = %+v, want Yes from authorized_countries on a UK posting", plan)
	}
}

// The stored country list is a list, not an answer: on a free-text work-authorization question
// it must not be typed into the box as "US, BR". Only the candidate's own sponsorship yes/no
// reaches a text field, verbatim.
func TestResolve_WorkAuthorizationTextQuestionNeverTakesTheCountryList(t *testing.T) {
	answers := map[string]string{"authorized_countries": "US, BR", "visa_sponsorship_needed": "No"}
	text := func(label string) MergedField {
		return MergedField{ID: "question_1", Label: label, Kind: "text", Required: true}
	}
	if plan := Resolve([]MergedField{text("Are you authorized to work in the US?")}, answers, false, Facts{JobCountries: []string{"us"}}); len(plan.Fields) != 0 {
		t.Errorf("a free-text authorization question was filled %q: want parked", plan.Fields[0].Value)
	}
	plan := Resolve([]MergedField{text("Will you require visa sponsorship?")}, answers, false, Facts{})
	if len(plan.Fields) != 1 || plan.Fields[0].Value != "No" {
		t.Errorf("a free-text sponsorship question = %+v, want the stored yes/no verbatim", plan.Fields)
	}
	// A select whose stored answer is neither yes nor no has no option to pick.
	plan = Resolve([]MergedField{yesNoField("Will you require visa sponsorship?")}, map[string]string{"visa_sponsorship_needed": "maybe"}, false, Facts{})
	if plan.FullyResolved() {
		t.Errorf("a sponsorship select was answered from %q: want parked", "maybe")
	}
}

func TestResolve_SponsorshipQuestionIsNeverAnsweredNoWithoutTheFact(t *testing.T) {
	// Authorized in the country says nothing about needing sponsorship later.
	plan := Resolve([]MergedField{yesNoField("Will you now or in the future require visa sponsorship?")},
		map[string]string{"authorized_countries": "US"}, false, Facts{JobCountries: []string{"us"}})
	if plan.FullyResolved() {
		t.Fatalf("a sponsorship question was answered from authorized_countries: %+v", plan.Fields)
	}
}

// A statement option may assert MORE than sponsorship — "I am legally authorized to work in
// Canada and do not require sponsorship". The sponsorship fact alone does not establish the
// Canadian authorization, so the option is not picked without it. With authorized_countries
// covering the posting's country, both claims hold and the statement is chosen.
func TestResolve_SponsorshipStatementMustNotAssertUnverifiedAuthorization(t *testing.T) {
	options := []applyform.Option{
		{Label: "I am legally authorized to work in Canada and do not require sponsorship.", Value: "0"},
		{Label: "I require employer sponsorship.", Value: "1"},
	}
	f := MergedField{ID: "question_1", Label: "What is your current work authorization status in Canada?", Kind: "select", Required: true, Options: options}
	for _, tc := range []struct {
		name, auth, want string
		facts            Facts
	}{
		{"authorization unstated parks", "", "", Facts{JobCountries: []string{"ca"}}},
		{"authorized elsewhere parks", "BR", "", Facts{JobCountries: []string{"ca"}}},
		{"authorized in the posting country answers", "CA", "0", Facts{JobCountries: []string{"ca"}}},
	} {
		answers := map[string]string{"visa_sponsorship_needed": "no"}
		if tc.auth != "" {
			answers["authorized_countries"] = tc.auth
		}
		plan := Resolve([]MergedField{f}, answers, false, tc.facts)
		if tc.want == "" {
			if plan.FullyResolved() {
				t.Errorf("%s: answered %+v from the sponsorship fact alone", tc.name, plan.Fields)
			}
			continue
		}
		if len(plan.Fields) != 1 || plan.Fields[0].Value != tc.want {
			t.Errorf("%s: plan = %+v, want option %s", tc.name, plan.Fields, tc.want)
		}
	}
}

// The refusal is the work-authorization SUBSET of sensitiveTerms, not the whole list.
// Salary is on that list and the salary case is the feature's headline; demographic
// questions are on it too and are the candidate's own answer to give. Only authorization is
// unanswerable here, because only it depends on a country nothing in this package holds.
func TestMatchBankAnswerKey_RefusesOnlyTheWorkAuthorizationSubset(t *testing.T) {
	refused := []string{
		"Are you legally authorized to work in the country in which this position is located?",
		"Do you now or in the future require sponsorship to work in the United States?",
		"Do you have the right to work in the UK?",
		"Will you require a visa?",
		"Are you eligible to work as an independent contractor in your current country of residence?",
		"Are you authorised to work in the UK?",
	}
	for _, label := range refused {
		if key, ok := matchBankAnswerKey(MergedField{Label: label}); ok {
			t.Errorf("matchBankAnswerKey(%q) = %q, true; want a refusal", label, key)
		}
	}

	kept := []string{
		"What is your desired salary?",
		"Compensation expectations",
		"Are you a protected veteran?",
		"Which state do you currently reside in?",
	}
	for _, label := range kept {
		if _, ok := matchBankAnswerKey(MergedField{Label: label}); !ok {
			t.Errorf("matchBankAnswerKey(%q) refused — only work authorization is refused here", label)
		}
	}
}

// What the resolver parks as work authorization the bank must refuse to recall, and the review
// screen, which mirrors the bank's list, must not ask. A phrasing the resolver parks but the
// bank recalls is answered by the candidate, ignored, and parked again on every retry: a
// production attempt did that five times on the first label here (2026-12-14).
func TestResolve_AWorkAuthorizationParkIsNeverAnAnswerableQuestion(t *testing.T) {
	for _, label := range []string{
		"Are you eligible to work as an independent contractor in your current country of residence?",
		"Are you authorised to work in the UK?",
		"Do you hold a valid work permit for Germany?",
		"Are you legally entitled to work in Australia?",
	} {
		topic, _ := bankTopicKeyForTest(t, label)
		plan := Resolve([]MergedField{{ID: "question_1", Label: label, Kind: "text", Required: true}}, map[string]string{topic: "Yes"}, false)
		if plan.FullyResolved() {
			t.Errorf("%q: answered from the bank, want it parked as work authorization", label)
		}
		if answertopic.Recallable(label) {
			t.Errorf("%q: parked as work authorization, but the bank and the review screen take an answer for it", label)
		}
	}
}
