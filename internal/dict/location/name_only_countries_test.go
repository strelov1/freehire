package location

import (
	"reflect"
	"strings"
	"testing"
)

// TestNameOnlyCountries pins the countries a line states by name and never by a bare code:
// the name wins over the unrelated city GeoNames files under it, and the code that is a US
// state, a Swiss canton or an Indian state everywhere else stays that.
func TestNameOnlyCountries(t *testing.T) {
	tests := []struct {
		location  string
		countries []string
		regions   []string
		cities    []string
	}{
		{"Kingston, Jamaica", []string{"jm"}, []string{"latam"}, []string{"Kingston"}},
		{"Havana, Cuba", []string{"cu"}, []string{"latam"}, []string{"Havana"}},
		{"Nassau, NP, Bahamas", []string{"bs"}, []string{"latam"}, []string{"Nassau"}},
		{"Cotonou, Benin", []string{"bj"}, []string{"africa"}, []string{"Cotonou"}},
		{"Damascus, Syria", []string{"sy"}, []string{"mena"}, []string{"Damascus"}},
		{"Kabul, Afghanistan", []string{"af"}, []string{"apac"}, []string{"Kabul"}},
		{"Saint Helier, Jersey", []string{"je"}, []string{"uk"}, []string{"Saint Helier"}},
		{"Kinshasa, Kinshasa, Congo, The Democratic Republic of the", []string{"cd"}, []string{"africa"}, []string{"Kinshasa"}},
		{"Nouméa 98800, Nouvelle-Calédonie", []string{"nc"}, []string{"apac"}, []string{"Nouméa"}},

		// The bare name, where the city table read another place: Aruba was Alba in Italy,
		// Sudan Sedan in France, Benin the Nigerian city, Liberia the Costa Rican one.
		{"Aruba", []string{"aw"}, []string{"latam"}, nil},
		{"Sudan", []string{"sd"}, []string{"africa"}, nil},
		{"Benin", []string{"bj"}, []string{"africa"}, nil},
		{"Monrovia, Liberia", []string{"lr"}, []string{"africa"}, []string{"Monrovia"}},

		// The code after a place of its own country, or after the country's name.
		{"Kingston, JM", []string{"jm"}, []string{"latam"}, []string{"Kingston"}},
		{"Libreville, GA", []string{"ga"}, []string{"africa"}, []string{"Libreville"}},
		{"Gabon, GA", []string{"ga"}, []string{"africa"}, nil},

		// The code everywhere else.
		{"Charlotte, NC", []string{"us"}, []string{"north_america"}, []string{"Charlotte"}},
		{"Atlanta, GA, US", []string{"us"}, []string{"north_america"}, []string{"Atlanta"}},
		{"Zzyzxville, GA", []string{"us"}, []string{"north_america"}, nil},
		{"Zzyzxville, NC, US", []string{"us"}, []string{"north_america"}, nil},
		{"Mumbai, MH", []string{"in"}, []string{"apac"}, []string{"Mumbai"}},
		{"Basel, BS", []string{"ch"}, []string{"eu"}, []string{"Basel"}},
		{"Zzyzxville, BS", nil, nil, nil},

		// Withheld, or read as the country a job seeker looks under.
		{"Tortola, Virgin Islands (British)", nil, nil, nil},
		{"Charlotte Amalie, US Virgin Islands", []string{"vi"}, []string{"latam"}, []string{"Charlotte Amalie"}},
		{"Longyearbyen, Svalbard", []string{"no"}, []string{"eu"}, []string{"Longyearbyen"}},
		// The country's name is not its capital's.
		{"Orange Walk, Belize", []string{"bz"}, []string{"latam"}, []string{"Orange Walk"}},
		// The town of that name keeps it, after a state code that is also a country's.
		{"Cuba, MO", []string{"us"}, []string{"north_america"}, []string{"Cuba"}},
	}
	for _, tt := range tests {
		g := Parse(tt.location)
		if !reflect.DeepEqual(g.Countries, tt.countries) || !reflect.DeepEqual(g.Regions, tt.regions) ||
			!reflect.DeepEqual(g.Cities, tt.cities) {
			t.Errorf("Parse(%q) = %v %v %v, want %v %v %v", tt.location,
				g.Countries, g.Regions, g.Cities, tt.countries, tt.regions, tt.cities)
		}
	}
}

