package jobmatch

import (
	"reflect"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/platform/json"
)

// freehire#4605: a posting that says "SaaS" and "OpenAI" tagged both, and the panel told the
// candidate they were missing them. A delivery model or a vendor is something a job is or
// uses, not a competency a person holds, so the match panel leaves them out — on both sides:
// not a gap when absent, not a match when held.
func TestCompute_SkipsNonCompetencySkills(t *testing.T) {
	got := Compute([]string{"python", "saas", "aws", "openai", "iso-27001"}, []string{"python"})
	if got.Total != 3 {
		t.Errorf("Total = %d, want 3", got.Total)
	}
	if !reflect.DeepEqual(got.Matched, []string{"python"}) {
		t.Errorf("Matched = %v, want [python]", got.Matched)
	}
	if !reflect.DeepEqual(got.Missing, []string{"aws", "iso-27001"}) {
		t.Errorf("Missing = %v, want [aws iso-27001]", got.Missing)
	}
	if got.CoveragePercent != 33 {
		t.Errorf("CoveragePercent = %d, want 33 (1 of 3)", got.CoveragePercent)
	}

	// A profile that lists one anyway must not have it counted as coverage.
	got = Compute([]string{"python", "saas"}, []string{"saas"})
	if got.ExactCount != 0 || len(got.Matched) != 0 {
		t.Errorf("Matched = %v, want []", got.Matched)
	}
	if got.CoveragePercent != 0 {
		t.Errorf("CoveragePercent = %d, want 0", got.CoveragePercent)
	}
}

// The reported job: only its non-competency tag leaves the match. Standards and tools stay —
// they are the substance of the role (owner, freehire#4605).
func TestCompute_ReportedInfosecJobKeepsStandardsAndTools(t *testing.T) {
	job := []string{"ai", "api", "automation", "aws", "cloudtrail", "datadog", "gdpr", "git", "github",
		"iam", "iso-27001", "newrelic", "python", "rest", "saas", "soc-2", "sql"}
	got := Compute(job, nil)
	if got.Total != len(job)-1 {
		t.Errorf("Total = %d, want %d", got.Total, len(job)-1)
	}
	if !reflect.DeepEqual(got.Missing, []string{"ai", "api", "automation", "aws", "cloudtrail", "datadog", "gdpr",
		"git", "github", "iam", "iso-27001", "newrelic", "python", "rest", "soc-2", "sql"}) {
		t.Errorf("Missing = %v", got.Missing)
	}
}

func TestCompute_WorkedExample(t *testing.T) {
	// Job wants 5 skills; profile has react, typescript exactly and gcp
	// (a neighbour of aws). 2 exact + 1 adjacent of 5 → 50%.
	got := Compute(
		[]string{"react", "typescript", "graphql", "nodejs", "aws"},
		[]string{"react", "typescript", "gcp"},
	)

	if got.Total != 5 {
		t.Errorf("Total = %d, want 5", got.Total)
	}
	if got.ExactCount != 2 {
		t.Errorf("ExactCount = %d, want 2", got.ExactCount)
	}
	if got.AdjacentCount != 1 {
		t.Errorf("AdjacentCount = %d, want 1", got.AdjacentCount)
	}
	if got.CoveragePercent != 50 {
		t.Errorf("CoveragePercent = %d, want 50", got.CoveragePercent)
	}
	if !reflect.DeepEqual(got.Matched, []string{"react", "typescript"}) {
		t.Errorf("Matched = %v, want [react typescript]", got.Matched)
	}
	if !reflect.DeepEqual(got.Adjacent, []AdjacentSkill{{Name: "aws", Via: "gcp"}}) {
		t.Errorf("Adjacent = %+v, want [{aws gcp}]", got.Adjacent)
	}
	if !reflect.DeepEqual(got.Missing, []string{"graphql", "nodejs"}) {
		t.Errorf("Missing = %v, want [graphql nodejs]", got.Missing)
	}
}

