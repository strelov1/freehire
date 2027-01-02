package htmltext

import "testing"

func TestExcerpt(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"short", "short"},
		{"one two three", "one two…"},
		{"ééééééé", "éééé…"},
	} {
		if got := Excerpt(tc.in, 9); got != tc.want {
			t.Errorf("%q = %q, want %q", tc.in, got, tc.want)
		}
	}
}
