package pipeline

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/ingest/sources"
)

// A posting the adapter left for a later run under the identity a read would store is accounted
// for by its listing (sources.Job.Deferred). Its stored row is refreshed, and the board's close
// scopes stay open even at a share that would withhold them for an unreadable posting. The crawl
// still does not count as quiet, because that posting is still to be read.
func TestRunDoesNotWithholdTheCloseForADeferredPosting(t *testing.T) {
	jobs := jobsWithIDs("Acme", "1")
	jobs = append(jobs, sources.Job{ExternalID: "2", Company: "Acme", Unreadable: true, Deferred: true})
	src := fakeSource{provider: "greenhouse", jobs: jobs}
	store := &fakeStore{}
	health := &fakeHealth{cooldowns: map[string]time.Time{}}
	r := Runner{Registry: registry(src), Store: store, BoardHealth: health}
	stats, err := r.Run(context.Background(), []sources.CompanyEntry{{Company: "Acme", Provider: "greenhouse", Board: "acme"}})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	got := stats["greenhouse"]
	if got.Deferred != 1 || got.Unreadable != 0 || got.Ingested != 1 || len(store.saved) != 1 {
		t.Fatalf("stats = %+v, saved = %d; want one saved posting and one deferred", got, len(store.saved))
	}
	if ids := store.refreshed["greenhouse"]; !slices.Equal(ids, []string{"acme:2"}) {
		t.Errorf("refreshed %v, want the deferred posting's stored identity", ids)
	}
	if !slices.Contains(boardNames(got.QualifyingBoards), "acme") || len(got.UnprovenCompanies) != 0 {
		t.Errorf("qualifying = %v, unproven = %v; a deferred posting must not withhold the close",
			got.QualifyingBoards, got.UnprovenCompanies)
	}
	if fp := health.fingerprints["greenhouse/acme/"]; len(fp) != 1 || fp[0] != "" {
		t.Errorf("fingerprints = %q, want neutral while a posting waits to be read", fp)
	}
	if boardListedEmpty(sources.CompanyEntry{Board: "acme"}, Stats{Deferred: 1}) {
		t.Error("a listing that named only deferred postings read as empty")
	}
}
