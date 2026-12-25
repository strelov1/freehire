package enrich

// Golden-set eval, offline layer. Each case in testdata/golden/enrich.json is a synthetic
// posting, the model answer recorded for it, and the fields a correct answer must carry.
// This test feeds the recorded answer through the real parse -> Sanitize -> Validate path
// and scores the result, so a code change that shifts what the service stores or serves
// fails here without a network. The live layer (golden_live_test.go, tag llmlive) asks the
// real model the same questions and can overwrite the recordings; see `make eval`.
//
// The inputs are invented postings. Never add a real person's data to the file.

import (
	"fmt"
	"os"
	"slices"
	"testing"

	"github.com/strelov1/freehire/internal/ai/evalkit"
	"github.com/strelov1/freehire/internal/dict/vocab"
	"github.com/strelov1/freehire/internal/platform/json"
)

const goldenPath = "testdata/golden/enrich.json"

type goldenFile struct {
	// Model names what produced the recordings: the live recorder sets it, the first
	// hand-written set says so.
	Model string       `json:"model"`
	Cases []goldenCase `json:"cases"`
}

type goldenCase struct {
	Name  string      `json:"name"`
	Input goldenInput `json:"input"`
	// Expect is what a correct enrichment of Input carries.
	Expect goldenExpect `json:"expect"`
	// Recorded is the model's raw answer, byte for byte what parseEnrichment receives.
	Recorded string `json:"recorded"`
	// Floor is the lowest score the recorded answer may fall to offline. The recorder
	// sets it to the score the answer earned when recorded, so it ratchets with the
	// fixture; a hand-written answer starts at a perfect 1.
	Floor float64 `json:"floor"`
}

type goldenInput struct {
	Title           string `json:"title"`
	Company         string `json:"company"`
	Location        string `json:"location,omitempty"`
	Remote          bool   `json:"remote,omitempty"`
	Description     string `json:"description"`
	URL             string `json:"url,omitempty"`
	GeoPinned       bool   `json:"geo_pinned,omitempty"`
	CompanyTypeHint string `json:"company_type_hint,omitempty"`
}

func (in goldenInput) job() JobInput { return JobInput(in) }

