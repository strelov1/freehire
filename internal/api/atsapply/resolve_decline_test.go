package atsapply

import (
	"testing"

	"github.com/strelov1/freehire/internal/ingest/applyform"
)

// An EEO/demographic question takes the form's own decline option, whatever the employer
// calls it — and never a demographic value.
func TestResolve_DemographicQuestionsTakeTheOfferedDeclineOption(t *testing.T) {
	cases := []struct {
		label string
		opts  []string
		want  string
		multi bool
	}{
		{"Gender: What gender do you most closely identify with?", []string{"Male", "Decline To Self Identify", "Female"}, "Decline To Self Identify", false},
		{"Please select up to 2 ethnicities that you most closely identify with.", []string{"Hispanic or Latino", "I don't wish to answer", "Asian", "White"}, "I don't wish to answer", true},
		{"Do you live with a disability (as outlined by the ADA)?", []string{"Yes, I have a disability, or have had one in the past", "No, I do not have a disability and have not had one in the past", "I do not want to answer"}, "I do not want to answer", false},
		{"Are you a veteran?", []string{"I am not a veteran", "Decline to self-identify", "I am a veteran"}, "Decline to self-identify", false},
		{"Are you a person of transgender experience?", []string{"No", "Yes", "Prefer not to respond"}, "Prefer not to respond", false},
		{"What sexual orientation do you most closely identify with?", []string{"Bisexual", "Heterosexual", "Prefer not to say"}, "Prefer not to say", true},
		{"What gender identity do you most closely identify with?", []string{"Non-binary", "Male", "Prefer to self-describe.", "I elect not to self-identify.", "Female"}, "I elect not to self-identify.", false},
		{"I identify my ethnicity as (mark all that apply)", []string{"White", "I choose not to provide this information", "Asian"}, "I choose not to provide this information", true},
		{"Você é uma pessoa com deficiência?", []string{"Sim", "Não", "Prefiro não responder"}, "Prefiro não responder", false},
	}
	for _, tc := range cases {
		f := MergedField{ID: "question_1", Label: tc.label, Kind: "select", Required: true, Multi: tc.multi}
		for _, o := range tc.opts {
			f.Options = append(f.Options, applyform.Option{Label: o, Value: o})
		}
		plan := Resolve([]MergedField{f}, map[string]string{}, false)
		if len(plan.Unmapped) != 0 || len(plan.Fields) != 1 || plan.Fields[0].Value != tc.want {
			t.Errorf("%q: plan = %+v, want the decline option %q", tc.label, plan, tc.want)
		}
	}
}

// No decline option on offer: the question stays with the candidate. "Prefer to
// self-identify" is a demographic choice, not a decline.
func TestResolve_DemographicQuestionWithoutADeclineOptionParks(t *testing.T) {
	cases := []struct {
		label string
		opts  []string
	}{
		{"Do you live with a disability?", []string{"No", "Yes"}},
		{"Are you a protected veteran?", []string{"I am not a protected veteran", "I am a protected veteran, but I choose not to self-identify the classifications to which I belong."}},
		{"Are you a veteran?", []string{"Decline to self-identify", "Decline to answer"}}, // two declines: which one is "the" decline?
		{"Please agree to the terms above:", []string{"Affirm", "Decline"}},               // "Decline" alone is an attestation's refusal, not a disclosure's
		{"What gender do you identify as?", []string{"Male", "Female", "Prefer to self-identify"}},
		{"I identify my ethnicity as", []string{"Other", "Speech", "Hearing", "Cognitive"}},
		{"What is your gender?", nil},
	}
	for _, tc := range cases {
		f := MergedField{ID: "question_1", Label: tc.label, Kind: "select", Required: true}
		for _, o := range tc.opts {
			f.Options = append(f.Options, applyform.Option{Label: o, Value: o})
		}
		plan := Resolve([]MergedField{f}, map[string]string{}, false)
		if plan.FullyResolved() {
			t.Errorf("%q with options %v: filled %q, want parked", tc.label, tc.opts, plan.Fields[0].Value)
		}
	}

	// A free-text demographic question has nothing to decline into.
	text := MergedField{ID: "question_2", Label: "What is your nationality?", Kind: "text", Required: true}
	if plan := Resolve([]MergedField{text}, map[string]string{}, false); plan.FullyResolved() {
		t.Errorf("a free-text demographic question was filled with %q", plan.Fields[0].Value)
	}
}

