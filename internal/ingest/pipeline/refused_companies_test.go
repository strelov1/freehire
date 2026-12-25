package pipeline

import (
	"context"
	"maps"
	"testing"

	"github.com/strelov1/freehire/internal/ingest/sources"
)

// fakeGatedSource records what the gate answers for the companies it lists.
type fakeGatedSource struct {
	fakeHydratingSource
	refused map[string]bool
}

func (f *fakeGatedSource) FetchNewGated(ctx context.Context, e sources.CompanyEntry, seen func(string) bool, gate sources.DetailGate) ([]sources.Job, error) {
	companies := make([]string, len(f.jobs))
	for i, j := range f.jobs {
		companies[i] = j.Company
	}
	f.refused = gate.Covered(companies)
	return f.FetchNew(ctx, e, seen)
}

// blockingStore refuses one employer of one source, by slug.
type blockingStore struct {
	*fakeStore
	source, slug string
}

func (s blockingStore) BlocksCompany(source, companySlug string) bool {
	return source == s.source && companySlug == s.slug
}

// A gated source learns which of its employers the Store will not write, under the names it
// listed them by, before it reads their postings' pages.
func TestRunTellsGatedSourceWhichEmployersTheStoreRefuses(t *testing.T) {
	for name, c := range map[string]struct {
		store Store
		want  map[string]bool
	}{
		"blocked on this source":    {blockingStore{&fakeStore{}, "shine", "remote-quest-jobs"}, map[string]bool{"Remote Quest Jobs": true}},
		"blocked on another source": {blockingStore{&fakeStore{}, "adzuna", "remote-quest-jobs"}, nil},
		"store that blocks nobody":  {&fakeStore{}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			src := &fakeGatedSource{fakeHydratingSource: fakeHydratingSource{provider: "shine", jobs: []sources.Job{
				{ExternalID: "1", Title: "A", Company: "Remote Quest Jobs", URL: "u"},
				{ExternalID: "2", Title: "B", Company: "Acme", URL: "u"},
			}}}
			r := Runner{Registry: registry(src), Store: c.store}

			if _, err := r.Run(context.Background(), []sources.CompanyEntry{{Company: "Shine", Provider: "shine"}}); err != nil {
				t.Fatalf("Run: %v", err)
			}
			if !src.fetchNewCalled {
				t.Fatal("the gated source was not asked for its postings")
			}
			if !maps.Equal(src.refused, c.want) {
				t.Errorf("refused = %v, want %v", src.refused, c.want)
			}
		})
	}
}
