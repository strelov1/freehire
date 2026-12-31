package mcpapp

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/strelov1/freehire/internal/dict/vocab"
	"github.com/strelov1/freehire/internal/platform/json"
)

// Every published filter, asserted one by one against the query parameter it must become.
//
// A table rather than a few spot checks because the failure this guards against is silent:
// a filter mapped to a key the search does not read is not an error anywhere — the
// parameter is simply absent, the answer comes back WIDER than asked, and the only symptom
// is a result set that looks generous. `country` for `countries` is the exact typo that has
// already passed for a real filter in this codebase.
func TestEveryPublishedFilterMapsToTheParameterSearchReads(t *testing.T) {
	yes := true
	cases := []struct {
		name  string
		input SearchInput
		param string
		want  string
	}{
		{"free text", SearchInput{Query: "go engineer"}, "q", "go engineer"},
		{"countries", SearchInput{Countries: []string{"DE", "BR"}}, "countries", "DE,BR"},
		{"cities", SearchInput{Cities: []string{"berlin"}}, "cities", "berlin"},
		{"work mode", SearchInput{WorkMode: []string{"remote", "hybrid"}}, "work_mode", "remote,hybrid"},
		{"seniority", SearchInput{Seniority: []string{"senior"}}, "seniority", "senior"},
		{"category", SearchInput{Category: []string{"backend"}}, "category", "backend"},
		{"skills", SearchInput{Skills: []string{"go"}}, "skills", "go"},
		{"employment type", SearchInput{EmploymentType: []string{"full_time"}}, "employment_type", "full_time"},
		{"salary floor", SearchInput{SalaryMin: 90000}, "salary_min", "90000"},
		{"salary currency", SearchInput{SalaryCurrency: "EUR"}, "salary_currency", "EUR"},
		{"visa sponsorship", SearchInput{VisaSponsorship: &yes}, "visa_sponsorship", "true"},
		{"english level", SearchInput{EnglishLevel: []string{"B2"}}, "english_level", "B2"},
		{"company", SearchInput{CompanySlugs: []string{"acme"}}, "company_slug", "acme"},
		{"source", SearchInput{Sources: []string{"greenhouse"}}, "source", "greenhouse"},
		{"posted within days", SearchInput{PostedWithinDays: 7}, "posted_within_days", "7"},
		{"regions", SearchInput{Regions: []string{"latam", "eu"}}, "regions", "latam,eu"},
		{"relocation", SearchInput{Relocation: []string{"supported"}}, "relocation", "supported"},
		{"excluded skills", SearchInput{ExcludeSkills: []string{"php"}}, "skills_exclude", "php"},
		{"excluded companies", SearchInput{ExcludeCompanySlugs: []string{"acme"}}, "company_slug_exclude", "acme"},
		{"all skills required", SearchInput{Skills: []string{"go", "kubernetes"}, RequireAllSkills: true}, "skills_mode", "and"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.input.QueryValues().Get(tc.param); got != tc.want {
				t.Errorf("%s = %q, want %q", tc.param, got, tc.want)
			}
		})
	}
}

func TestAnUnsetFilterBecomesNoParameterAtAll(t *testing.T) {
	// The difference between "they did not say" and "they said none". A zero value written
	// out as a parameter is an unspoken preference turned into a silent narrowing.
	values := SearchInput{Query: "go"}.QueryValues()

	for _, param := range []string{"countries", "work_mode", "salary_min", "visa_sponsorship", "posted_within_days",
		"regions", "relocation", "skills_exclude", "company_slug_exclude", "skills_mode"} {
		if _, present := values[param]; present {
			t.Errorf("%s was written out although the caller never set it", param)
		}
	}
}

func TestVisaSponsorshipFalseIsAFilterAndAbsentIsNot(t *testing.T) {
	// The reason the field is a pointer: false means "sponsorship is not needed", which is
	// a real narrowing, while absent means nothing was said.
	no := false
	if got := (SearchInput{VisaSponsorship: &no}).QueryValues().Get("visa_sponsorship"); got != "false" {
		t.Errorf("visa_sponsorship = %q, want false", got)
	}
}

