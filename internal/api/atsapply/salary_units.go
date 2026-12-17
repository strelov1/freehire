package atsapply

import (
	"fmt"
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
