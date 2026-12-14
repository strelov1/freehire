package search

import (
	"fmt"
	"net/url"
	"slices"
	"testing"
)

func TestUnknownParams_SuggestsThePluralFacetName(t *testing.T) {
	// The observed failure: a caller reaches for the singular `country`, the
	// filter reads `countries`, and the query silently widens to the whole
	// catalogue.
	got := UnknownParams(url.Values{"country": {"it"}}, nil)

	if len(got) != 1 {
		t.Fatalf("UnknownParams = %#v, want exactly one entry", got)
	}
	if got[0].Param != "country" {
		t.Errorf("Param = %q, want country", got[0].Param)
	}
	if got[0].DidYouMean != "countries" {
		t.Errorf("DidYouMean = %q, want countries", got[0].DidYouMean)
	}
}

func TestUnknownParams_AcceptsTheFilterVocabulary(t *testing.T) {
	// Every facet, both facet conventions, and the scalar filters are read by
	// FilterFromValues, so none of them may be reported as ignored.
	v := url.Values{
		"countries":            {"it"},
		"skills_exclude":       {"python"},
		"seniority_mode":       {"and"},
		"visa_sponsorship":     {"true"},
		"salary_min":           {"1000"},
		"salary_max":           {"9000"},
		"experience_years_min": {"3"},
		"experience_years_max": {"8"},
		"posted_within_days":   {"7"},

		"experience_include_unspecified": {"true"},
		"seniority_include_unspecified":  {"true"},
	}

	if got := UnknownParams(v, nil); len(got) != 0 {
		t.Errorf("UnknownParams = %#v, want none", got)
	}
}

func TestUnknownParams_AcceptsTheCallersOwnParams(t *testing.T) {
	// Transport params (pagination, sort, response format) belong to the
	// handler, not to the filter vocabulary, so the caller declares them.
	v := url.Values{"q": {"go"}, "limit": {"10"}}

	if got := UnknownParams(v, []string{"q", "limit"}); len(got) != 0 {
		t.Errorf("UnknownParams = %#v, want none", got)
	}
}

func TestUnknownParams_ReportsAStrangerWithoutGuessing(t *testing.T) {
	// A param that resembles nothing in the vocabulary is still reported — the
	// caller learns it was ignored — but gets no invented suggestion.
	got := UnknownParams(url.Values{"utm_source": {"newsletter"}}, nil)

	if len(got) != 1 {
		t.Fatalf("UnknownParams = %#v, want exactly one entry", got)
	}
	if got[0].DidYouMean != "" {
		t.Errorf("DidYouMean = %q, want empty", got[0].DidYouMean)
	}
}

func TestScalarFilters_EachOneStillNarrowsAQuery(t *testing.T) {
	// scalarFilters is a hand-kept list, and UnknownParams trusts it: a name left
	// on it after its filter was removed would quietly vouch for a param nothing
	// reads. Each entry must still produce a filter fragment on its own.
	samples := map[string]string{
		"visa_sponsorship":     "true",
		"salary_min":           "1000",
		"salary_max":           "9000",
		"experience_years_min": "3",
		"experience_years_max": "8",
		"posted_within_days":   "7",
		"open_within_days":     "7",
		ApplyQuestionsMaxParam: "3",
		HoursPerWeekMinParam:   "10",
		HoursPerWeekMaxParam:   "20",
	}

	for _, param := range scalarFilters {
		sample, ok := samples[param]
		if !ok {
			t.Errorf("scalarFilters lists %q with no sample value here — add one", param)
			continue
		}
		if filter := FilterFromValues(url.Values{param: {sample}}); filter == nil {
			t.Errorf("%s=%s produced no filter, but scalarFilters claims it is read", param, sample)
		}
	}
}

func TestActiveFilterParams_ReportsOnlyTheRecognizedOnes(t *testing.T) {
	v := url.Values{"work_mode": {"remote"}, "salary_min": {"1000"}, "bogus": {"1"}}

	got := ActiveFilterParams(v)

	if len(got) != 2 {
		t.Fatalf("ActiveFilterParams = %#v, want exactly two entries", got)
	}
	if got[0].Param != "salary_min" || got[1].Param != "work_mode" {
		t.Errorf("order = %q, %q; want salary_min, work_mode", got[0].Param, got[1].Param)
	}
	for _, p := range got {
		if p.DidYouMean != "" {
			t.Errorf("Param %q: DidYouMean = %q, want empty — already-recognized vocabulary", p.Param, p.DidYouMean)
		}
	}
}

func TestActiveFilterParams_EmptyValuesReportsNothing(t *testing.T) {
	if got := ActiveFilterParams(url.Values{}); len(got) != 0 {
		t.Errorf("ActiveFilterParams(empty) = %#v, want none", got)
	}
}

