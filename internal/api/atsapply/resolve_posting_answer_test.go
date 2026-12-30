package atsapply

import (
	"slices"
	"testing"

	"github.com/strelov1/freehire/internal/dict/answertopic"
	"github.com/strelov1/freehire/internal/ingest/applyform"
)

// A real form's question that once sent an application round in a loop: asked by a posting in one
// country of a candidate who may work only in another and needs no sponsorship. Neither statement
// holds on those facts, so only the candidate can say which is true.
const offerCountryQuestion = "Are you currently authorized to work for any employer in the country outlined for this role?"

const (
	noSponsorshipOption = "No, I can work for any employer in the offer location without sponsorship"
	needSponsorOption   = "Yes, I require sponsorship for work authorization in the offer location"
)

func offerCountryField() MergedField {
	return MergedField{
		ID: "question_1", Label: offerCountryQuestion, Kind: "select", Required: true,
		Options: []applyform.Option{{Label: noSponsorshipOption, Value: "0"}, {Label: needSponsorOption, Value: "1"}},
	}
}

func conflictingFacts() map[string]string {
	return map[string]string{"authorized_countries": "DE", "visa_sponsorship_needed": "no"}
}

// postingAnswerKey is the answers-map key of what the candidate said for one posting.
func postingAnswerKey(t *testing.T, jobID int64, question string) string {
	t.Helper()
	topic, ok := answertopic.ForPosting(jobID, question)
	if !ok {
		t.Fatalf("ForPosting(%d, %q) refused", jobID, question)
	}
	return bankAnswerKeyPrefix + topic
}

func TestResolve_TheCandidatesAnswerForThisPostingFillsARightToWorkQuestion(t *testing.T) {
	facts := Facts{JobCountries: []string{"ca"}, JobID: 7}
	answers := conflictingFacts()
	answers[postingAnswerKey(t, 7, offerCountryQuestion)] = needSponsorOption

	plan := Resolve([]MergedField{offerCountryField()}, answers, false, facts)

	if len(plan.Fields) != 1 || plan.Fields[0].Value != "1" {
		t.Fatalf("plan = %+v, want the option the candidate picked", plan)
	}
}

func TestResolve_AnAnswerThatIsNotAnOfferedOptionIsNotGuessed(t *testing.T) {
	facts := Facts{JobCountries: []string{"ca"}, JobID: 7}
	answers := conflictingFacts()
	// "Yes" would read as the option that starts with it, which says the opposite of what a
	// candidate answering "are you authorized?" means.
	answers[postingAnswerKey(t, 7, offerCountryQuestion)] = "Yes"

	plan := Resolve([]MergedField{offerCountryField()}, answers, false, facts)

	if len(plan.Fields) != 0 || len(plan.Unmapped) != 1 {
		t.Fatalf("plan = %+v, want the question left open", plan)
	}
	if got := plan.Unmapped[0].Options; !slices.Equal(got, []string{noSponsorshipOption, needSponsorOption}) {
		t.Errorf("open question's options = %q, want the form's own", got)
	}
}

func TestResolve_AnAnswerForOnePostingIsNotUsedOnAnother(t *testing.T) {
	answers := conflictingFacts()
	answers[postingAnswerKey(t, 7, offerCountryQuestion)] = needSponsorOption
	// And the plain bank stays closed to this question, as before.
	answers[bankAnswerKeyPrefix+"are you currently authorized to work for any employer in the country outlined for this role"] = needSponsorOption

	plan := Resolve([]MergedField{offerCountryField()}, answers, false, Facts{JobCountries: []string{"ca"}, JobID: 8})

	if len(plan.Fields) != 0 {
		t.Fatalf("plan = %+v, want nothing answered for another posting", plan.Fields)
	}
}

// What they said about this form beats what the stored facts would give.
func TestResolve_ThePostingAnswerBeatsTheStoredFacts(t *testing.T) {
	const question = "Are you authorized to work in Germany?"
	answers := map[string]string{"authorized_countries": "DE", postingAnswerKey(t, 7, question): "No"}

	plan := Resolve([]MergedField{yesNoField(question)}, answers, false, Facts{JobCountries: []string{"de"}, JobID: 7})

	if len(plan.Fields) != 1 || plan.Fields[0].Value != "0" {
		t.Fatalf("plan = %+v, want the No they gave", plan)
	}
}