func TestThePageIsBoundedAndDefaulted(t *testing.T) {
	// A model asking for 500 results would spend the turn's context on a list nobody reads.
	if limit, _ := (SearchInput{Limit: 500}).Page(); limit != maxPageSize {
		t.Errorf("limit = %d, want it capped at %d", limit, maxPageSize)
	}
	if limit, _ := (SearchInput{}).Page(); limit != defaultPageSize {
		t.Errorf("limit = %d, want the default %d", limit, defaultPageSize)
	}
	if _, offset := (SearchInput{Offset: -3}).Page(); offset != 0 {
		t.Errorf("offset = %d, want a negative offset floored at 0", offset)
	}
}

func TestACompanySearchMapsItsOwnSmallVocabulary(t *testing.T) {
	values := CompanySearchInput{Query: "acme", Countries: []string{"DE"}}.QueryValues()

	if got := values.Get("q"); got != "acme" {
		t.Errorf("q = %q, want acme", got)
	}
	if got := values.Get("countries"); got != "DE" {
		t.Errorf("countries = %q, want DE", got)
	}
}

func TestACompanySearchSendsEveryCountryItWasGiven(t *testing.T) {
	// Measured against production on 2026-09-18: the company filter took `countries=DE,BR`
	// as ONE literal value and answered zero, while DE alone answered 16,586 and BR 3,897.
	// The search core now splits, so both codes must actually reach it.
	if got := (CompanySearchInput{Countries: []string{"DE", "BR"}}).QueryValues().Get("countries"); got != "DE,BR" {
		t.Errorf("countries = %q, want both codes", got)
	}
}

// TestSeniorityDescriptionNamesEveryLevel holds the hand-typed `jsonschema` description on
// SearchInput.Seniority against the real vocabulary.
//
// That tag is a DESCRIPTION, not an enum, so a level missing from it is still accepted by
// the code and simply invisible to the agent reading the tool schema. There is no error to
// see: the agent never asks for the level, gets no results it did not ask for, and nothing
// is logged. `c_level` sat unlisted that way — the app's MCP tool advertised seven of our
// eight levels, so an agent could not ask for executive roles through it at all.
//
// Walking vocab.SeniorityValues is the point, the same as internal/api/ojcp's guards: a
// test that retyped the list would only agree with the tag that retyped it.
func TestSeniorityDescriptionNamesEveryLevel(t *testing.T) {
	assertDescriptionNamesEvery(t, "Seniority", vocab.SeniorityValues)
}

func TestRegionsDescriptionNamesEveryRegion(t *testing.T) {
	assertDescriptionNamesEvery(t, "Regions", vocab.RegionValues)
}

// assertDescriptionNamesEvery holds a closed facet's jsonschema description to its whole
// vocabulary. It is a description, not an enum, so a value missing from it is still accepted
// — and invisible to the agent reading the schema, which is how `c_level` went unaskable.
func assertDescriptionNamesEvery(t *testing.T, fieldName string, vocabulary []string) {
	t.Helper()
	field, ok := reflect.TypeOf(SearchInput{}).FieldByName(fieldName)
	if !ok {
		t.Fatalf("SearchInput has no %s field: this guard is pointed at the wrong name", fieldName)
	}

	described := map[string]bool{}
	tag := field.Tag.Get("jsonschema")
	for _, token := range strings.Split(strings.TrimPrefix(tag, "any of "), ",") {
		described[strings.TrimSpace(token)] = true
	}

	for _, value := range vocabulary {
		if !described[value] {
			t.Errorf("%q is missing from %s's jsonschema description %q: the code still accepts "+
				"it, but an agent reading the tool schema cannot know to ask for it", value, fieldName, tag)
		}
	}
}

func TestRequiringAllSkillsWithNoSkillsNamedNarrowsNothing(t *testing.T) {
	// skills_mode=and with no skills is not a filter on anything, so it is not written: a
	// parameter that means nothing on its own is noise in every log line after it.
	if _, present := (SearchInput{RequireAllSkills: true}).QueryValues()["skills_mode"]; present {
		t.Error("skills_mode was written with no skills to apply it to")
	}
}