func TestUnknownParams_OrdersReportDeterministically(t *testing.T) {
	// Map iteration must not leak into the response: two ignored params always
	// come back in the same order.
	v := url.Values{"zebra": {"1"}, "alpha": {"2"}}

	got := UnknownParams(v, nil)
	if len(got) != 2 {
		t.Fatalf("UnknownParams = %#v, want two entries", got)
	}
	if got[0].Param != "alpha" || got[1].Param != "zebra" {
		t.Errorf("order = %q, %q; want alpha, zebra", got[0].Param, got[1].Param)
	}
}

func TestUnknownParams_SkipsTheEmptyName(t *testing.T) {
	// "?=value" parses to a param whose name is the empty string. Reporting it
	// tells the caller nothing — there is no name to correct.
	v, err := url.ParseQuery("=value&countries=it")
	if err != nil {
		t.Fatalf("ParseQuery: %v", err)
	}

	if got := UnknownParams(v, nil); len(got) != 0 {
		t.Errorf("UnknownParams = %#v, want none", got)
	}
}

func TestUnknownParams_CapsTheReport(t *testing.T) {
	// These endpoints are public and unauthenticated, and every reported param
	// is echoed back into the response body. Without a cap a hostile query turns
	// each junk param into response bytes; with one, a real mistake (a param or
	// three) is still reported in full.
	flood := url.Values{}
	for i := range 200 {
		flood[fmt.Sprintf("junk%03d", i)] = []string{"x"}
	}

	got := UnknownParams(flood, nil)
	if len(got) != maxUnknownParamsReported {
		t.Fatalf("len = %d, want it capped at %d", len(got), maxUnknownParamsReported)
	}
	// The cap keeps the sorted order rather than an arbitrary slice of the map.
	if got[0].Param != "junk000" {
		t.Errorf("first = %q, want junk000 — the cap must apply after sorting", got[0].Param)
	}
}

func TestUnknownParams_SuggestsThroughFacetModifiers(t *testing.T) {
	// The number mistake survives the `_exclude` / `_mode` conventions, so the
	// suggestion has to as well: the facet name is pluralized inside the key,
	// not at its end.
	cases := map[string]string{
		"country_exclude": "countries_exclude",
		"country_mode":    "countries_mode",
		"region_exclude":  "regions_exclude",
	}

	for param, want := range cases {
		got := UnknownParams(url.Values{param: {"x"}}, nil)
		if len(got) != 1 {
			t.Fatalf("UnknownParams(%s) = %#v, want one entry", param, got)
		}
		if got[0].DidYouMean != want {
			t.Errorf("DidYouMean for %s = %q, want %q", param, got[0].DidYouMean, want)
		}
	}
}

func TestQFieldsFromValues_AbsentRestrictsNothing(t *testing.T) {
	fields, ignored := QFieldsFromValues(url.Values{})
	if fields != nil {
		t.Errorf("fields = %v, want nil", fields)
	}
	if ignored != nil {
		t.Errorf("ignored = %v, want nil", ignored)
	}
}

func TestQFieldsFromValues_SingleRecognizedField(t *testing.T) {
	fields, ignored := QFieldsFromValues(url.Values{"q_fields": {"title"}})
	if !slices.Equal(fields, []string{"title"}) {
		t.Errorf("fields = %v, want [title]", fields)
	}
	if ignored != nil {
		t.Errorf("ignored = %v, want nil", ignored)
	}
}

func TestQFieldsFromValues_MultipleFieldsComeBackInCanonicalOrder(t *testing.T) {
	// The caller wrote "company,title" — Meilisearch's ranking is sensitive to
	// attribute order, so a caller-controlled order would make identical
	// restrictions rank differently for no reason a caller could predict.
	fields, ignored := QFieldsFromValues(url.Values{"q_fields": {"company,title"}})
	if !slices.Equal(fields, []string{"title", "company"}) {
		t.Errorf("fields = %v, want [title company] regardless of the requested order", fields)
	}
	if ignored != nil {
		t.Errorf("ignored = %v, want nil", ignored)
	}
}

func TestQFieldsFromValues_RepeatedKeyIsTheSameAsCommaJoined(t *testing.T) {
	// Every other facet resolves a repeated key the same as a comma-joined value
	// (splitFacetValues); q_fields must not be a silent exception that keeps only
	// the first occurrence.
	fields, ignored := QFieldsFromValues(url.Values{"q_fields": {"company", "title"}})
	if !slices.Equal(fields, []string{"title", "company"}) {
		t.Errorf("fields = %v, want [title company] from a repeated key", fields)
	}
	if ignored != nil {
		t.Errorf("ignored = %v, want nil", ignored)
	}
}

func TestQFieldsFromValues_UnrecognizedFieldIsReportedAndAppliesNoRestriction(t *testing.T) {
	fields, ignored := QFieldsFromValues(url.Values{"q_fields": {"salary"}})
	if fields != nil {
		t.Errorf("fields = %v, want nil — an unrecognized value must not restrict", fields)
	}
	if len(ignored) != 1 || ignored[0].Param != "q_fields" {
		t.Errorf("ignored = %v, want one entry naming q_fields", ignored)
	}
}

