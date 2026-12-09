package ats

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/strelov1/freehire/internal/dict/vocab"
	"github.com/strelov1/freehire/internal/ingest/sources/kit"
)

// The board adapters decode a third-party JSON body and map it into kit.Job. The body is
// untrusted, so whatever it holds Fetch must not panic, must be deterministic, and must only
// emit structured facets from freehire's controlled vocabularies.

var fuzzFetchSeeds = map[string][]string{
	"lever": {
		`[]`, `null`, `[{}]`,
		`[{"id":"abc-123","text":"Backend Engineer","hostedUrl":"https://jobs.lever.co/lever/abc-123","createdAt":1705312800000,"categories":{"location":"Remote","commitment":"Full-Time"},"workplaceType":"hybrid","description":"<p>Write Go.</p><script>x()</script>","salaryRange":{"min":35.22,"max":50,"currency":"USD","interval":"per-hour-wage"}}]`,
		`[{"id":"x","text":"T","createdAt":-9223372036854775808,"salaryRange":{"min":-1,"max":1e308,"interval":"per-year-salary"}}]`,
	},
	"greenhouse": {
		`{"jobs":[]}`, `{}`, `{"jobs":[{}]}`,
		`{"jobs":[{"id":123,"title":"Senior Go Developer","absolute_url":"https://boards.greenhouse.io/gitlab/jobs/123","updated_at":"2024-01-15T10:00:00Z","location":{"name":"Remote - US"},"content":"&lt;h2&gt;Role&lt;/h2&gt;&lt;script&gt;x()&lt;/script&gt;"}]}`,
		`{"jobs":[{"id":-1,"pay_input_ranges":[{"min_cents":-5,"max_cents":9223372036854775807,"currency_type":"USD"}]}]}`,
	},
	"ashby": {
		`{"jobs":[]}`, `{}`, `{"jobs":[{}]}`,
		`{"jobs":[{"id":"job-uuid","title":"Engineer","location":"Remote","jobUrl":"https://jobs.ashbyhq.com/a/job-uuid","publishedAt":"2024-01-15T10:00:00Z","descriptionHtml":"<p>Hi</p><script>x()</script>","isRemote":true,"workplaceType":"Hybrid","employmentType":"FullTime","department":"Eng"}]}`,
		`{"jobs":[{"id":"x","compensation":{"summaryComponents":[{"compensationType":"Salary","interval":"1 YEAR","minValue":-3,"maxValue":1e300,"currencyCode":"USD"}]}}]}`,
	},
	"recruitee": {
		`{"offers":[]}`, `{}`, `{"offers":[{}]}`,
		`{"offers":[{"id":1,"title":"Dev","careers_url":"https://a.recruitee.com/o/dev","location":"Berlin","created_at":"2024-01-15 10:00:00 UTC","remote":true,"hybrid":true,"description":"<p>d</p><script>x()</script>","requirements":"<ul><li>Go</li></ul>","employment_type_code":"fulltime","department":"Eng","salary":{"min":"-5","max":"100000","period":"year","currency":"EUR"}}]}`,
	},
}

func fuzzFetchAdapters() map[string]func(kit.JSONGetter) kit.Source {
	return map[string]func(kit.JSONGetter) kit.Source{
		"lever": NewLever, "greenhouse": NewGreenhouse, "ashby": NewAshby, "recruitee": NewRecruitee,
	}
}

func fetchBody(adapter func(kit.JSONGetter) kit.Source, body string) ([]kit.Job, error) {
	return adapter(&fakeHTTP{body: body}).Fetch(context.Background(), kit.CompanyEntry{Company: "Acme", Board: "acme"})
}

func oneOf(v string, allowed []string) bool { return v == "" || slices.Contains(allowed, v) }