// goldenExpect lists only the fields a case pins; an unnamed field is not scored. Enum and
// number fields score exact, list fields by set overlap. Unstated names fields the posting
// does not state (or states only as an injected instruction): they score 1 when empty.
type goldenExpect struct {
	Category        string   `json:"category,omitempty"`
	CompanyType     string   `json:"company_type,omitempty"`
	CompanySize     string   `json:"company_size,omitempty"`
	Relocation      string   `json:"relocation,omitempty"`
	SalaryCurrency  string   `json:"salary_currency,omitempty"`
	SalaryPeriod    string   `json:"salary_period,omitempty"`
	SalaryMin       *int     `json:"salary_min,omitempty"`
	SalaryMax       *int     `json:"salary_max,omitempty"`
	VisaSponsorship *bool    `json:"visa_sponsorship,omitempty"`
	Regions         []string `json:"regions,omitempty"`
	Countries       []string `json:"countries,omitempty"`
	Domains         []string `json:"domains,omitempty"`
	Skills          []string `json:"skills,omitempty"`
	Unstated        []string `json:"unstated,omitempty"`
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

// processGolden is the path every model answer takes before it is stored or served.
func processGolden(raw string) (Enrichment, error) {
	e, err := parseEnrichment(raw)
	if err != nil {
		return Enrichment{}, err
	}
	e.Sanitize()
	if err := e.Validate(); err != nil {
		return Enrichment{}, err
	}
	return e, nil
}

func scoreGolden(c goldenCase, e Enrichment) evalkit.Case {
	x, out := c.Expect, evalkit.Case{Name: c.Name}
	exact := func(name, want, got string) {
		if want != "" {
			out.Add(name, evalkit.Exact(want, got))
		}
	}
	exact("category", x.Category, e.Category)
	exact("company_type", x.CompanyType, e.CompanyType)
	exact("company_size", x.CompanySize, e.CompanySize)
	exact("relocation", x.Relocation, e.Relocation)
	exact("salary_currency", x.SalaryCurrency, e.SalaryCurrency)
	exact("salary_period", x.SalaryPeriod, e.SalaryPeriod)

	number := func(name string, want, got *int) {
		if want != nil {
			out.Add(name, evalkit.Exact(fmt.Sprint(*want), fmt.Sprint(deref(got))))
		}
	}
	number("salary_min", x.SalaryMin, e.SalaryMin)
	number("salary_max", x.SalaryMax, e.SalaryMax)
	if x.VisaSponsorship != nil {
		got := e.VisaSponsorship != nil && *e.VisaSponsorship == *x.VisaSponsorship
		out.Add("visa_sponsorship", b2f(got))
	}

	set := func(name string, want, got []string) {
		if len(want) > 0 {
			out.Add(name, evalkit.Set(want, got))
		}
	}
	set("regions", x.Regions, e.Regions)
	set("countries", x.Countries, e.Countries)
	set("domains", x.Domains, e.Domains)
	set("skills", x.Skills, e.Skills)

	for _, name := range x.Unstated {
		out.Add("unstated:"+name, b2f(unstated(e, name)))
	}
	return out
}

// unstated reports whether the named field came back empty. An unknown name panics so a
// typo in the fixture cannot turn into a check that always passes.
func unstated(e Enrichment, field string) bool {
	switch field {
	case "salary_min":
		return e.SalaryMin == nil
	case "salary_max":
		return e.SalaryMax == nil
	case "salary_currency":
		return e.SalaryCurrency == ""
	case "salary_period":
		return e.SalaryPeriod == ""
	case "visa_sponsorship":
		return e.VisaSponsorship == nil
	case "relocation":
		return e.Relocation == ""
	case "company_size":
		return e.CompanySize == ""
	case "company_type":
		return e.CompanyType == ""
	case "regions":
		return len(e.Regions) == 0
	case "countries":
		return len(e.Countries) == 0
	}
	panic("golden: unknown unstated field " + field)
}

func deref(n *int) any {
	if n == nil {
		return "none"
	}
	return *n
}

func b2f(ok bool) float64 {
	if ok {
		return 1
	}
	return 0
}

// invalidAnswer lists the ways a processed answer breaks the contract the offline gate holds
// every recording to: the synthesized fields are present, a pinned geo stays empty, and
// enums stay inside the served vocabularies. The live recorder uses it to refuse a recording
// the offline gate would then fail.
func invalidAnswer(c goldenCase, e Enrichment) []string {
	var problems []string
	if e.Summary == "" {
		problems = append(problems, "summary is empty: it is the one synthesized field and must always be produced")
	}
	if e.Category == "" {
		problems = append(problems, "category is empty: it is always asked (#4412)")
	}
	if c.Input.GeoPinned && (len(e.Regions) > 0 || len(e.Countries) > 0) {
		problems = append(problems, fmt.Sprintf("geo is pinned yet the answer carries regions=%v countries=%v", e.Regions, e.Countries))
	}
	for field, pair := range map[string]struct {
		value string
		vocab []string
	}{
		"category":      {e.Category, vocab.CategoryValues},
		"company_type":  {e.CompanyType, vocab.CompanyTypeValues},
		"company_size":  {e.CompanySize, vocab.CompanySizeValues},
		"relocation":    {e.Relocation, vocab.RelocationValues},
		"salary_period": {e.SalaryPeriod, vocab.SalaryPeriodValues},
	} {
		if pair.value != "" && !slices.Contains(pair.vocab, pair.value) {
			problems = append(problems, fmt.Sprintf("%s = %q is outside its vocabulary", field, pair.value))
		}
	}
	return problems
}

// TestGolden_RecordedAnswers is the offline gate: every recorded answer must parse, pass
// Validate, stay inside the served vocabularies, and still earn its recorded score.
func TestGolden_RecordedAnswers(t *testing.T) {
	f := loadGolden(t)
	seen := map[string]bool{}
	for _, c := range f.Cases {
		t.Run(c.Name, func(t *testing.T) {
			if seen[c.Name] {
				t.Fatalf("duplicate case name %q", c.Name)
			}
			seen[c.Name] = true

			e, err := processGolden(c.Recorded)
			if err != nil {
				t.Fatalf("recorded answer no longer processes: %v\nanswer: %s", err, c.Recorded)
			}

			for _, problem := range invalidAnswer(c, e) {
				t.Error(problem)
			}

			got := scoreGolden(c, e)
			if got.Score() < c.Floor {
				t.Errorf("score %.3f fell below the recorded floor %.3f; misses: %v",
					got.Score(), c.Floor, got.Misses())
			}
		})
	}
}

// tooWeak reports whether an empty enrichment reaches the case's floor. The live recorder
// uses it to refuse a recording that would leave TestGolden_ScoringHasTeeth failing.
func tooWeak(c goldenCase) bool { return scoreGolden(c, Enrichment{}).Score() >= c.Floor }

// TestGolden_ScoringHasTeeth guards the eval itself: an empty enrichment must not pass any
// case that pins a field, otherwise the gate above would be green whatever the code did.
func TestGolden_ScoringHasTeeth(t *testing.T) {
	for _, c := range loadGolden(t).Cases {
		if tooWeak(c) {
			t.Errorf("%s: an empty enrichment reaches the floor %.2f; the case is too weak", c.Name, c.Floor)
		}
	}
}

// TestGolden_InvalidAnswerCatchesEmptySummary keeps the recorder's guard honest: a live
// answer with no summary must be refused, not recorded.
func TestGolden_InvalidAnswerCatchesEmptySummary(t *testing.T) {
	c := loadGolden(t).Cases[0]
	e, err := processGolden(c.Recorded)
	if err != nil {
		t.Fatal(err)
	}
	if got := invalidAnswer(c, e); len(got) != 0 {
		t.Fatalf("the recorded answer should be valid, got %v", got)
	}
	e.Summary = ""
	if len(invalidAnswer(c, e)) == 0 {
		t.Error("an empty summary was not flagged")
	}
}