func TestQFieldsFromValues_OneBadValueInARepeatedKeyInvalidatesTheWholeValue(t *testing.T) {
	fields, ignored := QFieldsFromValues(url.Values{"q_fields": {"title", "salary"}})
	if fields != nil {
		t.Errorf("fields = %v, want nil — one bad value in a repeated key still drops the whole value", fields)
	}
	if len(ignored) != 1 || ignored[0].Param != "q_fields" {
		t.Errorf("ignored = %v, want one entry naming q_fields", ignored)
	}
}

func TestQFieldsFromValues_TrailingCommaIsTolerated(t *testing.T) {
	// Same tolerance splitFacetValues gives every ordinary facet: a stray comma
	// fragment is dropped, not treated as a named (and therefore unrecognized) field.
	fields, ignored := QFieldsFromValues(url.Values{"q_fields": {"title,"}})
	if !slices.Equal(fields, []string{"title"}) {
		t.Errorf("fields = %v, want [title]", fields)
	}
	if ignored != nil {
		t.Errorf("ignored = %v, want nil", ignored)
	}
}

func TestQFieldsFromValues_OneBadNameInvalidatesTheWholeValue(t *testing.T) {
	// A caller who mistypes one of several names must not get a silently
	// narrower-than-intended search on the names that happened to be valid.
	fields, ignored := QFieldsFromValues(url.Values{"q_fields": {"title,salary"}})
	if fields != nil {
		t.Errorf("fields = %v, want nil — one bad name drops the whole value", fields)
	}
	if len(ignored) != 1 || ignored[0].Param != "q_fields" {
		t.Errorf("ignored = %v, want one entry naming q_fields", ignored)
	}
}

func TestUnknownCompanyParams(t *testing.T) {
	// Companies filter on their own vocabulary, so the jobs facets are NOT
	// known here — `seniority=senior` does nothing on a company search and has
	// to say so. Nor does this filter support the `_exclude` / `_mode`
	// conventions, which the jobs filter does.
	v := url.Values{
		"collections":     {"yc"},
		"regions_exclude": {"eu"},
		"seniority":       {"senior"},
		"country":         {"it"},
		"q":               {"acme"},
	}

	got := UnknownCompanyParams(v, []string{"q"})

	var names []string
	for _, p := range got {
		names = append(names, p.Param)
	}
	want := []string{"country", "regions_exclude", "seniority"}
	if !slices.Equal(names, want) {
		t.Fatalf("ignored = %v, want %v", names, want)
	}
	if got[0].DidYouMean != "countries" {
		t.Errorf("DidYouMean for country = %q, want countries", got[0].DidYouMean)
	}
}

func TestCompanyFacetParams_MatchesTheFilterVocabulary(t *testing.T) {
	// UnknownCompanyParams trusts companyFacets to be the whole vocabulary. If a
	// facet were added to the filter and not here, it would be reported as
	// ignored while quietly working.
	for _, f := range companyFacets {
		if got := UnknownCompanyParams(url.Values{f.param: {"x"}}, nil); len(got) != 0 {
			t.Errorf("facet %q reported as ignored: %#v", f.param, got)
		}
	}
}

// A saved search or a shared link still carrying the retired facet must SAY the filter
// was dropped rather than quietly widening. `role` was a cross-product of `category` and
// `seniority`; both remain, and a stale link naming the product now reads as ignored.
func TestUnknownParams_ReportsTheRetiredRoleFacet(t *testing.T) {
	v := url.Values{
		"role":         {"senior_backend"},
		"role_exclude": {"qa"},
		"role_mode":    {"and"},
	}

	got := UnknownParams(v, nil)
	if len(got) != 3 {
		t.Fatalf("UnknownParams = %#v, want all three reported", got)
	}
	for _, p := range got {
		if p.DidYouMean != "" {
			t.Errorf("%s suggested %q — there is no near-miss to point at, the facet is gone",
				p.Param, p.DidYouMean)
		}
	}
}

// role_type is a DIFFERENT facet — whether the posting manages people — and it stays.
// The two names differ by a suffix, which is exactly the shape a careless removal takes
// with it.
func TestUnknownParams_KeepsRoleTypeWhenRoleGoes(t *testing.T) {
	v := url.Values{
		"role_type":         {"people_manager"},
		"role_type_exclude": {"people_manager"},
		"role_type_mode":    {"or"},
	}

	if got := UnknownParams(v, nil); len(got) != 0 {
		t.Errorf("UnknownParams = %#v, want none — role_type is its own facet", got)
	}
}

func TestQFieldsFromValues_DescriptionSearchesItsPlainText(t *testing.T) {
	fields, ignored := QFieldsFromValues(url.Values{"q_fields": {"description,title"}})
	if !slices.Equal(fields, []string{"title", descriptionTextField}) {
		t.Errorf("fields = %v, want [title %s]", fields, descriptionTextField)
	}
	if ignored != nil {
		t.Errorf("ignored = %v, want nil", ignored)
	}
}