// assertJobsWellFormed states what every adapter promises about the jobs it yields, however
// hostile the listing it read.
func assertJobsWellFormed(t tb, jobs []kit.Job) {
	t.Helper()
	for i, j := range jobs {
		if j.Company != "Acme" {
			t.Errorf("job %d: Company = %q, want the configured company", i, j.Company)
		}
		if strings.Contains(strings.ToLower(j.Description), "<script") {
			t.Errorf("job %d: description kept a script tag: %q", i, j.Description)
		}
		if j.SalaryMin != nil && *j.SalaryMin <= 0 || j.SalaryMax != nil && *j.SalaryMax <= 0 {
			t.Errorf("job %d: non-positive salary bound %v..%v", i, j.SalaryMin, j.SalaryMax)
		}
		if (j.SalaryMin != nil || j.SalaryMax != nil) && !kit.IsSalaryPeriod(j.SalaryPeriod) {
			t.Errorf("job %d: salary set with period %q outside the vocabulary", i, j.SalaryPeriod)
		}
		if !oneOf(j.WorkMode, vocab.WorkModeValues) {
			t.Errorf("job %d: WorkMode %q outside the vocabulary", i, j.WorkMode)
		}
		if !oneOf(j.EmploymentType, vocab.EmploymentTypeValues) {
			t.Errorf("job %d: EmploymentType %q outside the vocabulary", i, j.EmploymentType)
		}
		if !oneOf(j.Seniority, vocab.SeniorityValues) {
			t.Errorf("job %d: Seniority %q outside the vocabulary", i, j.Seniority)
		}
	}
}

func checkFetchBody(t tb, adapter func(kit.JSONGetter) kit.Source, body string) {
	t.Helper()
	jobs, err := fetchBody(adapter, body)
	if err != nil {
		if jobs != nil {
			t.Errorf("Fetch returned jobs together with an error: %v", err)
		}
		return
	}
	again, err2 := fetchBody(adapter, body)
	if err2 != nil || !reflect.DeepEqual(jobs, again) {
		t.Errorf("Fetch is not deterministic for %q", body)
	}
	assertJobsWellFormed(t, jobs)
}

func fuzzAdapter(f *testing.F, name string) {
	f.Helper()
	adapter := fuzzFetchAdapters()[name]
	for _, s := range fuzzFetchSeeds[name] {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, body string) { checkFetchBody(t, adapter, body) })
}

func FuzzLeverFetch(f *testing.F)      { fuzzAdapter(f, "lever") }
func FuzzGreenhouseFetch(f *testing.F) { fuzzAdapter(f, "greenhouse") }
func FuzzAshbyFetch(f *testing.F)      { fuzzAdapter(f, "ashby") }
func FuzzRecruiteeFetch(f *testing.F)  { fuzzAdapter(f, "recruitee") }

// A listing of n well-formed postings yields exactly n jobs, each carrying the posting's own
// id and title: the adapters map, they do not filter or invent.
func TestFetchKeepsEveryPostingProperty(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(0, 8).Draw(t, "n")
		ids := rapid.SliceOfNDistinct(rapid.StringMatching(`[a-z0-9-]{1,12}`), n, n, rapid.ID[string]).Draw(t, "ids")
		title := rapid.StringMatching(`[A-Za-z ]{1,20}`).Draw(t, "title")

		var lever, ashby strings.Builder
		lever.WriteString("[")
		ashby.WriteString(`{"jobs":[`)
		for i, id := range ids {
			if i > 0 {
				lever.WriteString(",")
				ashby.WriteString(",")
			}
			lever.WriteString(`{"id":"` + id + `","text":"` + title + `"}`)
			ashby.WriteString(`{"id":"` + id + `","title":"` + title + `"}`)
		}
		lever.WriteString("]")
		ashby.WriteString("]}")

		for name, body := range map[string]string{"lever": lever.String(), "ashby": ashby.String()} {
			jobs, err := fetchBody(fuzzFetchAdapters()[name], body)
			if err != nil {
				t.Fatalf("%s: Fetch: %v", name, err)
			}
			if len(jobs) != n {
				t.Fatalf("%s: got %d jobs for %d postings", name, len(jobs), n)
			}
			for i, j := range jobs {
				if j.ExternalID != ids[i] || j.Title != title {
					t.Fatalf("%s: job %d = (%q, %q), want (%q, %q)", name, i, j.ExternalID, j.Title, ids[i], title)
				}
			}
		}
	})
}

// Arbitrary text, not just seeds, never breaks the invariants.
func TestFetchArbitraryBodyProperty(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		body := rapid.String().Draw(t, "body")
		for _, adapter := range fuzzFetchAdapters() {
			checkFetchBody(t, adapter, body)
		}
	})
}

// tb is the slice of testing.TB that *testing.T and *rapid.T share, so one checker serves both
// the fuzz targets and the property tests.
type tb interface {
	Helper()
	Errorf(format string, args ...any)
	Fatalf(format string, args ...any)
}
