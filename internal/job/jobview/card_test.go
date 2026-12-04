package jobview

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/json"
)

// A card carries the posting's location line, trimmed, and omits the field when the
// posting states none — an empty caption must be an absent one.
func TestCard_LocationRoundTrips(t *testing.T) {
	if got := NewCard(CardInput{PublicSlug: "a", Location: "  Zagreb  "}).Location; got != "Zagreb" {
		t.Fatalf("card location = %q, want %q", got, "Zagreb")
	}
	raw, err := json.Marshal(NewCard(CardInput{PublicSlug: "b"}))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(raw), `"location"`) {
		t.Fatalf("card without a location serialized the field: %s", raw)
	}
}

// The tracking card serves the same countries and regions as the job detail and search:
// the description cleans the model's geography on both paths.
func TestCard_GeographyMatchesDetail(t *testing.T) {
	cases := []struct {
		name        string
		description string
		enrichment  string
		dictRegions []string
		llmCountry  []string
		llmRegions  []string
	}{
		{
			name:        "worldwide arrangement survives stale office enrichment",
			description: "We accommodate 100% remote work, with teammates living around the globe and paid in their local currency.",
			enrichment:  `{"countries":["us"],"regions":["north_america"]}`,
			dictRegions: []string{"global"},
			llmCountry:  []string{"us"},
			llmRegions:  []string{"north_america"},
		},
		{
			name:        "excluded countries stay out of the fallback",
			description: "We cannot accept applications from candidates based in France or Germany for this role.",
			enrichment:  `{"countries":["fr","de","ca"],"regions":["eu","north_america"]}`,
			llmCountry:  []string{"fr", "de", "ca"},
			llmRegions:  []string{"eu", "north_america"},
		},
		{
			name:        "region-only fallback cannot restore global after an exclusion",
			description: "This role is remote worldwide, except in Germany.",
			enrichment:  `{"regions":["global"]}`,
			llmRegions:  []string{"global"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			full, err := FromRow(db.Job{ID: 1, PublicSlug: "x-1", WorkMode: "remote",
				Regions: tc.dictRegions, Description: tc.description, Enrichment: []byte(tc.enrichment)})
			if err != nil {
				t.Fatal(err)
			}
			card := NewCard(CardInput{PublicSlug: "x-1", WorkMode: "remote",
				DictRegions: tc.dictRegions, LLMCountries: tc.llmCountry, LLMRegions: tc.llmRegions,
				Description: tc.description})
			if !slices.Equal(card.Countries, full.Countries) {
				t.Errorf("countries: card %v, detail %v", card.Countries, full.Countries)
			}
			if !slices.Equal(card.Regions, full.Regions) {
				t.Errorf("regions: card %v, detail %v", card.Regions, full.Regions)
			}
		})
	}
}

// The card's posted date is the effective one: the stated date, or created_at when the
// source gave none or a date in the future.
func TestCard_PostedFallsBackToCreated(t *testing.T) {
	created := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	future := time.Now().AddDate(0, 0, 10)
	for name, posted := range map[string]*time.Time{"missing": nil, "future": &future} {
		t.Run(name, func(t *testing.T) {
			raw, err := json.Marshal(NewCard(CardInput{PublicSlug: "a", PostedAt: posted, CreatedAt: &created}))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(raw), `"posted_at":"2026-11-01T00:00:00Z"`) {
				t.Fatalf("posted_at not created_at: %s", raw)
			}
		})
	}
}
