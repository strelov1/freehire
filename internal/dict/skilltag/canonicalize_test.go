package skilltag

import (
	"reflect"
	"testing"
)

// Canonicalize is the explicit-token entry to the same dictionary Parse mines text
// with. The distinction it exists for: Parse applies the corroboration rule because
// it is reading prose, where an ambiguous word is more likely English than tech.
// A token a caller hands over is an assertion, not prose, so corroboration must not
// apply to it — while "never guess" still must.
func TestCanonicalize(t *testing.T) {
	tests := []struct {
		name string
		in   []string
		want []string
	}{
		{
			name: "an alias resolves to its canonical slug",
			in:   []string{"k8s"},
			want: []string{"kubernetes"},
		},
		{
			name: "an ambiguous word needs no corroboration when stated explicitly",
			in:   []string{"react"},
			want: []string{"react"},
		},
		{
			name: "a multi-word alias resolves",
			in:   []string{"React Native"},
			want: []string{"react-native"},
		},
		{
			// The assistant's system prompt tells the model to speak canonical slugs
			// ("go, react, kubernetes"), and "go" is a canonical with no alias entry of
			// its own — only "golang" maps to it. Dropping it would lose the most common
			// backend skill from every atom the agent recorded.
			name: "an already-canonical slug resolves to itself",
			in:   []string{"go"},
			want: []string{"go"},
		},
		{
			name: "an unknown token emits nothing rather than passing through",
			in:   []string{"blorptech"},
			want: nil,
		},
		{
			name: "a known token survives beside an unknown one",
			in:   []string{"blorptech", "golang"},
			want: []string{"go"},
		},
		{
			name: "aliases of one skill collapse to a single slug",
			in:   []string{"k8s", "Kubernetes", "kubernetes"},
			want: []string{"kubernetes"},
		},
		{
			name: "output is sorted, not input-ordered",
			in:   []string{"typescript", "docker"},
			want: []string{"docker", "typescript"},
		},
		{
			name: "blank and whitespace tokens are dropped",
			in:   []string{"", "   ", "go"},
			want: []string{"go"},
		},
		{
			name: "no tokens yields nothing",
			in:   nil,
			want: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Canonicalize(tt.in)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Canonicalize(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// A token carrying more than one skill is a caller mistake, not an input format.
// Canonicalize resolves the whole token or nothing — it must not silently mine a
// sentence, because that would reintroduce the prose problem Parse exists for.
func TestCanonicalizeDoesNotMineSentences(t *testing.T) {
	got := Canonicalize([]string{"I used Kubernetes and Docker at work"})
	if got != nil {
		t.Errorf("Canonicalize(sentence) = %q, want nil — sentences belong to Parse", got)
	}
}

// The zero set is job-safe: a résumé-only acronym like RAG (which collides with "RAG
// status", project-health shorthand, in job text) must not resolve without an explicit
// opt-in. cvmatch canonicalizes n-grams mined from a VACANCY's own requirement text, so
// this is the default every job-side caller relies on.
func TestCanonicalizeResumeAcronymNeedsOptIn(t *testing.T) {
	if got := Canonicalize([]string{"RAG"}); got != nil {
		t.Errorf("Canonicalize([RAG]) = %q, want nil without WithResumeAcronyms — RAG collides with job-side RAG-status", got)
	}
	got := Canonicalize([]string{"RAG"}, WithResumeAcronyms())
	if !reflect.DeepEqual(got, []string{"rag"}) {
		t.Errorf("Canonicalize([RAG], WithResumeAcronyms()) = %q, want [rag]", got)
	}
}

// The full, unambiguous phrase behind a résumé-scoped acronym must resolve regardless
// of the option — nobody writes "retrieval augmented generation" to mean project-status
// jargon, so gating it the same way the bare acronym is gated would be over-correction.
func TestCanonicalizeResumeAcronymsFullPhraseNeedsNoOptIn(t *testing.T) {
	got := Canonicalize([]string{"retrieval augmented generation"})
	if !reflect.DeepEqual(got, []string{"rag"}) {
		t.Errorf("Canonicalize([retrieval augmented generation]) = %q, want [rag] unconditionally", got)
	}
}

// A structured list writes the vendor and the version a prose mention leaves out; the dictionary
// holds the bare product. Measured among the enrichment model's skill lists (2026-11-30).
func TestCanonicalizeStripsVendorAndVersion(t *testing.T) {
	for in, want := range map[string]string{
		"Apache Kafka":           "kafka",
		"apache spark":           "spark",
		"Adobe Photoshop":        "photoshop",
		"Adobe Premiere Pro":     "premiere-pro",
		"Microsoft SQL Server":   "sql-server",
		"Microsoft Entra ID":     "entra-id",
		"Microsoft Dynamics 365": "microsoft-dynamics",
		"OAuth 2.0":              "oauth",
		"Python 3.11":            "python",
		"Angular v17":            "angular",
	} {
		if got := Canonicalize([]string{in}); !reflect.DeepEqual(got, []string{want}) {
			t.Errorf("Canonicalize(%q) = %v, want [%s]", in, got, want)
		}
	}
}

// The remainder must resolve whole: stripping is a retry, not a license to read a word out of
// the token.
func TestCanonicalizeStrippedRemainderMustResolveWhole(t *testing.T) {
	for _, in := range []string{
		"Adobe Express", "Adobe Express 2024", "Microsoft 365", "Microsoft Word", "Office 365", "Web 2.0", "Apache", "2.0",
		"Microsoft experience with Kafka", "Apache Kafka developers",
	} {
		if got := Canonicalize([]string{in}); got != nil {
			t.Errorf("Canonicalize(%q) = %v, want nil", in, got)
		}
	}
}
