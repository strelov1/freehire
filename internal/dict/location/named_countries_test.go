package location

import (
	"slices"
	"testing"
)

func TestCountriesNamedIn(t *testing.T) {
	for sentence, want := range map[string][]string{
		"Are you legally authorized to work in the United States?":              {"us"},
		"Are you authorized to work in the U.S.?":                               {"us"},
		"Are you authorized to work in the U. S.?":                              {"us"},
		"Do you have the right to work in the UAE?":                             {"ae"},
		"Do you have the right to work in Korea?":                               {"kr"},
		"Are you authorized to work in the United States of America?":           {"us"},
		"Are you authorized to work in the US/Canada?":                          {"ca", "us"},
		"Do you have the right to work in the UK (or Republic of Ireland)?":     {"gb", "ie"},
		"Are you eligible to work in the Czech Republic or Slovakia?":           {"cz", "sk"},
		"Do you have the right to work in New Zealand?":                         {"nz"},
		"Do you have the right to work in Hong Kong?":                           {"hk"},
		"Do you have the right to work in Northern Ireland?":                    {"gb"},
		"Do you have a valid work permit for England?":                          {"gb"},
		"Do you require a visa to work for the EU?":                             euMembers,
		"Are you legally eligible to work in the EU (European Union)?":          euMembers,
		"Are you authorized to work in the country where this job is located?":  nil,
		"Would you like to work with us?":                                       nil,
		"Are you authorized to work in New Mexico or New Jersey?":               nil,
		"Are you authorized to work in Jersey City?":                            {"us"},
		"Are you authorized to work in Lebanon, Pennsylvania?":                  {"us"},
		"Are you authorized to work in Peru, Brazil or New York?":               {"br", "pe"},
		"Are you authorized to work in Georgia?":                                nil,
		"Are you authorized to work for Phoenix Contact in Berlin?":             nil,
		"Do you have an eligible work authorization to work in Latin America?":  nil,
		"Are you authorized to work for a US-based company from your own home?": nil,
	} {
		if got, _ := CountriesNamedIn(sentence); !slices.Equal(got, want) {
			t.Errorf("%q names %v, want %v", sentence, got, want)
		}
	}
}

func TestCountriesNamedIn_OtherWords(t *testing.T) {
	_, words := CountriesNamedIn("Do you need an H-1B visa for the United States, New Zealand or New Mexico?")
	want := []string{"Do", "you", "need", "an", "H-1B", "visa", "for", "the", "or", "New", "Mexico"}
	if !slices.Equal(words, want) {
		t.Errorf("other words %q, want %q", words, want)
	}
}
