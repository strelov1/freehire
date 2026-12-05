package pipeline

import (
	"slices"
	"testing"

	"github.com/strelov1/freehire/internal/ingest/sources"
)

func TestCeruleanOverlappingSearchesUseOnePostingIdentity(t *testing.T) {
	const slug = "netjets-software-engineer-columbus-2026-11-23"
	posting := sources.Job{ExternalID: slug, URL: "https://ceruleanjobs.com/jobs/" + slug + "/"}
	for _, board := range []sources.CompanyEntry{
		{Provider: "cerulean", Board: "software engineer"},
		{Provider: "cerulean", Board: "engineer", Region: "United States"},
	} {
		source, id := jobIdentity(board, posting)
		if source != "cerulean" || id != slug || seenScope(board) != "" || seenKey(board, slug) != slug {
			t.Fatalf("board=%+v identity=%s/%s", board, source, id)
		}
	}
	reg := sources.All(nil)
	if !slices.Contains(sources.AggregatorProviders(reg), "cerulean") ||
		!slices.Contains(sources.FilterableProviders(), "cerulean") ||
		!slices.Contains(sources.UnseenSweepExemptProviders(reg), "cerulean") {
		t.Fatal("Cerulean must be discoverable and rely on individual closure checks")
	}
}