// TestTownNamedLikeACountry pins a name that is both a country and a town elsewhere: it is
// the town when the rest of its location names the town's country and no other.
func TestTownNamedLikeACountry(t *testing.T) {
	tests := []struct {
		location  string
		countries []string
	}{
		{"Jamaica, NY", []string{"us"}},
		{"Jamaica, New York, United States", []string{"us"}},
		{"Jamaica, US", []string{"us"}},
		{"Jamaica - Jamaica, NY 11418", []string{"us"}},
		{"Jamaica, NewYork  11420", []string{"us"}},
		{"Bonaire, GA", []string{"us"}},
		{"Cuba, MO, US", []string{"us"}},
		{"Grenada, MS", []string{"us"}},
		{"Liberia, Guanacaste, Costa Rica", []string{"cr"}},
		{"Benin, Edo, Nigeria", []string{"ng"}},
		{"Niger, Nigeria", []string{"ng"}},
		{"Palau, Coahuila, Mexico", []string{"mx"}},
		{"Jamaica, Based in United States", []string{"us"}},
		// The country, when its own places or several countries stand beside it.
		{"Montego Bay, Jamaica", []string{"jm"}},
		{"Montego Bay, Jamaica, US", []string{"jm", "us"}},
		{"Jamaica, Canada, United States", []string{"ca", "jm", "us"}},
		{"New York, NY; Kingston, Jamaica", []string{"jm", "us"}},
		// A country that has no such town leaves both stated.
		{"Tamuning, Guam, United States", []string{"gu", "us"}},
	}
	for _, tt := range tests {
		if g := Parse(tt.location); !reflect.DeepEqual(g.Countries, tt.countries) {
			t.Errorf("Parse(%q) countries = %v, want %v", tt.location, g.Countries, tt.countries)
		}
	}
}

// TestCallersCountryNamesTheTown pins the same rule for a line that names nothing else and
// an adapter that states the country beside it.
func TestCallersCountryNamesTheTown(t *testing.T) {
	town := ParseIn("Liberia", []string{"cr"})
	if !reflect.DeepEqual(town.Countries, []string{"cr"}) || !reflect.DeepEqual(town.Cities, []string{"Liberia"}) {
		t.Errorf(`ParseIn("Liberia", cr) = %v %v, want the Costa Rican town`, town.Countries, town.Cities)
	}
	if g := ParseIn("Liberia", []string{"lr"}); !reflect.DeepEqual(g.Countries, []string{"lr"}) {
		t.Errorf(`ParseIn("Liberia", lr) countries = %v, want [lr]`, g.Countries)
	}
	// The line states its own country, so the caller's is not asked.
	queens := ParseIn("Jamaica, US", []string{"jm"})
	if !reflect.DeepEqual(queens.Countries, []string{"us"}) || !reflect.DeepEqual(queens.Cities, []string{"Jamaica"}) {
		t.Errorf(`ParseIn("Jamaica, US", jm) = %v %v, want the town in Queens`, queens.Countries, queens.Cities)
	}
	// So does the country's own code, which names no country on its own.
	africa := ParseIn("Liberia, LR", []string{"cr"})
	if !reflect.DeepEqual(africa.Countries, []string{"lr"}) || len(africa.Cities) != 0 {
		t.Errorf(`ParseIn("Liberia, LR", cr) = %v %v, want the country alone`, africa.Countries, africa.Cities)
	}
}

// TestCountryNameInsideAHyphenatedToken pins that a name-only country named between hyphens
// speaks only where nothing else does.
func TestCountryNameInsideAHyphenatedToken(t *testing.T) {
	tests := []struct {
		location  string
		countries []string
	}{
		{"OCONUS-Bahamas", []string{"bs"}},
		{"DR Congo-Kinshasa", []string{"cd"}},
		{"Papua New Guinea-Port Moresby", []string{"pg"}},
		{"NY-Jamaica", []string{"us"}},
		{"MS-Grenada", []string{"us"}},
		{"Jamaica-NY", []string{"us"}},
		{"Cuba-MO", []string{"us"}},
		{"Briarwood-Jamaica, NY, US", []string{"us"}},
		{"Cuba-Rushford Central School District, New York", []string{"us"}},
		{"Cuba-Rushford Central School District, Buffalo", []string{"us"}},
		{"Palau-solità i Plegamans", []string{"es"}},
	}
	for _, tt := range tests {
		if g := Parse(tt.location); !reflect.DeepEqual(g.Countries, tt.countries) {
			t.Errorf("Parse(%q) countries = %v, want %v", tt.location, g.Countries, tt.countries)
		}
	}
}

// TestRepeatedCountryNameCostsNoMore pins that the places beside a country name are read once
// per location: a line repeating the name must not read all of itself again at each one.
func TestRepeatedCountryNameCostsNoMore(t *testing.T) {
	allocs := func(names int) float64 {
		line := strings.TrimSuffix(strings.Repeat("Bahamas, ", names), ", ")
		return testing.AllocsPerRun(1, func() { Parse(line) })
	}
	if short, long := allocs(200), allocs(800); long > 6*short {
		t.Errorf("four times the names take %.0f allocations instead of %.0f", long, short)
	}
}

// TestAlpha3CoversEveryCountry keeps the three-letter table level with the region map: a
// country missing there is one a source stating alpha-3 can never name.
func TestAlpha3CoversEveryCountry(t *testing.T) {
	covered := map[string]bool{}
	for alpha3, code := range alpha3ToAlpha2 {
		if _, ok := countryToRegion[code]; !ok {
			t.Errorf("alpha3ToAlpha2[%q] = %q has no region", alpha3, code)
		}
		covered[code] = true
	}
	for code := range countryToRegion {
		if !covered[code] {
			t.Errorf("no alpha-3 code resolves to %q", code)
		}
	}
}
