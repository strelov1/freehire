package externalid

import (
	"slices"
	"testing"
)

func TestNamespaceExternalID(t *testing.T) {
	cases := []struct {
		name  string
		board string
		id    string
		want  string
	}{
		{"boarded platform namespaces by board", "acme", "42", "acme:42"},
		{"boardless source uses empty board prefix", "", "1000166598", ":1000166598"},
	}
	for _, tc := range cases {
		if got := Namespace(tc.board, tc.id); got != tc.want {
			t.Errorf("%s: Namespace(%q, %q) = %q, want %q", tc.name, tc.board, tc.id, got, tc.want)
		}
	}
}

// A third of the workday board names carry an underscore (Capital_One, RingCentral_Careers),
// which LIKE reads as "any one character" — so the pattern MUST escape it, or one board's
// seen-set would claim a sibling board's postings.
func TestBoardIDPattern(t *testing.T) {
	cases := []struct {
		name  string
		board string
		want  string
	}{
		{"plain board matches only its own namespace", "acme", `acme:%`},
		{"underscore is escaped, not a single-character wildcard", "Capital_One", `Capital\_One:%`},
		{"percent is escaped", "a%b", `a\%b:%`},
		{"backslash is escaped first, so its own escape is not re-read", `a\b`, `a\\b:%`},
	}
	for _, tc := range cases {
		if got := BoardPattern(tc.board); got != tc.want {
			t.Errorf("%s: BoardPattern(%q) = %q, want %q", tc.name, tc.board, got, tc.want)
		}
	}
}

// SplitBoards decides how a statement matches the rows of a board it leaves out. The prefixes are
// compared with `=`, so nothing is escaped there: Capital_One is itself.
func TestSplitBoards(t *testing.T) {
	prefixes, patterns := SplitBoards([]string{
		"acme", "Capital_One", "a%b", // no colon: the first prefix, "name:"
		"cid:site", "cid:other", // one colon, adp's: the second, "cid:site:"
		"t:s:x", `a_b:c:d`, // two or more: LIKE, as before
	})
	if want := []string{"acme:", "Capital_One:", "a%b:", "cid:site:", "cid:other:"}; !slices.Equal(prefixes, want) {
		t.Errorf("prefixes = %q, want %q", prefixes, want)
	}
	if want := []string{`t:s:x:%`, `a\_b:c:d:%`}; !slices.Equal(patterns, want) {
		t.Errorf("patterns = %q, want %q", patterns, want)
	}
	if prefixes, patterns := SplitBoards(nil); prefixes != nil || patterns != nil {
		t.Errorf("SplitBoards(nil) = (%q, %q), want nothing", prefixes, patterns)
	}
}

func TestLikePrefix(t *testing.T) {
	cases := map[string]string{
		"https://sg.jobstreet.com/job/": `https://sg.jobstreet.com/job/%`,
		"https://a_b.example/x%":        `https://a\_b.example/x\%%`,
	}
	for prefix, want := range cases {
		if got := LikePrefix(prefix); got != want {
			t.Errorf("LikePrefix(%q) = %q, want %q", prefix, got, want)
		}
	}
}

func TestNumericID(t *testing.T) {
	cases := map[string]string{"96:136011204": "136011204", "136011204": "136011204", ":136011204": "136011204"}
	for in, want := range cases {
		if got, ok := NumericID(in); !ok || got != want {
			t.Errorf("NumericID(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "96:", "96:abc", "96:1/2"} {
		if got, ok := NumericID(in); ok || got != "" {
			t.Errorf("NumericID(%q) = %q, %v; want rejected", in, got, ok)
		}
	}
}
