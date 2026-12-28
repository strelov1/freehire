package normalize

import "testing"

func TestAllDigits(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want bool
	}{{"0", true}, {"0123456789", true}, {"", false}, {"12a", false}, {" 1", false}, {"-1", false}, {"١", false}} {
		if got := AllDigits(tc.in); got != tc.want {
			t.Errorf("AllDigits(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}
