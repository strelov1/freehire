package atsapply

import (
	"slices"
	"strings"

	"github.com/strelov1/freehire/internal/dict/answertopic"
	"github.com/strelov1/freehire/internal/ingest/applyform"
	"github.com/strelov1/freehire/internal/platform/regexp"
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

// payWords name the money a question asks about.
var payWords = regexp.MustCompile(`(?i)\b(?:salary|compensation|pay|rate|remuneration|wage|range|budget)\b`)

// postingWording points at the posting itself ("this role", "our range").
var postingWording = regexp.MustCompile(`(?i)\b(?:(?:this|the) (?:role|position|job|posting|opening|vacancy)|this location|` +
	`our (?:range|budget|band|salary|location|office)|the (?:location|range|salary range|budget) (?:of|for))\b`)

// yesNoIsAboutOnePosting reports a question whose bare yes or no must not answer another: one
// keyed with every question asking the same figure or date, whose next asker wants the value
// ("Do your expectations fit our range?" shares its key with "What are your expectations?"), and
// one about pay or place that points at its own posting. "Are you based in London?" is neither.
func yesNoIsAboutOnePosting(question string) bool {
	switch topic, _ := answertopic.Of(question); topic {
	case "salary_expectation", "notice_period", "start_date":
		return true
	}
	return (asksToFit(question) || payWords.MatchString(question)) && postingWording.MatchString(question)
}

func bareYesNo(answer string) bool {
	switch strings.ToLower(strings.Trim(strings.TrimSpace(answer), " .!")) {
	case "yes", "no":
		return true
	}
	return false
}

// YesNoForOnePosting reports a yes or no that answers this posting's question and no other.
func YesNoForOnePosting(question, answer string) bool {
	return bareYesNo(answer) && yesNoIsAboutOnePosting(question)
}

// ValueIsShared reports a value given to a question whose yes or no alone is one posting's: unlike
// the yes or no, it is every other form's too.
func ValueIsShared(question, answer string) bool {
	return !bareYesNo(answer) && yesNoIsAboutOnePosting(question)
}

// withoutAnotherPostingsYesNo drops a shared yes or no from the keys of such a question: it was
// given about some other posting. A profile fact stays, whatever it says.
func withoutAnotherPostingsYesNo(f MergedField, answers map[string]string, keys []string) []string {
	if !yesNoIsAboutOnePosting(questionText(f)) {
		return keys
	}
	return slices.DeleteFunc(slices.Clone(keys), func(key string) bool {
		return strings.HasPrefix(key, bankAnswerKeyPrefix) && bareYesNo(answers[key])
	})
}

// postingAnswer is what the candidate said to this question for this very posting
// (answerbank.SaveForPosting), asked only of the questions answered per posting, a consent box the
// page draws among them, and those of yesNoIsAboutOnePosting, where a value given here is held to
// the salary checks a shared one passes. It goes before the stored facts, being about this form, and
// takes an offered choice only verbatim. stated reports that they answered at all: a pick the form
// no longer offers, or a consent box they refused, leaves the question open, rather than letting the
// facts or the standing consent say something else in their name.
func postingAnswer(f MergedField, answers map[string]string, facts Facts) (resolved ResolvedField, stated, ok bool) {
	question := questionText(f)
	consent := isPageConsentBox(f)
	perPosting := consent || AnsweredPerPosting(question, len(choices(f)) > 0)
	if !perPosting && !yesNoIsAboutOnePosting(question) {
		return ResolvedField{}, false, false
	}
	topic, keyed := answertopic.ForPosting(facts.JobID, question)
	if !keyed {
		return ResolvedField{}, false, false
	}
	key := bankAnswerKeyPrefix + topic
	text, stated := firstStated(answers, []string{key})
	if !stated || !perPosting && !bareYesNo(text) && !passesSalaryChecks(f, answers, key, text) {
		return ResolvedField{}, false, false
	}
	// A box with no options of its own is ticked or left: anything but a yes leaves it, and the
	// form refuses that. A box with options takes whichever they picked, in any language.
	if consent && len(f.Options) == 0 && !isAffirmative(text) {
		return ResolvedField{}, true, false
	}
	f.Options = choices(f)
	value, ok := matchOption(f, text)
	if !ok {
		return ResolvedField{}, true, false
	}
	return ResolvedField{ID: f.ID, Kind: f.Kind, Multi: f.Multi, Value: value}, true, true
}

// passesSalaryChecks reports whether the value under key may answer f: it names no other pay period
// than the question does, and states the units the form requires.
func passesSalaryChecks(f MergedField, answers map[string]string, key, value string) bool {
	_, units := salaryUnitsStated(f, value)
	// The field's own keys say whether it asks for pay, as they do on the shared path.
	return units && slices.Contains(withoutOtherPayPeriods(f, answers, append(answerKeysFor(f), key)), key)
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
