package location

import (
	"slices"
	"strings"
	"unicode"
)

// EUMembers are the member states of the European Union, sorted. The region "eu" is wider: it is Europe.
var EUMembers = []string{
	"at", "be", "bg", "cy", "cz", "de", "dk", "ee", "es", "fi", "fr", "gr", "hr", "hu",
	"ie", "it", "lt", "lu", "lv", "mt", "nl", "pl", "pt", "ro", "se", "si", "sk",
}

// maxCountryWords is the longest name CountriesNamedIn looks for, in words ("United States of America").
const maxCountryWords = 4

// CountriesNamedIn returns the countries a sentence names, sorted, and its other words: "authorized to
// work in the United States or Canada" names ca and us. The European Union names its members. Only a
// country's own name counts (namedCountry), never a city or a state, and "US" only in capitals ("work
// with us"): it is for a sentence whose answer depends on the country, where none is better than a
// wrong one.
func CountriesNamedIn(sentence string) (countries, otherWords []string) {
	words := strings.FieldsFunc(strings.ReplaceAll(sentence, ".", ""), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("-'’&", r)
	})
	for i := 0; i < len(words); {
		n := min(maxCountryWords, len(words)-i)
		for ; n > 0; n-- {
			if named := countriesNamed(words[i : i+n]); named != nil {
				countries = append(countries, named...)
				break
			}
		}
		if n == 0 {
			n = 1
			// "New" starts another name: New Mexico and New Jersey are not Mexico and Jersey.
			if strings.EqualFold(words[i], "new") {
				n = min(2, len(words)-i)
			}
			otherWords = append(otherWords, words[i:i+n]...)
		}
		i += n
	}
	slices.Sort(countries)
	return slices.Compact(countries), otherWords
}

// countriesNamed returns what the words name when all of them together are one name.
func countriesNamed(words []string) []string {
	name := strings.ToLower(strings.Join(words, " "))
	// A town may have a country's name: "Lebanon, Pennsylvania", Jersey City.
	if first, rest, _ := strings.Cut(name, " "); len(rest) > 2 && subdivisionToCountry[rest] != "" && namedCountry(first) != "" {
		return []string{subdivisionToCountry[rest]}
	}
	switch name {
	case "jersey city":
		return []string{"us"}
	case "us", "u s":
		if strings.ToUpper(words[0]) != words[0] {
			return nil
		}
		return []string{"us"}
	case "u k":
		return []string{"gb"}
	case "uae":
		return []string{"ae"}
	case "korea":
		return []string{"kr"}
	case "holland":
		return []string{"nl"}
	case "eu", "european union":
		return EUMembers
	// A right to work is one for the whole of the United Kingdom, and Northern Ireland is not Ireland.
	case "england", "scotland", "wales", "northern ireland", "great britain", "britain":
		return []string{"gb"}
	}
	if c := namedCountry(name); c != "" {
		return []string{c}
	}
	return nil
}
