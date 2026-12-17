package atsapply

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/strelov1/freehire/internal/dict/location"
	"github.com/strelov1/freehire/internal/ingest/applyform"
)

// taskValue is the value buildTask hands the agent for one resolved field, after the format
// fixes for answers a real form refused on format alone: a phone the page marked invalid for
// want of a country code, a salary figure a number input rejected for carrying its currency,
// a multi-city profile string no location autocomplete offers, a profile link a URL input
// refused for want of its scheme.
//
// A Manatal salary is the exception that adds rather than strips: its figure goes with the
// currency and pay period the stated value already names, for the selects beside it
// (salary_units.go).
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
	case applyform.ManatalSalaryFields[f.ID]:
		return manatalSalaryTaskValue(resolved.Value)
	case isNumberField(f):
		return salaryTaskValue(resolved.Value)
	case isLocationField(f):
		return firstLocation(resolved.Value)
	case isLinkField(f):
		return absoluteURL(resolved.Value)
	}
	return resolved.Value
}

// linkFacts are the profile facts that are web addresses.
var linkFacts = map[string]bool{"linkedin": true, "github": true, "portfolio": true}

// isLinkField reports whether a field asks for one of the profile's links, by its id or its
// label: the same two routes that answer it. A choice asks ABOUT a link ("Do you have a
// portfolio?"), and its value is an option's, never an address.
func isLinkField(f MergedField) bool {
	if len(f.Options) > 0 {
		return false
	}
	if linkFacts[answerKeyFor[f.ID]] {
		return true
	}
	key, ok := matchLabelAnswerKey(f.Label)
	return ok && linkFacts[key]
}

// absoluteURL gives a bare web address the scheme a URL input demands: "linkedin.com/in/ada"
// becomes "https://linkedin.com/in/ada", the same page. Ashby's LinkedIn and GitHub inputs
// refuse the bare form ("Please enter a URL."), and a third of its forms require one of the
// two. Anything else is kept as typed: a value that has a scheme, carries a space, or whose
// host is not a domain name ("ada", a handle). Making a link out of a handle would be a guess
// at the address, not a format fix.
func absoluteURL(value string) string {
	v := strings.TrimSpace(value)
	if v == "" || strings.Contains(v, "://") || strings.ContainsFunc(v, unicode.IsSpace) {
		return value
	}
	host := v
	if end := strings.IndexAny(v, "/?#"); end >= 0 {
		host = v[:end]
	}
	if !isDomainName(host) {
		return value
	}
	return "https://" + v
}