// The employer reworded the options after the candidate picked one: the facts, which would answer
// this question, must not say something else in their name.
func TestResolve_APickTheFormNoLongerOffersLeavesTheQuestionOpen(t *testing.T) {
	const question = "Are you authorized to work in Germany?"
	answers := map[string]string{"authorized_countries": "DE", postingAnswerKey(t, 7, question): "No, I need sponsorship"}

	plan := Resolve([]MergedField{yesNoField(question)}, answers, false, Facts{JobCountries: []string{"de"}, JobID: 7})

	if len(plan.Fields) != 0 || len(plan.Unmapped) != 1 {
		t.Fatalf("plan = %+v, want the question left open", plan)
	}
}

// Ashby, Workable and Recruitee capture a yes/no control with no options, which read as free text.
func TestResolve_ABooleanControlTakesOnlyYesOrNo(t *testing.T) {
	field := MergedField{ID: "q", Label: offerCountryQuestion, Kind: "checkbox_group", Required: true}
	facts := Facts{JobCountries: []string{"ca"}, JobID: 7}
	said := func(answer string) Plan {
		return Resolve([]MergedField{field}, map[string]string{postingAnswerKey(t, 7, offerCountryQuestion): answer}, false, facts)
	}

	open := said("I hold a permit until June")
	if len(open.Fields) != 0 || len(open.Unmapped) != 1 || !slices.Equal(open.Unmapped[0].Options, []string{"Yes", "No"}) {
		t.Fatalf("plan = %+v, want the question left open with yes and no", open)
	}
	if answered := said("yes"); len(answered.Fields) != 1 || answered.Fields[0].Value != "Yes" {
		t.Fatalf("plan = %+v, want Yes", answered)
	}
}

// The review shows what will be sent in words, and an open question with the options to pick from.
func TestPreviewAnswers_ShowsOptionWordingNotPlatformValues(t *testing.T) {
	facts := Facts{JobCountries: []string{"ca"}, JobID: 7}

	open := PreviewAnswers([]MergedField{offerCountryField()}, conflictingFacts(), false, facts)
	if len(open.Pending) != 1 || !slices.Equal(open.Pending[0].Options, []string{noSponsorshipOption, needSponsorOption}) {
		t.Fatalf("pending = %+v, want the form's options listed", open.Pending)
	}

	answers := conflictingFacts()
	answers[postingAnswerKey(t, 7, offerCountryQuestion)] = needSponsorOption
	answered := PreviewAnswers([]MergedField{offerCountryField()}, answers, false, facts)
	if len(answered.Fields) != 1 || answered.Fields[0].Value != needSponsorOption {
		t.Fatalf("fields = %+v, want the option's wording", answered.Fields)
	}
}

// resolveStandard parks every one of these before the bank is read, so a plain save reached no
// form: what the candidate says to one is kept for the posting and read there.
func TestResolve_AStandardQuestionTakesTheAnswerForThisPosting(t *testing.T) {
	choice := func(label string, options ...string) MergedField {
		f := MergedField{ID: "question_1", Label: label, Kind: "select", Required: true}
		for _, o := range options {
			f.Options = append(f.Options, applyform.Option{Label: o, Value: "v:" + o})
		}
		return f
	}
	for _, c := range []struct {
		field  MergedField
		answer string
	}{
		{choice("Are you willing to relocate for this role?", "Yes", "No"), "Yes"},
		{choice("Can you work from our office three days a week?", "Yes", "No"), "No"},
		{choice("What is your gender?", "Female", "Male"), "Female"},
		{choice("What is your nationality?", "Peruvian", "Other"), "Other"},
		{choice("What is your level of English?", "Basic", "Fluent"), "Fluent"},
		{choice("How did you hear about us?", "A friend", "An event"), "An event"},
	} {
		t.Run(c.field.Label, func(t *testing.T) {
			if !AnsweredPerPosting(c.field.Label, len(c.field.Options) > 0) {
				t.Fatal("not answered per posting")
			}
			facts := Facts{JobID: 7}
			general, ok := answertopic.Of(c.field.Label)
			if !ok {
				t.Fatal("no topic")
			}
			if plan := Resolve([]MergedField{c.field}, map[string]string{bankAnswerKeyPrefix + general: c.answer}, false, facts); len(plan.Fields) != 0 {
				t.Errorf("plan = %+v, want the general bank still closed to this question", plan.Fields)
			}
			answers := map[string]string{postingAnswerKey(t, 7, c.field.Label): c.answer}
			plan := Resolve([]MergedField{c.field}, answers, false, facts)
			if len(plan.Fields) != 1 || plan.Fields[0].Value != "v:"+c.answer {
				t.Errorf("plan = %+v, want v:%s", plan, c.answer)
			}
		})
	}
}

