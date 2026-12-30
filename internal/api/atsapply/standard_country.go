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

// phonePlace is where the phone number is from as far as the candidate has said: the country
// they named when asked for its calling code, else where they live. The number and the picker
// beside it are both read through it, so they never name two countries.
func phonePlace(answers map[string]string) string {
	topic, _ := answertopic.Of(phoneCountryLabel)
	if named := strings.TrimSpace(answers[bankAnswerKeyPrefix+topic]); named != "" {
		return named
	}
	return answers["location"]
}

// resolvePhoneCountry answers the country picker beside Greenhouse's phone field, which sets
// the number's dialling code, from the code the number is sent under (normalizePhoneE164 over
// phonePlace), told apart by the place where countries share one. A number no rule gives a
// code is left to their banked answer, or to them.
func resolvePhoneCountry(f MergedField, answers map[string]string) (ResolvedField, bool) {
	if f.Section != sectionPhoneCountry {
		return ResolvedField{}, false
	}
	place := phonePlace(answers)
	// The number is whatever answers the phone field beside the picker, the bank included.
	phone, _ := firstStated(answers, answerKeysFor(MergedField{ID: "phone", Label: "Phone"}))
	dialled, ok := strings.CutPrefix(normalizePhoneE164(phone, place), "+")
	if !ok {
		return ResolvedField{}, false
	}
	code := countryOfDialCode(dialled, location.Parse(firstLocation(place)).Countries)
	region, err := language.ParseRegion(code)
	if err != nil {
		return ResolvedField{}, false
	}
	name, ok := pickerCountryNames[code]
	if !ok {
		name = display.English.Regions().Name(region)
	}
	return ResolvedField{ID: f.ID, Kind: f.Kind, Value: name}, true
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
