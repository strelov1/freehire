package skilltag

import (
	"slices"
	"testing"
)

// The mirror of TestDisplayNamesHaveNoOrphans: a description for a canonical the
// dictionary no longer emits is dead weight that still reads as curated, and nothing
// else would ever notice it.
func TestDescriptionsHaveNoOrphans(t *testing.T) {
	canonicals := Canonicals()
	for slug := range Descriptions() {
		if !slices.Contains(canonicals, slug) {
			t.Errorf("descriptions.tsv has %q, which is not a canonical skill", slug)
		}
	}
}

// The file is hand-written and reviewed, not scraped, so a malformed row is a mistake
// in this repository rather than noise in someone else's dataset. It fails the build
// instead of being skipped the way internal/dict/location tolerates GeoNames rows.
//
// A newline INSIDE a description has no case here because it cannot reach the loader:
// the scanner splits on it first, so a wrapped description arrives as two rows and the
// second one fails "no tab". The guard exists in the shape of the parser rather than in
// a check, which is why looking for one finds nothing.
func TestLoadDescriptionsRejectsMalformedRows(t *testing.T) {
	tests := []struct {
		name string
		tsv  string
	}{
		{"no tab", "dbt a SQL transformation tool\n"},
		{"blank description", "dbt\t\n"},
		{"blank slug", "\tA SQL transformation tool.\n"},
		{"duplicate slug", "dbt\tOne.\ndbt\tTwo.\n"},
		{"untrimmed description", "dbt\t A SQL transformation tool. \n"},
		{"untrimmed slug", " dbt\tA SQL transformation tool.\n"},
		{"uppercase slug", "DBT\tA SQL transformation tool.\n"},
		// The shape a paste out of a spreadsheet produces.
		{"tab inside the description", "dbt\tA SQL\ttransformation tool.\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := loadDescriptions(tc.tsv); err == nil {
				t.Errorf("loadDescriptions(%q) = nil error, want one", tc.tsv)
			}
		})
	}
}

func TestLoadDescriptionsParsesRowsAndSkipsComments(t *testing.T) {
	// The \r\n row is the CRLF checkout the loader tolerates.
	got, err := loadDescriptions("# a comment\n\ndbt\tA SQL transformation tool.\r\ngo\tA compiled language.\n")
	if err != nil {
		t.Fatalf("loadDescriptions: %v", err)
	}
	want := map[string]string{"dbt": "A SQL transformation tool.", "go": "A compiled language."}
	if len(got) != len(want) {
		t.Fatalf("loadDescriptions gave %d entries, want %d", len(got), len(want))
	}
	for slug, desc := range want {
		if got[slug] != desc {
			t.Errorf("loadDescriptions[%q] = %q, want %q", slug, got[slug], desc)
		}
	}
}

// The endgame the ratchet was built to reach. describedFloor is gone: coverage is the
// whole vocabulary, so the rule the labels already carry applies here too — a canonical
// with no description fails the build, full stop. A floor beside this would be a second
// answer to the same question, and the two could disagree.
func TestEveryCanonicalIsDescribed(t *testing.T) {
	described := Descriptions()
	for _, canonical := range Canonicals() {
		if described[canonical] == "" {
			t.Errorf("%q has no description", canonical)
		}
	}
}

// Descriptions returns a copy: a caller that mutates the map it is handed must not be
// able to edit the shipped dictionary for every other caller in the process.
func TestDescriptionsReturnsACopy(t *testing.T) {
	Descriptions()["dbt"] = "mutated"
	if descriptions["dbt"] == "mutated" {
		t.Error("Descriptions() handed out the live map")
	}
}