// An application attestation names every EEO category in its policy text, and offers
// "Affirm | Decline" for the WHOLE application. It is not a demographic question: taking the
// "Decline" would refuse the application on the candidate's behalf, and "Affirm" is a legal
// statement only they can make. Neither is touched, and the "I authorize ... to contact
// references" sentence in the same text does not make it a work-authorization question.
func TestResolve_AnAttestationMentioningEEOCategoriesIsNotADemographicQuestion(t *testing.T) {
	label := "District Policy: The School does not discriminate on the basis of race, color, national origin, age, sex or disability. " +
		"I authorize the School to contact references provided for employment reference checks. Please agree to the terms above:"
	f := MergedField{ID: "question_13056530007", Label: label, Kind: "select", Required: true,
		Options: []applyform.Option{{Label: "Affirm", Value: "1"}, {Label: "Decline", Value: "0"}}}
	for _, answers := range []map[string]string{{}, {"visa_sponsorship_needed": "yes", "authorized_countries": "US"}} {
		for _, facts := range []Facts{{}, {JobCountries: []string{"us"}}} {
			if plan := Resolve([]MergedField{f}, answers, false, facts); len(plan.Fields) != 0 {
				t.Errorf("attestation answered %q: want left to the candidate", plan.Fields[0].Value)
			}
		}
	}
	if isDemographicLabel(label) || isWorkAuthLabel(label) {
		t.Errorf("policy boilerplate classified as a question about the candidate")
	}
}

// A sensitive label that is NOT a demographic disclosure is never touched by the decline rule.
func TestResolve_DeclineRuleLeavesOtherSensitiveQuestionsAlone(t *testing.T) {
	cases := []struct {
		label string
		opts  []string
	}{
		{"What are your salary expectations?", []string{"Prefer not to say", "100k", "120k"}},
		{"Do you require sponsorship by an employer for your right to work in your current location?", []string{"Yes", "No", "Prefer not to answer"}},
		{"Qual é o seu CPF? (Formato: XXX.XXX.XXX-XX)", nil},
		{"By selecting Yes, I am consenting to the use of AI for evaluating my candidacy.", []string{"Yes", "No"}},
		{"Do you require any adjustments or accommodations during the recruitment process?", []string{"Yes", "No"}},
	}
	for _, tc := range cases {
		f := MergedField{ID: "question_1", Label: tc.label, Kind: "select", Required: true}
		for _, o := range tc.opts {
			f.Options = append(f.Options, applyform.Option{Label: o, Value: o})
		}
		if plan := Resolve([]MergedField{f}, map[string]string{}, false); plan.FullyResolved() {
			t.Errorf("%q: filled %q, want left for its own source", tc.label, plan.Fields[0].Value)
		}
	}
}

// A UK-style group list entry that MERELY ends in a decline ("White - Prefer not to say")
// still names a racial group: chosen with no ethnicity fact it would assert "White" to the
// employer. It is picked only when the candidate's own ethnicity fact states that group;
// with no category-neutral decline on the form, the question is the candidate's own.
func TestResolve_GroupSpecificDeclineNeedsTheCategoryFact(t *testing.T) {
	options := []applyform.Option{{Label: "White - Prefer not to say", Value: "w"}, {Label: "White - Irish", Value: "i"}, {Label: "Asian", Value: "a"}}
	f := MergedField{ID: "q", Label: "Race/Ethnic Background: What ethnicity do you most closely identify with?", Kind: "select", Required: true, Options: options}
	if plan := Resolve([]MergedField{f}, map[string]string{}, false); plan.FullyResolved() {
		t.Errorf("picked a racial group's decline with no ethnicity fact: %+v", plan.Fields)
	}
	// A group-neutral decline beside the group-specific ones is still taken.
	withNeutral := f
	withNeutral.Options = append([]applyform.Option{{Label: "Prefer not to say", Value: "n"}}, options...)
	if plan := Resolve([]MergedField{withNeutral}, map[string]string{}, false); len(plan.Fields) != 1 || plan.Fields[0].Value != "n" {
		t.Errorf("group-neutral decline: plan = %+v, want n", plan.Fields)
	}
}
