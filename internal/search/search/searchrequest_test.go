package search

import (
	"slices"
	"testing"

	"github.com/meilisearch/meilisearch-go"
)

func TestSearchRequestWithoutAVectorAsksForNoHybridRanking(t *testing.T) {
	req := buildSearchRequest(SearchParams{Query: "golang", Sort: []string{"posted_at:desc"}, Limit: 20})
	if req.Vector != nil {
		t.Errorf("Vector = %v, want nil", req.Vector)
	}
	if req.Hybrid != nil {
		t.Errorf("Hybrid = %+v, want nil — a hybrid directive without a vector changes plain keyword ranking", req.Hybrid)
	}
	if req.Limit != 20 {
		t.Errorf("Limit = %d, want 20", req.Limit)
	}
}

// A Vector without an embedder name is a 400 from the engine, so the two must always
// travel together.
func TestSearchRequestWithAVectorAsksForPureSemanticRanking(t *testing.T) {
	v := make([]float32, 8)
	v[0] = 1
	req := buildSearchRequest(SearchParams{Vector: v, Limit: 20})

	if len(req.Vector) != len(v) {
		t.Fatalf("Vector has %d values, want %d", len(req.Vector), len(v))
	}
	if req.Hybrid == nil {
		t.Fatal("Hybrid is nil; a vector without an embedder name is a 400 from the engine")
	}
	if req.Hybrid.Embedder != SkillEmbedder {
		t.Errorf("Hybrid.Embedder = %q, want %q", req.Hybrid.Embedder, SkillEmbedder)
	}
	if req.Hybrid.SemanticRatio != 1 {
		t.Errorf("Hybrid.SemanticRatio = %v, want 1 — anything less blends in a keyword score that is noise for an empty query",
			req.Hybrid.SemanticRatio)
	}
}

func TestSearchRequestCarriesTheFilterAlongsideTheVector(t *testing.T) {
	v := make([]float32, 8)
	v[0] = 1
	req := buildSearchRequest(SearchParams{Vector: v, Filter: `country = "DE"`, Limit: 20})

	if req.Filter == nil {
		t.Error("Filter was dropped when a vector was present; the two must compose in one query")
	}
	if len(req.Vector) == 0 {
		t.Error("Vector was dropped when a filter was present")
	}
}

func TestSearchRequestPassesPaginationThrough(t *testing.T) {
	req := buildSearchRequest(SearchParams{Limit: 25, Offset: 400})
	if req.Limit != 25 || req.Offset != 400 {
		t.Errorf("limit/offset = %d/%d, want 25/400", req.Limit, req.Offset)
	}
}

func TestSearchRequestWithoutQFieldsLeavesAttributesToSearchOnUnset(t *testing.T) {
	req := buildSearchRequest(SearchParams{Query: "golang", Limit: 20})
	if req.AttributesToSearchOn != nil {
		t.Errorf("AttributesToSearchOn = %v, want nil — Meilisearch's default (all searchable attributes) must apply", req.AttributesToSearchOn)
	}
}

func TestSearchRequestWithQFieldsSetsAttributesToSearchOn(t *testing.T) {
	req := buildSearchRequest(SearchParams{Query: "systems", QFields: []string{"title"}, Limit: 20})
	if len(req.AttributesToSearchOn) != 1 || req.AttributesToSearchOn[0] != "title" {
		t.Errorf("AttributesToSearchOn = %v, want [title]", req.AttributesToSearchOn)
	}
}

func TestSearchRequestDemandsEveryWordOnlyWhenAsked(t *testing.T) {
	if got := buildSearchRequest(SearchParams{Query: "account manager", AllWords: true}).MatchingStrategy; got != meilisearch.All {
		t.Errorf("MatchingStrategy = %q with AllWords, want %q", got, meilisearch.All)
	}
	if got := buildSearchRequest(SearchParams{Query: "account manager"}).MatchingStrategy; got != "" {
		t.Errorf("MatchingStrategy = %q without AllWords, want the engine's default", got)
	}
}

func TestSearchRequestWithAttributesRetrievesOnlyThose(t *testing.T) {
	req := buildSearchRequest(SearchParams{Attributes: []string{"id"}, Limit: 20})
	if !slices.Equal(req.AttributesToRetrieve, []string{"id"}) {
		t.Errorf("AttributesToRetrieve = %v, want [id]", req.AttributesToRetrieve)
	}
	if all := buildSearchRequest(SearchParams{Limit: 20}); all.AttributesToRetrieve != nil {
		t.Errorf("AttributesToRetrieve = %v without attributes, want nil: the whole document", all.AttributesToRetrieve)
	}
}

// No vector means no hybrid and no threshold: a plain keyword request.
func TestBuildSearchRequestWithoutVectorsIsPlainKeyword(t *testing.T) {
	req := buildSearchRequest(SearchParams{Query: "golang", Limit: 20})
	if req.Hybrid != nil || req.Vector != nil || req.RankingScoreThreshold != 0 {
		t.Errorf("request = hybrid %+v vector %v threshold %v, want a plain keyword request",
			req.Hybrid, req.Vector, req.RankingScoreThreshold)
	}
}