func TestCompute_ExactTakesPrecedenceOverAdjacent(t *testing.T) {
	// Profile holds react exactly and vue (a neighbour) — react must count exact.
	got := Compute([]string{"react"}, []string{"react", "vue"})
	if got.ExactCount != 1 || got.AdjacentCount != 0 {
		t.Errorf("exact=%d adjacent=%d, want exact=1 adjacent=0", got.ExactCount, got.AdjacentCount)
	}
	if got.CoveragePercent != 100 {
		t.Errorf("CoveragePercent = %d, want 100", got.CoveragePercent)
	}
}

func TestCompute_HalfWeightRounding(t *testing.T) {
	// 0 exact, 1 adjacent (aws via gcp) of 3 → round(0.5/3*100) = round(16.67) = 17.
	got := Compute([]string{"aws", "kafka", "rust"}, []string{"gcp"})
	if got.ExactCount != 0 || got.AdjacentCount != 1 {
		t.Fatalf("exact=%d adjacent=%d, want exact=0 adjacent=1", got.ExactCount, got.AdjacentCount)
	}
	if got.CoveragePercent != 17 {
		t.Errorf("CoveragePercent = %d, want 17", got.CoveragePercent)
	}
}

func TestCompute_RoundsHalfPercentAwayFromZero(t *testing.T) {
	// 1 exact of 8 unrelated skills → 1/8 = 12.5% → round half away from zero = 13.
	job := []string{"go", "rust", "elixir", "haskell", "scala", "clojure", "erlang", "ocaml"}
	got := Compute(job, []string{"go"})
	if got.ExactCount != 1 || got.AdjacentCount != 0 {
		t.Fatalf("exact=%d adjacent=%d, want 1/0", got.ExactCount, got.AdjacentCount)
	}
	if got.CoveragePercent != 13 {
		t.Errorf("CoveragePercent = %d, want 13 (round(12.5))", got.CoveragePercent)
	}
}

func TestCompute_NoRecognisedJobSkills(t *testing.T) {
	got := Compute(nil, []string{"go"})
	if got.Total != 0 || got.CoveragePercent != 0 {
		t.Errorf("Total=%d percent=%d, want 0/0", got.Total, got.CoveragePercent)
	}
	if len(got.Matched) != 0 || len(got.Adjacent) != 0 || len(got.Missing) != 0 {
		t.Errorf("lists not empty: %+v", got)
	}
}

func TestCompute_EmptyListsMarshalAsArrays(t *testing.T) {
	// A missing-only result must serialise matched/adjacent as [] not null.
	got := Compute([]string{"rust"}, nil)
	b, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, `"matched":[]`) || !strings.Contains(s, `"adjacent":[]`) {
		t.Errorf("json = %s, want matched/adjacent as []", s)
	}
	if !strings.Contains(s, `"missing":["rust"]`) {
		t.Errorf("json = %s, want missing [rust]", s)
	}
}

// A specific SQL database satisfies a generic "sql" requirement; the generic skill never
// satisfies a specific database (the foursys case: profile postgresql, job sql/sql-server/sybase).
func TestCompute_SpecificDatabaseSatisfiesGenericSQL(t *testing.T) {
	got := Compute([]string{"python", "sql", "sql-server", "sybase"}, []string{"postgresql", "python", "react", "nodejs"})
	if !reflect.DeepEqual(got.Matched, []string{"python", "sql"}) {
		t.Errorf("Matched = %v, want [python sql]", got.Matched)
	}
	if !reflect.DeepEqual(got.Missing, []string{"sql-server", "sybase"}) {
		t.Errorf("Missing = %v, want [sql-server sybase]", got.Missing)
	}
	if got := Compute([]string{"sql-server"}, []string{"sql"}); len(got.Matched) != 0 {
		t.Errorf("sql satisfied sql-server: %+v", got)
	}
}
