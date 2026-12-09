package atsapply

import (
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/strelov1/freehire/internal/dict/location"
)

// taskValue is the value buildTask hands the agent for one resolved field, after the format
// fixes for answers a real form refused on format alone: a phone the page marked invalid for
// want of a country code, a salary figure a number input rejected for carrying its currency,
// a multi-city profile string no location autocomplete offers.
//
// It changes a value's FORMAT only, never what it says. The country a phone prefix comes from
// is the profile's own stated location, and from nowhere else: a location naming no known
// country leaves the phone exactly as the candidate typed it. A city is dropped only when the
// profile names another before it. None of this reaches Resolve's output, so the preview and
// the option matching keep the value the candidate stated.
func taskValue(f MergedField, resolved ResolvedField, answers map[string]string) string {
	switch {
	case isPhoneField(f):
		return normalizePhoneE164(resolved.Value, answers["location"])
	case isNumberField(f):
		return salaryNumber(resolved.Value)
	case isLocationField(f):
		return firstLocation(resolved.Value)
	}
	return resolved.Value
}

// phoneFieldIDs are the control ids a phone is typed into; by id and not by label, since a
// label is free text the employer controls.
var phoneFieldIDs = map[string]bool{
	"phone": true, "phone_number": true, "mobile_number": true, "mobile": true, "candidate-phone": true,
}

func isPhoneField(f MergedField) bool {
	return phoneFieldIDs[strings.ToLower(strings.TrimSpace(f.ID))]
}

// locationFieldIDs are the control ids a place is typed into.
var locationFieldIDs = map[string]bool{
	"location": true, "candidate-location": true, "address": true,
}

func isLocationField(f MergedField) bool {
	return locationFieldIDs[strings.ToLower(strings.TrimSpace(f.ID))]
}

func isNumberField(f MergedField) bool {
	return f.Kind == "number"
}

// normalizePhoneE164 writes phone as +<calling code><national number>, taking the country from
// the FIRST place the profile names. The trunk digit is dropped only when what remains is one
// of that country's mobile national lengths — the rule that tells a domestic number from one
// already written without its trunk (Saudi mobiles are 9 digits and carry a trunk 0, so a
// 10-digit "05..." is trunk+9; the same shape under Egypt is 11). A number of no length the
// country writes is not guessed at: the typed value is kept.
func normalizePhoneE164(phone, profileLocation string) string {
	phone = strings.TrimSpace(phone)
	if phone == "" {
		return ""
	}
	// A value carrying its own +country code is the candidate's own statement, kept as typed
	// (separators removed), whichever country the profile names.
	if rest, ok := strings.CutPrefix(phone, "+"); ok {
		digits := onlyDigits(rest)
		if digits != "" {
			return "+" + digits
		}
		return phone
	}
	// Letters or an extension are not a number this can rewrite: kept verbatim.
	if strings.ContainsFunc(phone, unicode.IsLetter) {
		return phone
	}
	digits := onlyDigits(phone)
	if digits == "" {
		return phone
	}
	country, ok := phoneCountryFor(profileLocation)
	if !ok {
		return phone
	}
	national := digits
	switch {
	case country.trunk != "" && strings.HasPrefix(national, country.trunk) && hasLength(national[len(country.trunk):], country.national):
		national = national[len(country.trunk):]
	case hasLength(national, country.national) && (country.trunk == "" || !strings.HasPrefix(national, country.trunk)):
		// Already a national number: a national number never opens with the trunk digit, and a
		// country with no trunk digit has nothing to confuse it with.
	default:
		return phone
	}
	return "+" + strconv.Itoa(country.callingCode) + national
}

// phoneCountryFor resolves the country the profile's first-named place is in.
func phoneCountryFor(profileLocation string) (phoneCountrySpec, bool) {
	first := firstLocation(profileLocation)
	if first == "" {
		return phoneCountrySpec{}, false
	}
	geo := location.Parse(first)
	if len(geo.Countries) == 0 {
		return phoneCountrySpec{}, false
	}
	spec, ok := phoneCountry[geo.Countries[0]]
	return spec, ok
}

func onlyDigits(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
}

func hasLength(s string, lengths []int) bool {
	return slices.Contains(lengths, len(s))
}

// firstLocation takes the first place a profile location names, so a multi-city string is
// never typed into one field. "Riyadh, Saudi Arabia / Cairo, Egypt" gives "Riyadh, Saudi
// Arabia".
func firstLocation(profileLocation string) string {
	first, _, _ := strings.Cut(profileLocation, " / ")
	return strings.TrimSpace(first)
}

// salaryNumber strips a salary figure to the bare number a number input takes. It rewrites
// only a value that IS a figure followed by at most a currency and a pay period — "25000
// GBP/year" is 25000 — and leaves any other text alone: a free-text answer is never turned
// into a number. A decimal dot is never a separator: whether "30.000" is 30k or 30 cannot be
// known here, so a figure with one is left alone rather than guessed.
func salaryNumber(value string) string {
	value = strings.TrimSpace(value)
	figure, tail := splitFigure(value)
	if figure == "" {
		return value
	}
	if tail != "" && !currencyOrPeriod(tail) {
		return value
	}
	n := strings.ReplaceAll(figure, ",", "")
	n = strings.Join(strings.Fields(n), "")
	if strings.Trim(n, "0123456789") != "" {
		return value
	}
	return n
}

// splitFigure splits a value into its leading figure ("30,000" / "25000") and the rest.
func splitFigure(value string) (figure, tail string) {
	i := 0
	for i < len(value) && (isDigitByte(value[i]) || value[i] == ',' || value[i] == '.') {
		i++
	}
	figure = strings.TrimRight(value[:i], " ,.")
	if figure == "" {
		return "", value
	}
	return figure, strings.TrimSpace(value[i:])
}

func isDigitByte(b byte) bool {
	return b >= '0' && b <= '9'
}

// currencyOrPeriod reports whether s is currency codes and pay-period words only
// ("GBP/year", "USD per year", "USD").
func currencyOrPeriod(s string) bool {
	// A range or a second figure is not one figure's unit.
	if strings.ContainsAny(s, "0123456789") {
		return false
	}
	for _, tok := range strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) }) {
		lower := strings.ToLower(tok)
		if _, isPeriod := payPeriodWords[lower]; !isPeriod && lower != "per" && !isCurrencyCode(strings.ToUpper(tok)) {
			return false
		}
	}
	return s != ""
}

// isCurrencyCode reports whether tok is an ISO-4217-style code, what formatDesiredSalary
// (screeninganswers/display.go) writes after a figure.
func isCurrencyCode(tok string) bool {
	if len(tok) != 3 {
		return false
	}
	for _, r := range tok {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return true
}
