package location

import "testing"

func TestMetroLabel(t *testing.T) {
	for _, c := range []struct{ label, country, want string }{
		{"Rājkot (IN)", "in", "Rajkot (IN)"},
		{"Rasapūdipalem (IN)", "in", "Visakhapatnam (IN)"},
		{"Ciudad de Las Heras (AR)", "ar", "Mendoza (AR)"},
		{"Paris (FR)", "fr", "Paris (FR)"},
	} {
		if got := MetroLabel(c.label, c.country); got != c.want {
			t.Errorf("MetroLabel(%q, %q) = %q, want %q", c.label, c.country, got, c.want)
		}
	}
}
