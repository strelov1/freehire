package atsapply

import (
	"slices"
	"strconv"
	"strings"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	"github.com/strelov1/freehire/internal/dict/answertopic"
	"github.com/strelov1/freehire/internal/dict/location"
)

// pickerCountryNames are the two names the picker spells differently from CLDR's English,
// read off a live list.
var pickerCountryNames = map[string]string{"mk": "North Macedonia", "mo": "Macao SAR China"}

// namedPhoneCountry is the country the candidate named when asked for the phone's calling
// code, or "".
func namedPhoneCountry(answers map[string]string) string {
	topic, _ := answertopic.Of(phoneCountryLabel)
	return strings.TrimSpace(answers[bankAnswerKeyPrefix+topic])
}

// phonePlace is where the phone number is from as far as the candidate has said: the country
// they named for it, else where they live. The number and the picker beside it are both read
// through it, so they never name two countries.
func phonePlace(answers map[string]string) string {
	if named := namedPhoneCountry(answers); named != "" {
		return named
	}
	return answers["location"]
}

// resolvePhoneCountry answers the country picker beside Greenhouse's phone field, which sets
// the number's dialling code, from the code the number is sent under (normalizePhoneE164 over
// phonePlace), told apart by the place where countries share one. A number no rule gives a
// code is left to their banked answer, or to them. A country they named that the number's
// code rules out parks, so it is never picked beside that number.
func resolvePhoneCountry(f MergedField, answers map[string]string) (resolved ResolvedField, park string, ok bool) {
	if f.Section != sectionPhoneCountry {
		return ResolvedField{}, "", false
	}
	place := phonePlace(answers)
	// The number is whatever answers the phone field beside the picker, the bank included.
	phone, _ := firstStated(answers, answerKeysFor(MergedField{ID: "phone", Label: "Phone"}))
	dialled, ok := strings.CutPrefix(normalizePhoneE164(phone, place), "+")
	if !ok {
		return ResolvedField{}, "", false
	}
	stated := location.Parse(firstLocation(place)).Countries
	code := countryOfDialCode(dialled, stated)
	region, err := language.ParseRegion(code)
	if err != nil {
		if namedPhoneCountry(answers) != "" && ruledOut(dialled, stated) {
			return ResolvedField{}, "the phone number's dialling code is not that of the country named for it", false
		}
		return ResolvedField{}, "", false
	}
	name, ok := pickerCountryNames[code]
	if !ok {
		name = display.English.Regions().Name(region)
	}
	return ResolvedField{ID: f.ID, Kind: f.Kind, Value: name}, "", true
}

// ruledOut reports whether one of the stated countries is dialled with a code the number does
// not open with.
func ruledOut(digits string, stated []string) bool {
	return slices.ContainsFunc(stated, func(iso string) bool {
		spec, known := phoneCountry[iso]
		return known && !strings.HasPrefix(digits, strconv.Itoa(spec.callingCode))
	})
}

// countryOfDialCode is the country of an international number's calling code, or "" when
// several share it and the location names none of them.
func countryOfDialCode(digits string, stated []string) string {
	var sharing []string
	for iso, spec := range phoneCountry {
		// Calling codes are prefix-free, so only one can open the number.
		if strings.HasPrefix(digits, strconv.Itoa(spec.callingCode)) {
			sharing = append(sharing, iso)
		}
	}
	if len(sharing) == 1 {
		return sharing[0]
	}
	sharing = slices.DeleteFunc(sharing, func(iso string) bool { return !slices.Contains(stated, iso) })
	if len(sharing) == 1 {
		return sharing[0]
	}
	return ""
}
