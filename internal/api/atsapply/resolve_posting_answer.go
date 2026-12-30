package atsapply

import (
	"slices"
	"strings"

	"github.com/strelov1/freehire/internal/dict/answertopic"
	"github.com/strelov1/freehire/internal/ingest/applyform"
)

// AnsweredPerPosting reports whether the candidate's answer to question holds for one posting's form
// only; offersChoices says the form takes one of its own options. A right-to-work answer depends on
// the job's country, a required standard question (isStandardLabel) parks before the bank is read,
// and a choice about pay or place asks whether theirs fits this posting (asksToFit): a plain save of
// any of them would reach no form, or the wrong one.
func AnsweredPerPosting(question string, offersChoices bool) bool {
	return !answertopic.Recallable(question) || isStandardLabel(question) || offersChoices && asksToFit(question)
}

// asksToFit reports a question the profile's pay or city answers where it takes free text. As a
// choice it asks whether theirs fits this posting ("do your salary expectations fit our range",
// "are you based where this role is"), so one posting's "Yes" says nothing about the next one's.
func asksToFit(question string) bool {
	key, _ := matchLabelAnswerKey(question)
	return key == "desired_salary" || key == "location"
}

// postingAnswer is what the candidate said to this question for this very posting
// (answerbank.SaveForPosting), asked only of the questions answered per posting. It goes before the
// stored facts, being about this form, and takes an offered choice only verbatim. stated reports
// that they answered at all: a pick the form no longer offers leaves the question open, rather than
// letting the facts say something else in their name.
func postingAnswer(f MergedField, answers map[string]string, facts Facts) (resolved ResolvedField, stated, ok bool) {
	question := questionText(f)
	if !AnsweredPerPosting(question, len(choices(f)) > 0) {
		return ResolvedField{}, false, false
	}
	topic, keyed := answertopic.ForPosting(facts.JobID, question)
	if !keyed {
		return ResolvedField{}, false, false
	}
	text, stated := firstStated(answers, []string{bankAnswerKeyPrefix + topic})
	if !stated {
		return ResolvedField{}, false, false
	}
	f.Options = choices(f)
	value, ok := matchOption(f, text)
	if !ok {
		return ResolvedField{}, true, false
	}
	return ResolvedField{ID: f.ID, Kind: f.Kind, Multi: f.Multi, Value: value}, true, true
}

// tickMarks are what a checkbox submits when the form gives it nothing to say.
var tickMarks = []string{"1", "on", "true"}

// choices are what f takes: the form's own options, or yes and no for a boolean control, whose
// schema lists none and would otherwise read as free text (applyform.TypeBoolean). A lone box
// labelled with its own tick mark (Teamtailor, a DOM scan) is the yes that ticks it.
func choices(f MergedField) []applyform.Option {
	if f.Kind != "checkbox_group" {
		return f.Options
	}
	if len(f.Options) == 0 {
		return []applyform.Option{{Label: "Yes", Value: "Yes"}, {Label: "No", Value: "No"}}
	}
	if only := f.Options[0]; len(f.Options) == 1 && only.Label == only.Value && slices.Contains(tickMarks, only.Value) {
		return []applyform.Option{{Label: "Yes", Value: only.Value}}
	}
	return f.Options
}

// optionsToPick lists the choices a question takes, so it can be put to the candidate in the form's
// own words: free text is no answer to a choice.
func optionsToPick(f MergedField) []string {
	var labels []string
	for _, opt := range choices(f) {
		labels = append(labels, strings.TrimSpace(opt.Label))
	}
	return labels
}