func TestAStringListReadsAJSONArrayStringAsThatList(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want []string
	}{
		{"array", `["US","DE"]`, []string{"US", "DE"}},
		{"one-item array string", `"[\"US\"]"`, []string{"US"}},
		{"two-item array string", `"[\"US\",\"DE\"]"`, []string{"US", "DE"}},
		{"array string with surrounding whitespace", `"  [\"US\", \"DE\"]\n"`, []string{"US", "DE"}},
		{"empty array string", `"[]"`, []string{}},
		{"bare value", `"US"`, []string{"US"}},
		{"null", `null`, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got CompanySearchInput
			if err := json.Unmarshal([]byte(`{"countries":`+tc.raw+`}`), &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual([]string(got.Countries), tc.want) && len(got.Countries)+len(tc.want) != 0 {
				t.Errorf("countries = %#v, want %#v", got.Countries, tc.want)
			}
		})
	}

	var absent CompanySearchInput
	if err := json.Unmarshal([]byte(`{}`), &absent); err != nil || len(absent.Countries) != 0 {
		t.Errorf("absent field = %#v, %v, want empty", absent.Countries, err)
	}
}

func TestAJSONArrayStringFiltersLikeTheArray(t *testing.T) {
	for raw, want := range map[string]string{
		`"[\"US\"]"`:        "US",
		`"[\"US\",\"DE\"]"`: "US,DE",
	} {
		var in SearchInput
		if err := json.Unmarshal([]byte(`{"countries":`+raw+`}`), &in); err != nil {
			t.Fatal(err)
		}
		if got := in.QueryValues().Get("countries"); got != want {
			t.Errorf("countries from %s = %q, want %q", raw, got, want)
		}
	}
}

func TestAMalformedJSONArrayStringIsRefused(t *testing.T) {
	for _, raw := range []string{`"[\"US\""`, `"[1,2]"`, `"[\"US\",2]"`, `"[{\"a\":1}]"`} {
		var in SearchInput
		err := json.Unmarshal([]byte(`{"countries":`+raw+`}`), &in)
		if err == nil {
			t.Errorf("%s was accepted as %#v", raw, in.Countries)
			continue
		}
		if !strings.Contains(err.Error(), "array of strings") {
			t.Errorf("%s: error %q does not say an array of strings is expected", raw, err)
		}
	}
}

func TestSlugsGivenAsAJSONArrayStringReachTheOpenCheck(t *testing.T) {
	var asked []string
	r := readerThatFinds(t)
	inner := r.checkJobsOpen
	r.checkJobsOpen = func(ctx context.Context, s []string) ([]JobOpenState, error) {
		asked = s
		return inner(ctx, s)
	}

	var got JobsOpenResult
	callJSON(t, connect(t, r), toolCheckJobsOpen, map[string]any{"slugs": `["a-1","b-2"]`}, &got)

	if !reflect.DeepEqual(asked, []string{"a-1", "b-2"}) || len(got.Jobs) != 2 {
		t.Errorf("reader asked about %v and answered %d, want the two real slugs", asked, len(got.Jobs))
	}
}

func TestAMalformedArrayStringReachesTheCallerAsAnActionableError(t *testing.T) {
	res, err := connect(t, readerThatFinds(t)).CallTool(t.Context(),
		&mcp.CallToolParams{Name: toolCheckJobsOpen, Arguments: map[string]any{"slugs": `["a-1"`}})
	msg := ""
	if err != nil {
		msg = err.Error()
	} else if res.IsError {
		for _, c := range res.Content {
			if text, ok := c.(*mcp.TextContent); ok {
				msg += text.Text
			}
		}
	}
	if !strings.Contains(msg, "array of strings") {
		t.Errorf("caller saw %q, want it to ask for an array of strings", msg)
	}
}

func TestAJSONArrayStringWithANullItemIsRefused(t *testing.T) {
	for _, raw := range []string{`"[null]"`, `"[\"US\",null]"`} {
		var in SearchInput
		if err := json.Unmarshal([]byte(`{"countries":`+raw+`}`), &in); err == nil {
			t.Errorf("%s was accepted as %#v", raw, in.Countries)
		}
	}
}
