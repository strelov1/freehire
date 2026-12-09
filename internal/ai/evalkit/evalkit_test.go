package evalkit

import (
	"math"
	"strings"
	"testing"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestExact(t *testing.T) {
	if Exact("Backend", " backend ") != 1 || Exact("backend", "frontend") != 0 {
		t.Error("Exact must ignore case and space and nothing else")
	}
}

func TestSet(t *testing.T) {
	for _, tc := range []struct {
		name      string
		want, got []string
		score     float64
	}{
		{"identical, any order and case", []string{"go", "SQL"}, []string{"sql", "Go"}, 1},
		{"both empty agree", nil, nil, 1},
		{"disjoint", []string{"go"}, []string{"java"}, 0},
		{"expected something, got nothing", []string{"go"}, nil, 0},
		{"expected nothing, got something", nil, []string{"go"}, 0},
		{"half overlap", []string{"go", "sql"}, []string{"go", "java"}, 0.5},
		{"duplicates count once", []string{"go"}, []string{"go", "go"}, 1},
	} {
		if got := Set(tc.want, tc.got); !near(got, tc.score) {
			t.Errorf("%s: Set = %v, want %v", tc.name, got, tc.score)
		}
	}
}

func TestCaseAndTotal(t *testing.T) {
	a, b := Case{Name: "a"}, Case{Name: "b"}
	a.Add("x", 1)
	a.Add("y", 0)
	b.Add("x", 1)
	if !near(a.Score(), 0.5) || !near(Total([]Case{a, b}), 0.75) {
		t.Errorf("scores = %v, total %v", a.Score(), Total([]Case{a, b}))
	}
	if (Case{}).Score() != 0 || Total(nil) != 0 {
		t.Error("an empty case or run must score 0, not pass")
	}

	if s := Format("demo", []Case{a, b}); !strings.Contains(s, "miss: y=0.00") || !strings.Contains(s, "TOTAL") {
		t.Errorf("report lacks the miss or total:\n%s", s)
	}
}
