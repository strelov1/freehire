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