// The stored preference answers it until the candidate says otherwise for this posting.
func TestResolve_ThePostingAnswerBeatsTheRelocationPreference(t *testing.T) {
	const question = "Are you willing to relocate for this role?"
	answers := map[string]string{"willing_to_relocate": "yes", postingAnswerKey(t, 7, question): "No"}

	plan := Resolve([]MergedField{yesNoField(question)}, answers, false, Facts{JobID: 7})

	if len(plan.Fields) != 1 || plan.Fields[0].Value != "0" {
		t.Fatalf("plan = %+v, want the No they gave", plan)
	}
}

func TestAnsweredPerPosting_LeavesTheOtherQuestionsToTheBank(t *testing.T) {
	for _, c := range []struct {
		question string
		choices  bool
		want     bool
	}{
		{"Why do you want to work here?", false, false},
		{"What are your salary expectations?", false, false},
		{"Are you based in London?", false, false},
		{"How many years of Go do you have?", false, false},
		{"Have you used our product?", true, false},
		{"Do you have a preferred first name?", true, false},
		{"Do you have a LinkedIn profile?", true, false},
		// The profile holds a pay figure and a city: offered as a choice, these ask whether theirs
		// fits this posting.
		{"What is your desired salary?", true, true},
		{"Do your salary expectations fit our range?", true, true},
		{"Are you based in London?", true, true},
		{"Do you live within commuting distance of the job location?", true, true},
		{offerCountryQuestion, false, true},
	} {
		if got := AnsweredPerPosting(c.question, c.choices); got != c.want {
			t.Errorf("AnsweredPerPosting(%q, %v) = %v, want %v", c.question, c.choices, got, c.want)
		}
	}
}

// A "Yes" the bank got from another posting's salary range or whereabouts question says nothing
// about this one's: only what the candidate says for this posting does.
func TestResolve_AnotherPostingsYesDoesNotAnswerThisOne(t *testing.T) {
	for _, c := range []struct{ question, factKey, fact string }{
		{"Do your salary expectations fit our range of 30,000 to 35,000 USD?", "desired_salary", "120000 USD/year"},
		{"Are you based in the country where this role is located?", "location", "London, UK"},
	} {
		t.Run(c.question, func(t *testing.T) {
			topic, ok := answertopic.Of(c.question)
			if !ok {
				t.Fatal("no topic")
			}
			field, facts := yesNoField(c.question), Facts{JobID: 7}
			answers := map[string]string{c.factKey: c.fact, bankAnswerKeyPrefix + topic: "Yes"}

			if plan := Resolve([]MergedField{field}, answers, false, facts); len(plan.Fields) != 0 {
				t.Fatalf("plan = %+v, want the question left open", plan.Fields)
			}
			answers[postingAnswerKey(t, 7, c.question)] = "No"
			if plan := Resolve([]MergedField{field}, answers, false, facts); len(plan.Fields) != 1 || plan.Fields[0].Value != "0" {
				t.Fatalf("plan = %+v, want the No they gave for this posting", plan)
			}
		})
	}
}

// Teamtailor's lone checkbox, and a DOM-only one, list their own value as the choice: ticking it is
// the yes the candidate gives.
func TestResolve_ALoneCheckboxIsAYes(t *testing.T) {
	const question = "Do you confirm your details are accurate?"
	topic, ok := answertopic.Of(question)
	if !ok {
		t.Fatal("no topic")
	}
	for _, mark := range []string{"1", "on"} {
		field := MergedField{ID: "q", Label: question, Kind: "checkbox_group", Required: true,
			Options: []applyform.Option{{Label: mark, Value: mark}}}

		open := Resolve([]MergedField{field}, nil, false)
		if len(open.Unmapped) != 1 || !slices.Equal(open.Unmapped[0].Options, []string{"Yes"}) {
			t.Fatalf("%q: plan = %+v, want the question left open with a yes", mark, open)
		}
		plan := Resolve([]MergedField{field}, map[string]string{bankAnswerKeyPrefix + topic: "Yes"}, false)
		if len(plan.Fields) != 1 || plan.Fields[0].Value != mark {
			t.Fatalf("%q: plan = %+v, want the box ticked", mark, plan)
		}
		shown := PreviewAnswers([]MergedField{field}, map[string]string{bankAnswerKeyPrefix + topic: "Yes"}, false)
		if len(shown.Fields) != 1 || shown.Fields[0].Value != "Yes" {
			t.Errorf("%q: preview = %+v, want the tick shown as a yes", mark, shown.Fields)
		}
	}
}

