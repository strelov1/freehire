package sources

import (
	"slices"
	"testing"
)

// The adapters moved into family packages keep the registry standing they had in this package.
// A family test cannot read the registry (it would import sources), so the checks live here.
func TestMovedATSAdaptersKeepTheirMarkers(t *testing.T) {
	reg := All(nil)
	full, empty := FullBoardListingProviders(reg), EmptyBoardListingProviders(reg)
	for _, p := range []string{"greenhouse", "lever", "ashby", "recruitee", "breezy", "bamboohr", "personio"} {
		if !full[p] || !empty[p] {
			t.Errorf("%s: FullBoardListing=%v EmptyBoardListing=%v, want both", p, full[p], empty[p])
		}
	}
	if _, ok := reg["pinpoint"]; !ok {
		t.Error("All() does not register pinpoint")
	}
}

func TestMovedAggregatorsKeepTheirRegistryStanding(t *testing.T) {
	reg := All(nil)
	filterable, aggregators := FilterableProviders(), AggregatorProviders(reg)
	for _, p := range []string{"adzuna", "careerjet", "eures", "indeed", "jobnet", "jobroom", "jobtech", "nofluffjobs", "teamlyzer", "startupmap", "wantapply"} {
		if _, ok := reg[p]; !ok {
			t.Errorf("All() does not register %s", p)
		}
		if !slices.Contains(filterable, p) {
			t.Errorf("FilterableProviders() lacks %s", p)
		}
		if !slices.Contains(aggregators, p) {
			t.Errorf("AggregatorProviders() lacks %s", p)
		}
	}
	if !slices.Contains(BoardKeyedProviders(reg), "eures") || slices.Contains(FullCatalogProviders(reg), "eures") {
		t.Error("eures: want board-keyed (board = country) and not fullCatalog")
	}
	for _, p := range []string{"jobnet", "jobroom", "teamlyzer", "startupmap", "wantapply"} {
		if !slices.Contains(FullCatalogProviders(reg), p) {
			t.Errorf("%s: want fullCatalog", p)
		}
	}
	for _, p := range []string{"jobtech", "adzuna"} {
		if !slices.Contains(UnseenSweepExemptProviders(reg), p) {
			t.Errorf("%s: want exempt from the unseen sweep", p)
		}
	}
}
