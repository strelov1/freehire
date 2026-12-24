package sources

import (
	"strconv"
	"strings"
)

// pandapeLatamCurrencies is the currency a Latin-American tenant's country pays in and the
// symbol its cards write it with ("S/ 1,230", "1.000.000 $"). The JobPosting says BRL for
// every one of them, so the currency is taken from the country, and only when the card's
// salary carries that country's own symbol, so a posting paying in dollars is never recorded
// in pesos.
//
// monthlyMedian is the median monthly salary_min of that country's open postings, what
// pandapeLatamSalaryPlausible measures a monthly salary against. Re-measure it when it drifts.
var pandapeLatamCurrencies = map[string]struct {
	code, symbol  string
	monthlyMedian int
}{
	"ar": {"ARS", "$", 680_000},
	"cl": {"CLP", "$", 657_553},
	"co": {"COP", "$", 1_800_000},
	"mx": {"MXN", "$", 11_000},
	"pe": {"PEN", "S/", 1_230},
	"uy": {"UYU", "$", 30_000},
}

// pandapeLatamSalaryPlausible reports whether a salary range the employer typed into the
// career site's form is a figure at all. The form is free: the page writes back whatever was
// typed, with the portal's one symbol and "(Mensual bruto)", and states no other currency
// anywhere — so a value that cannot be a wage in that currency is dropped, never re-read as
// dollars or as an hourly rate, which would be a guess.
//
// Two things mark a range as not a figure:
//
//   - a bound that is one digit repeated five or more times (11111, 222222, 1111111): the
//     filler the form's required field gets. A run of nines is not filler (Chile's
//     "999.999 $ a 1.000.000 $" is "up to a million"), and neither are four digits, since 2222
//     is a believable sol or peso figure.
//   - a monthly bound under a twentieth of its country's median. Genuine low ends (part-time
//     and half-wage postings) sit between a half and a sixth of the median, so a twentieth
//     leaves a wide margin. Peso inflation only lowers the floor relative to real pay, so a
//     stale median admits more rather than refusing a real wage.
//
// No period but the month has been observed, so no other period has a floor; a country with
// no measured median is never vouched for.
func pandapeLatamSalaryPlausible(country, period string, lo, hi int) bool {
	cur, ok := pandapeLatamCurrencies[country]
	if !ok || pandapeFillerDigits(lo) || pandapeFillerDigits(hi) {
		return false
	}
	return period != "month" || lo*20 >= cur.monthlyMedian
}

// pandapeFillerDigits reports a number written as one digit, 1 to 8, repeated five or more
// times.
func pandapeFillerDigits(n int) bool {
	s := strconv.Itoa(n)
	return len(s) >= 5 && s[0] != '9' && strings.Count(s, s[:1]) == len(s)
}

func pandapeLatamCurrency(country, cardSalary string) string {
	cur, ok := pandapeLatamCurrencies[country]
	if !ok || !strings.Contains(cardSalary, cur.symbol) {
		return ""
	}
	for _, foreign := range []string{"US$", "USD", "U$S"} {
		if strings.Contains(cardSalary, foreign) {
			return ""
		}
	}
	return cur.code
}
