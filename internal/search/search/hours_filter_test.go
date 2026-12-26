package search

import (
	"net/url"
	"reflect"
	"slices"
	"testing"

	"github.com/strelov1/freehire/internal/platform/json"

	"github.com/strelov1/freehire/internal/job/jobview"
	"github.com/strelov1/freehire/internal/search/facetidx"
)

func TestFilterFromValues_HoursPerWeek(t *testing.T) {
	// normalizeGroups sorts each group, so the parenthesised arm comes first.
	floor := []string{"(hours_per_week_max NOT EXISTS AND hours_per_week_min EXISTS)", "hours_per_week_max >= 10"}
	ceiling := []string{"(hours_per_week_min NOT EXISTS AND hours_per_week_max EXISTS)", "hours_per_week_min <= 20"}
	tests := []struct {
		query string
		want  [][]string
	}{
		{"hours_per_week_min=10", [][]string{floor}},
		{"hours_per_week_max=20", [][]string{ceiling}},
		{"hours_per_week_min=10&hours_per_week_max=20", [][]string{floor, ceiling}},
		{"hours_per_week_min=+10+", [][]string{floor}},
		{"hours_per_week_min=abc", nil},
		{"hours_per_week_max=-5", nil},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			v, err := url.ParseQuery(tt.query)
			if err != nil {
				t.Fatalf("ParseQuery: %v", err)
			}
			got := normalizeGroups(t, FilterFromValues(v))
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("filter = %v, want %v", got, tt.want)
			}
		})
	}
}

// A dropped bound is named, not silently widened into the whole catalogue.
func TestIgnoredValues_NamesABadHoursBound(t *testing.T) {
	got := IgnoredValues(url.Values{HoursPerWeekMinParam: {"twenty"}, HoursPerWeekMaxParam: {"20"}})
	if _, ok := got[HoursPerWeekMinParam]; !ok {
		t.Errorf("IgnoredValues = %v, want %s named", got, HoursPerWeekMinParam)
	}
	if _, ok := got[HoursPerWeekMaxParam]; ok {
		t.Errorf("IgnoredValues = %v, a valid %s must not be named", got, HoursPerWeekMaxParam)
	}
}

// The filter reads the pair as a range that must overlap the requested one, evaluated by
// facetd's engine over documents built from the wire shape: a ceiling-only posting is open
// below, a floor-only one open above, and a posting stating no figure never matches.
func TestHoursPerWeekFilter_MatchesOverlappingRanges(t *testing.T) {
	n := func(v int) *int { return &v }
	postings := map[string][2]*int{
		"twenty":     {n(20), n(20)},
		"fifteen-25": {n(15), n(25)},
		"up-to-30":   {nil, n(30)},
		"30-plus":    {n(30), nil},
		"forty":      {n(40), n(40)},
		"ten-50":     {n(10), n(50)},
		"unstated":   {nil, nil},
	}
	b := facetidx.NewBuilder()
	var id int64
	for source, h := range postings {
		id++
		doc := JobDocument{ID: id, Job: jobview.Job{Source: source, HoursPerWeekMin: h[0], HoursPerWeekMax: h[1]}}
		raw, err := json.Marshal(doc)
		if err != nil {
			t.Fatalf("marshal %s: %v", source, err)
		}
		if err := b.Add(raw); err != nil {
			t.Fatalf("add %s: %v", source, err)
		}
	}
	ix := b.Build()
	tests := []struct {
		query string
		want  []string
	}{
		{"hours_per_week_min=10&hours_per_week_max=20", []string{"fifteen-25", "ten-50", "twenty", "up-to-30"}},
		{"hours_per_week_max=30", []string{"30-plus", "fifteen-25", "ten-50", "twenty", "up-to-30"}},
		{"hours_per_week_min=35", []string{"30-plus", "forty", "ten-50"}},
		{"hours_per_week_min=40&hours_per_week_max=40", []string{"30-plus", "forty", "ten-50"}},
		// An inverted pair is an empty range: the 10-50 posting must not meet both bounds.
		{"hours_per_week_min=40&hours_per_week_max=20", nil},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			v, _ := url.ParseQuery(tt.query)
			ans, err := ix.Facets(FilterFromValues(v), []string{"source"})
			if err != nil {
				t.Fatalf("Facets: %v", err)
			}
			var got []string
			for s := range ans.Distribution["source"] {
				got = append(got, s)
			}
			slices.Sort(got)
			if !slices.Equal(got, tt.want) {
				t.Errorf("matched %v, want %v", got, tt.want)
			}
		})
	}
}
