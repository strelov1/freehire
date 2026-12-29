package search

import (
	"context"
	"errors"
	"reflect"
	"sync/atomic"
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

func TestSearchDBJobQuery(t *testing.T) {
	for _, tc := range []struct {
		enabled string
		query   string
		prefix  bool
		want    string
	}{
		{"1", "backend \t", true, "backend"},
		{"1", "backend ", false, "backend "},
		{"1", "* OR backend", false, "* "},
		{"1", `title:"product owner" -junior`, false, `"product" "owner" -junior `},
		{"1", `"a OR b" -"on site"`, false, `"a" "OR" "b" -"on site" `},
		// Exclusions do not use up the ten required terms.
		{"1", `"product owner" -a -b -c -d -e -f -g -h -i -j -"on site"`, false, `"product" "owner" -a -b -c -d -e -f -g -h -i -j -"on site" `},
		// A group whose words do not all fit stays a phrase.
		{"1", `"a b" c "d e f" "g h" i j k l`, false, `"a" "b" c "d e f" "g" "h" i j k l `},
		{"1", `"a b c d e f g h i j k"`, false, `"a b c d e f g h i j k" `},
		{"1", `a b c d e f g h i j k "l m"`, false, `a b c d e f g h i j k "l m" `},
		{"0", `"product owner"`, false, `"product owner" `},
		{"0", "backend ", true, "backend "},
	} {
		t.Setenv("FREEHIRE_SEARCHDB", tc.enabled)
		var sent string
		c := &Client{facet: fakeSearchIndex{searchFn: func(_ context.Context, q string, _ *meilisearch.SearchRequest) (*meilisearch.SearchResponse, error) {
			sent = q
			return &meilisearch.SearchResponse{}, nil
		}}}
		_, err := c.Search(t.Context(), SearchParams{Query: tc.query, Prefix: tc.prefix, Limit: 10})
		if err != nil || sent != tc.want {
			t.Errorf("query %q sent %q, want %q, err %v", tc.query, sent, tc.want, err)
		}
	}
}

func TestSearchDBFacetOptionsBypassFacetd(t *testing.T) {
	t.Setenv("FREEHIRE_SEARCHDB", "1")
	for _, mode := range []FacetMode{FacetModeShadow, FacetModeFacetd} {
		t.Run(string(mode), func(t *testing.T) {
			var calls atomic.Int64
			engine := &fakeEngine{facets: answer(1), distinc: func() (int64, error) { return 1, nil }}
			c := meiliClient(&calls, modeOf(mode), engine)
			filter := [][]string{{`work_mode = "remote"`}, {`__searchdb_skills = "go,python"`}}
			ctx := t.Context()
			if _, err := c.FacetCounts(ctx, FacetParams{Filter: filter}); err != nil {
				t.Fatal(err)
			}
			if _, err := c.DistinctCount(ctx, "", filter, "company_slug"); err != nil {
				t.Fatal(err)
			}
			reqs := []FacetReq{{Attr: "source", Filter: filter[1:]}}
			if _, err := c.DisjunctiveFacetCounts(ctx, "", reqs, filter); err != nil {
				t.Fatal(err)
			}
			waitFor(t, func() bool { return len(c.router.sem) == 0 })
			if calls.Load() != 4 || engine.calls.Load() != 0 {
				t.Fatalf("SearchDB calls %d, facetd calls %d", calls.Load(), engine.calls.Load())
			}
		})
	}
}
