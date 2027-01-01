package sources

import "testing"

// A platform's own level neither names an executive nor hides the one the title names.
func TestStatedSeniority(t *testing.T) {
	for _, c := range []struct{ title, stated, want string }{
		{"Director of Engineering", "lead", ""},
		{"Backend Engineer", "c_level", ""},
		{"Backend Engineer", "senior", "senior"},
		{"Backend Engineer", "", ""},
	} {
		if got := StatedSeniority(Job{Title: c.title, Seniority: c.stated}); got != c.want {
			t.Errorf("%q stated as %q: got %q, want %q", c.title, c.stated, got, c.want)
		}
	}
}
