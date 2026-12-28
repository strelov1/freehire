package search

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/meilisearch/meilisearch-go"
)

func TestSearchDBFederatedMatchCarriesNativeFilterAndVector(t *testing.T) {
	p := SearchParams{
		Filter: [][]string{{"__searchdb_min_match = 60"}, {`__searchdb_skills = "go,python"`}},
		Vector: []float32{0.5, 0.5},
		Limit:  30,
		Offset: 2400,
	}
	r := buildFederatedSearch(p, []Alternative{{Text: "go"}, {Text: "python"}})
	if r.Federation.Limit != 30 || r.Federation.Offset != 2400 || len(r.Queries) != 2 {
		t.Fatalf("unexpected federation page or number of queries: %+v", r)
	}
	for _, q := range r.Queries {
		if !reflect.DeepEqual(q.Filter, p.Filter) || !reflect.DeepEqual(q.Vector, p.Vector) {
			t.Fatalf("query %q lost the native threshold or vector", q.Query)
		}
		if q.Hybrid == nil || q.Hybrid.Embedder != SkillEmbedder || q.Hybrid.SemanticRatio != 1 {
			t.Fatalf("query %q lost its hybrid settings", q.Query)
		}
	}
}

func TestSearchDBFederatedDistinctCount(t *testing.T) {
	for _, flag := range []string{"0", "1"} {
		t.Run(flag, func(t *testing.T) {
			t.Setenv("FREEHIRE_SEARCHDB", flag)
			c := &Client{manager: fakeManager{multiFn: func(_ context.Context, req *meilisearch.MultiSearchRequest) (*meilisearch.MultiSearchResponse, error) {
				if flag == "0" {
					t.Fatal("Meilisearch unexpectedly attempted federated distinct count")
				}
				if len(req.Queries) != 2 || req.Federation == nil || len(req.Federation.FacetsByIndex) != 0 {
					t.Fatalf("unexpected distinct count request: %+v", req)
				}
				want := [][]string{
					{`work_mode = "remote"`},
					{openJobsFilter},
					{`__searchdb_distinct = "company_slug"`},
				}
				for _, q := range req.Queries {
					if !reflect.DeepEqual(q.Filter, want) || q.Distinct != "" {
						t.Errorf("unexpected distinct query: %+v", q)
					}
				}
				return &meilisearch.MultiSearchResponse{EstimatedTotalHits: 17}, nil
			}}}
			n, err := c.DistinctCount(context.Background(), "go OR python", [][]string{{`work_mode = "remote"`}}, "company_slug")
			if flag == "0" && !errors.Is(err, ErrBadQuery) {
				t.Fatalf("expected Meilisearch to refuse OR distinct, got %v", err)
			}
			if flag == "1" && (err != nil || n != 17) {
				t.Fatalf("distinct count: got %d, err %v", n, err)
			}
		})
	}
}
