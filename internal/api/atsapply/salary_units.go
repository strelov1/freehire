package atsapply

import (
	"fmt"
	"slices"
	"strings"

	"github.com/strelov1/freehire/internal/ingest/applyform"
)

// A Manatal salary field is three controls: the figure, and beside it a currency select and a
// pay-period select that start on the platform's first currency and on Hourly
// (applyform.ManatalSalaryFields). The figure alone would be read in those — a yearly 120000
// as 120000 an hour in whichever currency the list opens with — so the field resolves only
// from a stated salary naming one currency and one pay period, the agent is told to set both,
// and the model never drafts it (draftable).

// salaryUnitsStated reports whether value can answer f: always for any field but a Manatal
// salary, and for one only when value names one currency and one pay period. The reason is
// what the candidate reads beside the parked question.
func salaryUnitsStated(f MergedField, value string) (reason string, ok bool) {
	if !applyform.ManatalSalaryFields[f.ID] {
		return "", true
	}
	if _, _, ok := salaryUnits(value); !ok {
		return fmt.Sprintf("this form takes the salary's currency and pay period as well, and %q does not name one of each (e.g. 120000 USD/year)", value), false
	}
	// The figure goes into a number input, so it must come apart from its units: a range or
	// "100k" cannot be typed there.
	if salaryNumber(value) == strings.TrimSpace(value) {
		return fmt.Sprintf("this form takes the salary as one figure, and %q is not one (e.g. 120000 USD/year)", value), false
	}
	return "", true
}

// withSalaryUnits drops, for a Manatal salary, every key whose answer salaryUnitsStated
// refuses, so a complete "120000 USD/year" in the bank still answers when the profile holds a
// bare 120000 ahead of it. When no answer has both units the keys stay, and the first stated
// one parks with the reason the candidate reads.
func withSalaryUnits(f MergedField, answers map[string]string, keys []string) []string {
	if !applyform.ManatalSalaryFields[f.ID] {
		return keys
	}
	complete := slices.DeleteFunc(slices.Clone(keys), func(key string) bool {
		_, ok := salaryUnitsStated(f, strings.TrimSpace(answers[key]))
		return !ok
	})
	if len(complete) == 0 {
		return keys
	}
	return complete
}

// SalaryFigureRefusal says why the form would not read answer as the pay the question (id, label)
// asks for, and is empty when it would. It makes Resolve's own checks, so a figure Resolve drops
// is not reported as saved.
func SalaryFigureRefusal(id, label, answer string) string {
	// A question of one posting's own is sent what was said for it, unchecked (postingAnswer).
	if AnsweredPerPosting(label, false) {
		return ""
	}
	f := MergedField{ID: id, Label: label}
	// A preview words a field with no label by its id, and Resolve reads no pay period from an id.
	if label == id {
		f.Label = ""
	}
	if reason, ok := salaryUnitsStated(f, answer); !ok {
		return reason
	}
	const key = "answer"
	if !passesSalaryChecks(f, map[string]string{key: answer}, key, answer) {
		// The first period named is the pay's: "annual salary for a 40-hour week".
		return fmt.Sprintf("this question asks for pay per %s, and %q is not", payPeriods(f.Label)[0], answer)
	}
	return ""
}

// salaryUnits returns the currency and the pay period a stated salary names, when it names
// exactly one of each: "120000 USD/year" is USD and year.
func salaryUnits(value string) (currency, period string, ok bool) {
	currencies, periods := statedCurrencies(value), payPeriods(value)
	if len(currencies) != 1 || len(periods) != 1 {
		return "", "", false
	}
	return currencies[0], periods[0], true
}

// manatalSalaryTaskValue tells the agent a Manatal salary field's three controls: the bare
// figure, and the currency and pay period to pick in the selects beside it, by the labels the
// page shows for the period.
func manatalSalaryTaskValue(value string) string {
	currency, period, ok := salaryUnits(value)
	if !ok {
		// Resolve parks such a field, so no resolved plan reaches here without both.
		return value
	}
	return fmt.Sprintf("%s — and in the two selects beside this figure, which belong to this same field, choose the currency whose code is %s and the pay period %q; if either select does not offer that, park", salaryNumber(value), currency, applyform.ManatalPayPeriods[period])
}
