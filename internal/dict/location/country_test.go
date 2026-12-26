package location

import "testing"

func TestNormalizeCountry(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"alpha-2 lowercase", "ae", "ae"},
		{"alpha-2 uppercase (Lever/Workday style)", "AE", "ae"},
		{"alpha-3 uppercase (Ashby style)", "USA", "us"},
		{"alpha-3 lowercase", "deu", "de"},
		{"plain country name (Ashby, some employer configs)", "United States", "us"},
		{"plain country name, different country", "Germany", "de"},
		{"name of a country no line states by code", "Afghanistan", "af"},
		{"code of such a country", "JM", "jm"},
		{"a US state, never Gabon", "GA", ""},
		{"Gabon by name", "Gabon", "ga"},
		{"not applicable, never Namibia", "NA", ""},
		{"Namibia by alpha-3", "NAM", "na"},
		{"country name outside the curated region set", "North Korea", ""},
		{"padded", "  gb  ", "gb"},
		{"empty", "", ""},
		{"country outside the curated region set", "PRK", ""},
		{"garbage", "not-a-code", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := NormalizeCountry(tc.in); got != tc.want {
				t.Errorf("NormalizeCountry(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// TestCountryCode pins the reading of a value that is a country for certain: a person who
// picks Namibia or Gabon in a form sends the code a source would mean something else by.
func TestCountryCode(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"na", "na"}, {"GA", "ga"}, {" us ", "us"}, {"DEU", "de"}, {"Jamaica", "jm"}, {"kp", ""}, {"", ""},
	} {
		if got := CountryCode(tc.in); got != tc.want {
			t.Errorf("CountryCode(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