// A yes or no saved for a question that asks a figure, a place or a date was about one posting: it
// never answers another, whether the next one takes text or a choice, and no model answers it.
func TestResolve_ASharedYesOrNoAnswersNoValueQuestion(t *testing.T) {
	for _, c := range []struct {
		label, kind string
		opts        []applyform.Option
	}{
		{"What are your monthly salary expectations?", "text", nil},
		{"Are you based in the location of this role?", "select", yesNo()},
		{"What is your notice period?", "text", nil},
		{"Are you comfortable with the salary range for this role?", "select", yesNo()},
		{"Are you okay with the hourly rate for this position?", "select", yesNo()},
		{"Do your compensation requirements fall within our range?", "select", yesNo()},
	} {
		f := MergedField{ID: "q", Label: c.label, Kind: c.kind, Required: true, Options: c.opts}
		topic, _ := answertopic.Of(c.label)
		if plan := Resolve([]MergedField{f}, map[string]string{bankAnswerKeyPrefix + topic: "No"}, false, Facts{JobID: 7}); len(plan.Fields) != 0 {
			t.Errorf("%q: plan = %+v, want the shared no left unused", c.label, plan)
		}
		if _, banked := bankedChoice(f, map[string]string{bankAnswerKeyPrefix + topic: "No"}); banked {
			t.Errorf("%q: the shared no would be mapped onto an option at submission", c.label)
		}
		if c.opts != nil && draftable(f) {
			t.Errorf("%q: draftable, want the candidate asked", c.label)
		}
		plan := Resolve([]MergedField{f}, map[string]string{postingAnswerKey(t, 7, c.label): "No"}, false, Facts{JobID: 7})
		if len(plan.Fields) != 1 {
			t.Errorf("%q: plan = %+v, want this posting's no", c.label, plan)
		}
	}
}

// A question that names a start date may still be answered from the profile: only a shared answer
// is dropped, never a fact.
func TestResolve_AProfileYesSurvivesTheSharedYesOrNoRule(t *testing.T) {
	f := MergedField{ID: "q", Label: "Will you be at least 18 years of age by your start date?", Kind: "select",
		Required: true, Options: yesNo()}
	plan := Resolve([]MergedField{f}, map[string]string{"age_18_or_older": "yes"}, false, Facts{JobID: 7})
	if len(plan.Fields) != 1 {
		t.Errorf("plan = %+v, want the profile's yes", plan)
	}
}

// Storage trims an answer, so routing reads it trimmed too.
func TestYesNoForOnePosting_ReadsTheAnswerAsItIsStored(t *testing.T) {
	for _, answer := range []string{"No\n", "\tyes. "} {
		if !YesNoForOnePosting("What is your notice period?", answer) {
			t.Errorf("YesNoForOnePosting(%q) = false, want a yes or no", answer)
		}
	}
}

// A figure given for this posting is read before the profile's, and held to the checks a shared one
// passes, such as the pay period.
func TestResolve_AFigureForThisPostingIsHeldToTheSharedChecks(t *testing.T) {
	salary := MergedField{ID: "q", Label: "What is your expected monthly salary?", Kind: "text", Required: true}
	yearly := map[string]string{postingAnswerKey(t, 7, salary.Label): "120000 USD/year"}
	if plan := Resolve([]MergedField{salary}, yearly, false, Facts{JobID: 7}); len(plan.Fields) != 0 {
		t.Errorf("plan = %+v, want the yearly figure left unused for a monthly question", plan)
	}
	manatal := MergedField{ID: "expected_salary", Label: "Expected salary", Kind: "number", Required: true}
	for figure, want := range map[string]int{"120000": 0, "120000 USD/year": 1} {
		answers := map[string]string{postingAnswerKey(t, 7, manatal.Label): figure}
		if plan := Resolve([]MergedField{manatal}, answers, false, Facts{JobID: 7}); len(plan.Fields) != want {
			t.Errorf("%q: plan = %+v, want %d filled", figure, plan, want)
		}
	}
	// A field only its id names as pay is checked as one too.
	byID := MergedField{ID: "desired_salary", Label: "Expected annual pay for this role", Kind: "number", Required: true}
	for figure, want := range map[string]int{"5000 USD/month": 0, "60000 USD/year": 1} {
		answers := map[string]string{postingAnswerKey(t, 7, byID.Label): figure}
		if plan := Resolve([]MergedField{byID}, answers, false, Facts{JobID: 7}); len(plan.Fields) != want {
			t.Errorf("%q: plan = %+v, want %d filled", figure, plan, want)
		}
	}
	notice := MergedField{ID: "notice_period", Label: "What is your notice period?", Kind: "text", Required: true}
	answers := map[string]string{"notice_period": "60 days", postingAnswerKey(t, 7, notice.Label): "30 days"}
	plan := Resolve([]MergedField{notice}, answers, false, Facts{JobID: 7})
	if len(plan.Fields) != 1 || plan.Fields[0].Value != "30 days" {
		t.Errorf("plan = %+v, want this posting's 30 days over the profile's 60", plan)
	}
}
