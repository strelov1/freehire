package atsapply

import (
	"strings"

	"github.com/strelov1/freehire/internal/dict/answertopic"
	"github.com/strelov1/freehire/internal/ingest/applyform"
)

// postingAnswer is what the candidate said to this question for this very posting
// (answerbank.SaveForPosting), asked only of the questions the bank may not recall everywhere. It
// goes before the stored facts, being about this form, and takes an offered choice only verbatim.
// stated reports that they answered at all: a pick the form no longer offers leaves the question
// open, rather than letting the facts say something else in their name.
func postingAnswer(f MergedField, answers map[string]string, facts Facts) (resolved ResolvedField, stated, ok bool) {
	question := questionText(f)
	if answertopic.Recallable(question) {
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

// choices are what f takes: the form's own options, or yes and no for a boolean control, whose
// schema lists none and would otherwise read as free text (applyform.TypeBoolean).
func choices(f MergedField) []applyform.Option {
	if f.Kind == "checkbox_group" && len(f.Options) == 0 {
		return []applyform.Option{{Label: "Yes", Value: "Yes"}, {Label: "No", Value: "No"}}
	}
	return f.Options
}

// optionsToPick lists the choices for a question only the candidate's own pick can answer.
func optionsToPick(f MergedField) []string {
	if answertopic.Recallable(questionText(f)) {
		return nil
	}
	var labels []string
	for _, opt := range choices(f) {
		labels = append(labels, strings.TrimSpace(opt.Label))
	}
	return labels
}