// isDomainName reports whether host is a dotted DNS name with an alphabetic top-level label:
// "linkedin.com", "www.ada.dev". A host with a port or a user part ("ada@ada.dev") is not.
func isDomainName(host string) bool {
	labels := strings.Split(strings.ToLower(host), ".")
	if len(labels) < 2 {
		return false
	}
	for _, label := range labels {
		if label == "" || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") ||
			strings.Trim(label, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" {
			return false
		}
	}
	tld := labels[len(labels)-1]
	return len(tld) >= 2 && strings.Trim(tld, "abcdefghijklmnopqrstuvwxyz") == ""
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

// normalizePhoneE164 writes phone as +<calling code><national number>. The ONLY domestic shape
// it rewrites is one that opens with the profile country's trunk digit and continues with a
// valid national mobile length ("0508429279" under Saudi Arabia): the trunk digit is the one
// piece of evidence, in the number itself, that it belongs to that country.
//
// A number that already has a national length and no trunk digit is kept as typed, wherever the
// candidate lives. Where a person lives is not evidence of where their number is from: a
// relocated candidate keeps a home-country number, and "89161234567" (a Russian mobile typed
// with its trunk 8) under "Berlin, Germany" would become a valid-looking German number that is
// nobody's. A country with no trunk digit (the US) therefore never has a domestic shape it can
// prove, and leaves its numbers alone. A value carrying its own +country code is the
// candidate's own statement and is kept.
//
// shortcut: the remainder's length is checked, not a mobile prefix; libphonenumber holds those
// as per-country leading-digit patterns. Upgrade if a wrong-prefix number is ever sent.
func normalizePhoneE164(phone, profileLocation string) string {
	phone = strings.TrimSpace(phone)
	if phone == "" {
		return ""
	}
	// An extension is part of the number as typed and not this function's to rewrite:
	// "+1 415 555 0100 ext. 22" would otherwise have 22 welded onto the number.
	if hasPhoneExtension(phone) {
		return phone
	}
	// A value carrying its own +country code is the candidate's own statement, kept as typed
	// (separators removed), whichever country the profile names.
	if rest, ok := strings.CutPrefix(phone, "+"); ok {
		if digits := onlyDigits(rest); digits != "" {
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
	if !ok || country.trunk == "" || !strings.HasPrefix(digits, country.trunk) {
		return phone
	}
	national := digits[len(country.trunk):]
	if !hasLength(national, country.national) {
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
// into a number. A decimal dot or a decimal comma is never a separator: whether "30.000" is
// 30k or 30 cannot be known, and "25000,50" is not 2500050. Commas go only when they are
// validated thousands groups ("30,000").
func salaryNumber(value string) string {
	value = strings.TrimSpace(value)
	figure, tail := splitFigure(value)
	if figure == "" || strings.Contains(figure, ".") {
		return value
	}
	if strings.Contains(figure, ",") && !thousandsGrouped(strings.Split(figure, " ")[0]) {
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
// ("GBP/year", "USD per year", "USD"), with at least one of them. Anything else — "max",
// "%", "bonus" — is a qualifier the candidate wrote and leaves the value alone.
func currencyOrPeriod(s string) bool {
	if strings.ContainsAny(s, "0123456789%") {
		return false
	}
	toks := strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) })
	if len(toks) == 0 {
		return false
	}
	for _, tok := range toks {
		lower := strings.ToLower(tok)
		_, isPeriod := payPeriodWords[lower]
		if !isPeriod && lower != "per" && !knownCurrencies[strings.ToUpper(tok)] {
			return false
		}
	}
	return true
}

// hasPhoneExtension reports whether a phone carries an extension marker, so the number is left
// as typed: the extension is part of how the candidate wrote it.
func hasPhoneExtension(phone string) bool {
	lower := strings.ToLower(phone)
	return strings.Contains(lower, "ext") || strings.Contains(lower, " x")
}

// thousandsGrouped reports whether every comma in figure separates groups of three digits, the
// one comma layout that can be removed without changing the figure. A comma followed by two
// digits is a decimal comma ("25000,50"), not a group: removing it would multiply the figure.
func thousandsGrouped(figure string) bool {
	groups := strings.Split(figure, ",")
	if len(groups) < 2 {
		return false
	}
	for i, group := range groups {
		if i > 0 && len(group) != 3 {
			return false
		}
		if strings.Trim(group, "0123456789") != "" {
			return false
		}
	}
	return true
}

// knownCurrencies are the codes a salary figure may carry. A closed list on purpose: "max"
// has the shape of a code and is a qualifier the candidate wrote, not a unit.
var knownCurrencies = map[string]bool{
	"USD": true, "EUR": true, "GBP": true, "CAD": true, "AUD": true, "NZD": true,
	"CHF": true, "JPY": true, "CNY": true, "INR": true, "BRL": true, "MXN": true,
	"ZAR": true, "SEK": true, "NOK": true, "DKK": true, "PLN": true, "CZK": true,
	"HUF": true, "TRY": true, "ILS": true, "AED": true, "SAR": true, "EGP": true,
	"PKR": true, "BDT": true, "NGN": true, "KES": true, "UAH": true, "RUB": true,
	"SGD": true, "HKD": true, "KRW": true, "TWD": true, "VND": true, "THB": true,
	"IDR": true, "PHP": true, "MYR": true, "RON": true, "BGN": true, "HRK": true,
}

// statedCurrencies returns every known currency code text names, once each, in order.
func statedCurrencies(text string) []string {
	var codes []string
	for _, tok := range strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) }) {
		if code := strings.ToUpper(tok); knownCurrencies[code] && !slices.Contains(codes, code) {
			codes = append(codes, code)
		}
	}
	return codes
}

// salaryTaskValue is what a number input is handed: the bare figure, plus the currency the
// candidate stated it in when there is one. A number input cannot carry a currency, so
// dropping one silently would let "60000 USD" fill a field the form pays in GBP with no one
// the wiser. The agent reads the form and parks if its currency differs from the stated one;
// this package cannot see the label's currency and must not guess at it.
func salaryTaskValue(value string) string {
	figure := salaryNumber(value)
	if figure == value {
		return value
	}
	if codes := statedCurrencies(value); len(codes) > 0 {
		return fmt.Sprintf("%s — the candidate stated this figure in %s: if the form's field is in a different currency, park rather than convert", figure, codes[0])
	}
	return figure
}
