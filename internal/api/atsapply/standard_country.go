package atsapply

import (
	"slices"
	"strconv"
	"strings"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	"github.com/strelov1/freehire/internal/dict/location"
)

// pickerCountryNames are the two names the picker spells differently from CLDR's English,
// read off a live list.
var pickerCountryNames = map[string]string{"mk": "North Macedonia", "mo": "Macao SAR China"}

// resolvePhoneCountry answers the country picker beside Greenhouse's phone field, which sets
// the number's dialling code, from the code the phone itself carries, told apart by the
// location where countries share one. A number with no code is not placed by where the
// candidate lives (normalizePhoneE164): their banked answer, or they, say.
func resolvePhoneCountry(f MergedField, answers map[string]string) (ResolvedField, bool) {
	if f.Section != sectionPhoneCountry {
		return ResolvedField{}, false
	}
	dialled, ok := strings.CutPrefix(normalizePhoneE164(answers["phone"], answers["location"]), "+")
	if !ok {
		return ResolvedField{}, false
	}
	code := countryOfDialCode(dialled, location.Parse(firstLocation(answers["location"])).Countries)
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
