package externalid

import "testing"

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

// A key is compared with `=`, not LIKE, so nothing is escaped: Capital_One is itself.
func TestBoardKey(t *testing.T) {
	cases := []struct {
		name  string
		board string
		want  string
	}{
		{"plain board is its own key", "acme", "acme"},
		{"LIKE syntax is literal in a key", "Capital_One", "Capital_One"},
		{"percent is literal", "a%b", "a%b"},
		{"a name holding a colon keys by what precedes it", "tenant:site", "tenant"},
		{"boardless has no key", "", ""},
	}
	for _, tc := range cases {
		if got := BoardKey(tc.board); got != tc.want {
			t.Errorf("%s: BoardKey(%q) = %q, want %q", tc.name, tc.board, got, tc.want)
		}
		// Whatever follows the namespace separator, the key of a row is its board's key.
		if got := BoardKey(Namespace(tc.board, "7:8")); got != tc.want {
			t.Errorf("%s: BoardKey(Namespace(%q, \"7:8\")) = %q, want %q", tc.name, tc.board, got, tc.want)
		}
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
