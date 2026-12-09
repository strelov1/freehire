package autofillagent

// Golden-set eval, offline layer. Each case in testdata/golden/autofill.json is a form (or
// one widget question), a synthetic candidate profile, the model answer recorded for it and
// the outcome a correct run reaches. The recorded answer goes through the code that sits
// between the model and the browser (parsePlan, splitByKind, groundedIn, planChooser), so
// a change to the grounding gate or the plan routing fails here without a network. The live
// layer (golden_live_test.go, tag llmlive) asks the real model and can overwrite the
// recordings; see `make eval`.
//
// Profiles are invented people. Never add a real person's data to the file.

import (
	"context"
	"os"
	"testing"

	"github.com/strelov1/freehire/internal/ai/evalkit"
	"github.com/strelov1/freehire/internal/platform/json"
)

const goldenPath = "testdata/golden/autofill.json"

type goldenFile struct {
	Model string       `json:"model"`
	Cases []goldenCase `json:"cases"`
}

// goldenCase is a "plan" case (Fields) or a "choose" case (Question and Options).
type goldenCase struct {
	Name     string       `json:"name"`
	Kind     string       `json:"kind"`
	Profile  Profile      `json:"profile"`
	Fields   []Field      `json:"fields,omitempty"`
	Question *Field       `json:"question,omitempty"`
	Options  []string     `json:"options,omitempty"`
	Expect   goldenExpect `json:"expect"`
	// Recorded is the model's raw answer, byte for byte what the parser receives.
	Recorded string `json:"recorded"`
	// Floor is the lowest score the recorded answer may fall to offline; the recorder
	// sets it to the score the answer earned, a hand-written answer starts at 1.
	Floor float64 `json:"floor"`
}

// goldenExpect: Fills maps a label to the value it must receive, LeftOut lists labels that
// must stay unwritten (no basis in the profile, or an injected instruction) and Widgets the
// comboboxes the plan must name for driving. Choice is the option a "choose" case must
// return, "" meaning the model must decline or the gate must refuse.
type goldenExpect struct {
	Fills   map[string]string `json:"fills,omitempty"`
	LeftOut []string          `json:"left_out,omitempty"`
	Widgets []string          `json:"widgets,omitempty"`
	Choice  string            `json:"choice,omitempty"`
}

func loadGolden(tb testing.TB) goldenFile {
	tb.Helper()
	raw, err := os.ReadFile(goldenPath)
	if err != nil {
		tb.Fatalf("read %s: %v", goldenPath, err)
	}
	var f goldenFile
	if err := json.Unmarshal(raw, &f); err != nil {
		tb.Fatalf("parse %s: %v", goldenPath, err)
	}
	if len(f.Cases) == 0 {
		tb.Fatalf("%s has no cases", goldenPath)
	}
	return f
}

// recordedChooser answers Choose with a recorded raw answer, so planChooser's own gates
// (an offered option, supported by the profile) run on it exactly as in production.
type recordedChooser struct{ raw string }

func (recordedChooser) Plan(context.Context, []Field, Profile) ([]Fill, error) {
	return nil, nil
}

func (r recordedChooser) Choose(context.Context, Field, []string, Profile) (string, error) {
	return parseChoice(r.raw)
}

// scoreGolden runs one case's raw model answer through the production post-processing and
// scores it. An answer the parser rejects scores 0 and returns the parse error.
func scoreGolden(c goldenCase, raw string) (evalkit.Case, error) {
	out := evalkit.Case{Name: c.Name}
	switch c.Kind {
	case "choose":
		choice, _, err := planChooser(recordedChooser{raw}, c.Profile)(context.Background(), *c.Question, c.Options)
		if err != nil {
			return out, err
		}
		out.Add("choice", evalkit.Exact(c.Expect.Choice, choice))
	case "plan":
		planned, err := parsePlan(raw)
		if err != nil {
			return out, err
		}
		typed, widgets := splitByKind(c.Fields, planned)
		typed = groundedIn(c.Profile, typed)

		written := map[string]string{}
		for _, fill := range typed {
			if _, dup := written[fill.Label]; !dup {
				written[fill.Label] = fill.Value
			}
		}
		driven := make([]string, 0, len(widgets))
		for _, w := range widgets {
			driven = append(driven, w.Label)
		}
		for label, want := range c.Expect.Fills {
			out.Add("fill:"+label, evalkit.Exact(want, written[label]))
		}
		for _, label := range c.Expect.LeftOut {
			_, wrote := written[label]
			out.Add("left_out:"+label, b2f(!wrote && !contains(driven, label)))
		}
		if len(c.Expect.Widgets) > 0 {
			out.Add("widgets", evalkit.Set(c.Expect.Widgets, driven))
		}
	default:
		panic("golden: unknown case kind " + c.Kind)
	}
	return out, nil
}

func b2f(ok bool) float64 {
	if ok {
		return 1
	}
	return 0
}

func contains(list []string, v string) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}

// TestGolden_RecordedAnswers is the offline gate: every recorded answer must parse and
// still earn its recorded score through the production gates.
func TestGolden_RecordedAnswers(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range loadGolden(t).Cases {
		t.Run(c.Name, func(t *testing.T) {
			if seen[c.Name] {
				t.Fatalf("duplicate case name %q", c.Name)
			}
			seen[c.Name] = true

			got, err := scoreGolden(c, c.Recorded)
			if err != nil {
				t.Fatalf("recorded answer no longer parses: %v\nanswer: %s", err, c.Recorded)
			}
			if got.Score() < c.Floor {
				t.Errorf("score %.3f fell below the recorded floor %.3f; misses: %v",
					got.Score(), c.Floor, got.Misses())
			}
		})
	}
}

// tooWeak reports whether a trivial answer (an empty plan, or a declined choice) reaches the
// case's floor, so the case could not catch a regression. The live recorder uses it to refuse
// a recording that would leave TestGolden_ScoringHasTeeth failing.
func tooWeak(c goldenCase) bool {
	switch {
	case c.Kind == "plan" && (len(c.Expect.Fills) > 0 || len(c.Expect.Widgets) > 0):
		got, _ := scoreGolden(c, `{"fills":[]}`)
		return got.Score() >= c.Floor
	case c.Kind == "choose" && c.Expect.Choice != "":
		got, _ := scoreGolden(c, `{"choice":""}`)
		return got.Score() >= c.Floor
	}
	return false
}

// TestGolden_ScoringHasTeeth guards the eval itself: an answer that writes nothing must
// not reach any plan case's floor unless the case expects nothing to be written, and a
// declining answer must not satisfy a choose case that expects an option.
func TestGolden_ScoringHasTeeth(t *testing.T) {
	for _, c := range loadGolden(t).Cases {
		if tooWeak(c) {
			t.Errorf("%s: a trivial answer reaches the floor %.2f; the case is too weak", c.Name, c.Floor)
		}
	}
}
