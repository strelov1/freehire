package atsapply

import (
	"slices"
	"testing"

	"github.com/strelov1/freehire/internal/ingest/applyform"
)

// The same priority on a field with options: a typed fact that is one of them wins. One that is
// none of them cannot answer the field, so what the candidate picked for this question does.
func TestResolve_ATypedFactOutranksABankedAnswerOnASelect(t *testing.T) {
	f := MergedField{ID: "question_1", Label: "What is your desired salary?", Kind: "select", Required: true,
		Options: []applyform.Option{{Label: "80000", Value: "1"}, {Label: "100000", Value: "2"}}}
	key, ok := matchBankAnswerKey(f)
	if !ok {
		t.Fatal("the salary question has no bank key")
	}
	answers := map[string]string{"desired_salary": "120000 USD per year", key: "80000"}

	if got, _, ok := resolveOne(f, answers, false, Facts{}); ok {
		t.Fatalf("resolved to %+v, want a park: the banked figure contradicts the typed one", got)
	}
}

// "Are you based in X?" matches the location rule, but a city is no answer to a yes or no, and
// neither is a "Yes" banked from another posting's question: what they say for this one is.
func TestResolve_ACityIsNoAnswerToAYesNoAboutWhereTheyAre(t *testing.T) {
	const question = "Are you based in London?"
	for _, c := range []struct {
		field MergedField
		want  string
	}{
		{yesNoField(question), "1"},
		// Ashby, Workable and Recruitee capture a yes/no control with no options.
		{MergedField{ID: "question_1", Label: question, Kind: "checkbox_group", Required: true}, "Yes"},
	} {
		key, ok := matchBankAnswerKey(c.field)
		if !ok {
			t.Fatal("the question has no bank key")
		}
		open := Resolve([]MergedField{c.field}, map[string]string{"location": "London, UK", key: "yes"}, false)
		if len(open.Fields) != 0 || len(open.Unmapped) != 1 {
			t.Errorf("%s: plan = %+v, want the question left open", c.field.Kind, open)
		}
		for name, answers := range map[string]map[string]string{
			"said for this posting": {"location": "London, UK", postingAnswerKey(t, 7, question): "yes"},
			// With no city in the profile the saved answer serves, as it did before.
			"no city stated": {key: "yes"},
		} {
			plan := Resolve([]MergedField{c.field}, answers, false, Facts{JobID: 7})
			if len(plan.Fields) != 1 || plan.Fields[0].Value != c.want {
				t.Errorf("%s, %s: plan = %+v, want %s", c.field.Kind, name, plan, c.want)
			}
		}
	}
}

// A stated fact a choice does not take says nothing about it, so the saved answer is read.
func TestResolve_AFactThatIsNoChoiceLeavesTheSavedAnswer(t *testing.T) {
	f := yesNoField("Do you have a LinkedIn profile?")
	key, ok := matchBankAnswerKey(f)
	if !ok {
		t.Fatal("the question has no bank key")
	}
	answers := map[string]string{"linkedin": "https://linkedin.com/in/ada", key: "Yes"}

	plan := Resolve([]MergedField{f}, answers, false)

	if len(plan.Fields) != 1 || plan.Fields[0].Value != "1" {
		t.Fatalf("plan = %+v, want the saved Yes", plan)
	}
}

// A notice period the select does not offer is the candidate's to pick, and the pick is kept in
// the bank: stopping at the profile's own figure would park the question again after every save.
func TestResolve_APickedNoticePeriodServesWhereTheProfilesIsNoOption(t *testing.T) {
	f := mergedField(t, mergedFromAPIOnly(loadManatalForm(t)), applyform.ManatalNoticePeriodID)
	key, ok := matchBankAnswerKey(f)
	if !ok {
		t.Fatal("the question has no bank key")
	}

	got, reason, ok := resolveOne(f, map[string]string{"notice_period": "14 days", key: "30 days"}, false, Facts{})

	if !ok || got.Value != "30 00:00:00" {
		t.Errorf("resolved %+v (%s), want the picked 30 days", got, reason)
	}
}

// A question the form answers with a choice is put to the candidate with the choices, whoever it
// is that asks: free text they type instead is taken by no form.
func TestResolve_AChoiceQuestionListsItsChoices(t *testing.T) {
	fields := []MergedField{
		{ID: "plan", Label: "Which of our plans do you use?", Kind: "select", Required: true,
			Options: []applyform.Option{{Label: " Free ", Value: "1"}, {Label: "Paid", Value: "2"}}},
		{ID: "used", Label: "Have you used our product?", Kind: "checkbox_group", Required: true},
		{ID: "why", Label: "Why us?", Kind: "textarea", Required: true},
	}
	want := map[string][]string{"Which of our plans do you use?": {"Free", "Paid"}, "Have you used our product?": {"Yes", "No"}, "Why us?": nil}

	plan := Resolve(fields, map[string]string{}, false)
	if len(plan.Unmapped) != len(fields) {
		t.Fatalf("unmapped = %+v, want all three", plan.Unmapped)
	}
	for _, u := range plan.Unmapped {
		if !slices.Equal(u.Options, want[u.Label]) {
			t.Errorf("open %q lists %q, want %q", u.Label, u.Options, want[u.Label])
		}
	}
	for _, p := range PreviewAnswers(fields, map[string]string{}, false).Pending {
		if !slices.Equal(p.Options, want[p.Label]) {
			t.Errorf("pending %q lists %q, want %q", p.Label, p.Options, want[p.Label])
		}
	}
}

// A choice question that is ABOUT a contact fact ("Do you have a preferred first name?") does
// not take the fact as its answer; the candidate's own answer to it does.
func TestResolve_AYesNoAboutAContactFactIsAnsweredFromTheBank(t *testing.T) {
	f := MergedField{ID: "question_2", Label: "Do you have a preferred first name?", Kind: "radio", Required: true,
		Options: []applyform.Option{{Label: "Yes", Value: "true"}, {Label: "No", Value: "false"}}}
	key, ok := matchBankAnswerKey(f)
	if !ok {
		t.Fatal("the question has no bank key")
	}
	answers := map[string]string{"first_name": "Ada", key: "No"}

	got, _, ok := resolveOne(f, answers, false, Facts{})
	if !ok || got.Value != "false" {
		t.Fatalf("resolved to %+v, %v; want the banked No (false)", got, ok)
	}
}
