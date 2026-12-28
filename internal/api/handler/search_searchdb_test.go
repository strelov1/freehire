package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/strelov1/freehire/internal/dict/skillvec"
	"github.com/strelov1/freehire/internal/identity/auth"
	"github.com/strelov1/freehire/internal/identity/userprofile"
	"github.com/strelov1/freehire/internal/platform/cache"
	"github.com/strelov1/freehire/internal/search/search"
)

const searchDBMatchMarker = "__searchdb_min_match = 60"
const searchDBSkillsMarker = `__searchdb_skills = "go,python"`

type searchDBTestIndex struct {
	calls []search.SearchParams
	retry bool
}

func (s *searchDBTestIndex) Search(_ context.Context, params search.SearchParams) (search.SearchResult, error) {
	s.calls = append(s.calls, params)
	if s.retry && len(s.calls) == 1 {
		return search.SearchResult{}, search.ErrBadQuery
	}
	return search.SearchResult{Total: 9876}, nil
}

func assertSearchDBGroup(t *testing.T, filter any, want string) {
	t.Helper()
	groups, ok := filter.([][]string)
	if !ok || !slices.ContainsFunc(groups, func(group []string) bool {
		return slices.Equal(group, []string{want})
	}) {
		t.Errorf("filter %v has no standalone group %q", filter, want)
	}
}

func TestSearchDBNativeMatchAtOffset(t *testing.T) {
	t.Setenv("FREEHIRE_SEARCHDB", "1")
	fake := &searchDBTestIndex{}
	app := matchSortApp(fake, 7, fakeProfiles{profile: userprofile.Profile{Skills: []string{"Python", "go", "go"}}})
	status, body := doGet(t, app, "/api/v1/jobs/search?sort=match&min_skill_match=60&work_mode=remote&offset=2400&limit=30&q=go+OR+python")
	if status != http.StatusOK {
		t.Fatalf("status = %d, body = %v", status, body)
	}
	if len(fake.calls) != 1 {
		t.Fatalf("expected one direct query, got %d calls", len(fake.calls))
	}
	for _, p := range fake.calls {
		if p.Offset != 2400 || p.Limit != 30 || p.Query != "go OR python" || len(p.Vector) != skillvec.Dimensions || len(p.Sort) != 0 {
			t.Errorf("query, page or vector changed on native path (offset=%d limit=%d query=%q vector width=%d sort=%v)", p.Offset, p.Limit, p.Query, len(p.Vector), p.Sort)
		}
		assertSearchDBGroup(t, p.Filter, searchDBMatchMarker)
		assertSearchDBGroup(t, p.Filter, searchDBSkillsMarker)
	}
	meta := body["meta"].(map[string]any)
	if meta["total"] != float64(9876) || meta["total_is_lower_bound"] != nil {
		t.Errorf("expected exact total, got %v", meta)
	}
}

func TestSearchDBFacetsApplyPrivateOptions(t *testing.T) {
	t.Setenv("FREEHIRE_SEARCHDB", "1")
	fc := &fakeFacetCounter{}
	h := &searchHandlers{
		facets:      fc,
		cache:       cache.NewMemory(),
		userProfile: fakeProfiles{profile: userprofile.Profile{Skills: []string{"python", "go"}}},
	}
	app := fiber.New(fiber.Config{ErrorHandler: RenderError})
	h.register(app.Group("/api/v1"), middleware{optional: func(c *fiber.Ctx) error {
		c.Locals(auth.LocalsUserID, int64(7))
		return c.Next()
	}}, newContract(contractHandlers{searchHandlers: h}))
	target := "/api/v1/jobs/facets?q=engine&q_fields=title,description&q_prefix=true&sort=match&min_skill_match=60&seniority=senior"
	resp, err := app.Test(httptest.NewRequestWithContext(context.Background(), "GET", target, nil))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Cache-Control") != "private, no-store" {
		t.Fatalf("personal facet response status=%d Cache-Control=%q", resp.StatusCode, resp.Header.Get("Cache-Control"))
	}

	markers := []string{
		searchDBMatchMarker, searchDBSkillsMarker,
		`__searchdb_fields = "title,description_text"`, "__searchdb_prefix = true",
	}
	for _, marker := range markers {
		assertSearchDBGroup(t, fc.got.Filter, marker)
	}
	status, _ := doGet(t, app, target+"&disjunctive=true")
	if status != http.StatusOK {
		t.Fatalf("disjunctive status=%d", status)
	}
	if len(fc.gotReqs) == 0 {
		t.Fatal("disjunctive facets did not fan out")
	}
	for _, marker := range markers {
		assertSearchDBGroup(t, fc.gotTotal, marker)
		for _, req := range fc.gotReqs {
			assertSearchDBGroup(t, req.Filter, marker)
		}
	}
	if reflect.DeepEqual(fc.reqFilter("enrichment.seniority"), fc.gotTotal) {
		t.Fatal("disjunctive seniority did not drop its own selection")
	}
	for _, query := range []string{"?sort=match&min_skill_match=60", "?q_prefix=true"} {
		before := fc.calls
		for range 2 {
			doGet(t, app, "/api/v1/jobs/facets"+query)
		}
		if fc.calls != before+2 {
			t.Errorf("cached SearchDB options on %s", query)
		}
	}
}

func TestSearchDBFacetsDoNotAcceptRawMarkers(t *testing.T) {
	t.Setenv("FREEHIRE_SEARCHDB", "1")
	fc := &fakeFacetCounter{}
	status, _ := doGet(t, facetsApp(fc), "/api/v1/jobs/facets?__searchdb_min_match=100&q_fields=__searchdb_prefix&min_skill_match=60&sort=match")
	if status != http.StatusOK || fc.got.Filter != nil {
		t.Fatalf("unexpected status %d or filter %v", status, fc.got.Filter)
	}
}

func TestSearchDBDisabledKeepsMeiliMatchScan(t *testing.T) {
	t.Setenv("FREEHIRE_SEARCHDB", "0")
	fake := &searchDBTestIndex{}
	app := matchSortApp(fake, 7, fakeProfiles{profile: userprofile.Profile{Skills: []string{"go"}}})
	status, _ := doGet(t, app, "/api/v1/jobs/search?sort=match&min_skill_match=60&offset=2400&limit=30")
	if status != http.StatusOK || len(fake.calls) != 1 {
		t.Fatalf("expected one scan query, status=%d calls=%d", status, len(fake.calls))
	}
	p := fake.calls[0]
	if p.Filter != nil || p.Offset != 0 || p.Limit != minMatchScanBatch || len(p.Vector) != skillvec.Dimensions {
		t.Fatalf("stock scan changed: filter=%v offset=%d limit=%d vector width=%d", p.Filter, p.Offset, p.Limit, len(p.Vector))
	}

	fc := &fakeFacetCounter{}
	status, _ = doGet(t, facetsApp(fc), "/api/v1/jobs/facets?q=go&q_fields=title&q_prefix=true")
	if status != http.StatusOK || fc.got.Filter != nil {
		t.Fatalf("stock facet query changed: status=%d filter=%v", status, fc.got.Filter)
	}
}

func TestSearchDBRejectsBadFiltersWithoutWidening(t *testing.T) {
	for _, tc := range []struct {
		flag  string
		code  int
		calls int
	}{
		{flag: "1", code: http.StatusBadRequest, calls: 1},
		{flag: "0", code: http.StatusOK, calls: 2},
	} {
		t.Run(tc.flag, func(t *testing.T) {
			t.Setenv("FREEHIRE_SEARCHDB", tc.flag)
			fake := &searchDBTestIndex{retry: true}
			status, _ := doGet(t, searchApp(fake), "/api/v1/jobs/search?work_mode=remote")
			if status != tc.code || len(fake.calls) != tc.calls {
				t.Fatalf("got status=%d calls=%d; want status=%d calls=%d", status, len(fake.calls), tc.code, tc.calls)
			}
			if tc.calls == 2 && fake.calls[1].Filter != nil {
				t.Fatalf("Meilisearch did not retry without the rejected filter: %v", fake.calls[1].Filter)
			}
		})
	}
}

type deadlineFacetCounter struct {
	fakeFacetCounter
	deadline time.Time
}

func (f *deadlineFacetCounter) FacetCounts(ctx context.Context, p search.FacetParams) (search.FacetResult, error) {
	f.deadline, _ = ctx.Deadline()
	return f.fakeFacetCounter.FacetCounts(ctx, p)
}

func (f *deadlineFacetCounter) DisjunctiveFacetCounts(ctx context.Context, q string, reqs []search.FacetReq, filter any) (search.FacetResult, error) {
	f.deadline, _ = ctx.Deadline()
	return f.fakeFacetCounter.DisjunctiveFacetCounts(ctx, q, reqs, filter)
}

func TestSearchDBFacetDeadline(t *testing.T) {
	t.Setenv("FREEHIRE_SEARCHDB", "1")
	for _, query := range []string{"q_prefix=true", "q_fields=title", "disjunctive=true"} {
		f := &deadlineFacetCounter{}
		start := time.Now()
		status, _ := doGet(t, facetsApp(f), "/api/v1/jobs/facets?"+query)
		if status != http.StatusOK || f.deadline.Before(start) || f.deadline.After(time.Now().Add(facetCountTimeout)) {
			t.Errorf("%s returned %d with deadline %v", query, status, f.deadline)
		}
	}
}

func TestSearchDBPublicFacetsSkipAuth(t *testing.T) {
	t.Setenv("FREEHIRE_SEARCHDB", "1")
	h := &searchHandlers{facets: &fakeFacetCounter{}}
	app := fiber.New(fiber.Config{ErrorHandler: RenderError})
	h.register(app.Group("/api/v1"), middleware{optional: func(c *fiber.Ctx) error {
		return fiber.ErrServiceUnavailable
	}}, newContract(contractHandlers{searchHandlers: h}))
	for _, query := range []string{"", "?q_prefix=true", "?sort=match", "?min_skill_match=60", "?sort=match&min_skill_match=101"} {
		if status, _ := doGet(t, app, "/api/v1/jobs/facets"+query); status != http.StatusOK {
			t.Errorf("%q depends on credentials, status %d", query, status)
		}
	}
	if status, _ := doGet(t, app, "/api/v1/jobs/facets?sort=match&min_skill_match=60"); status != http.StatusServiceUnavailable {
		t.Errorf("personalized facets skipped auth, status %d", status)
	}
}

func TestSearchDBFacetCacheIsolation(t *testing.T) {
	p := search.FacetParams{Query: "go"}
	t.Setenv("FREEHIRE_SEARCHDB", "0")
	meili := facetCacheKey(p)
	t.Setenv("FREEHIRE_SEARCHDB", "1")
	if facetCacheKey(p) == meili {
		t.Fatal("SearchDB and Meilisearch share facet counts")
	}
}

func TestSearchDBReadTrialLeavesImportsToDrain(t *testing.T) {
	cfg := Config{Search: new(search.Client)}
	t.Setenv("FREEHIRE_SEARCHDB", "1")
	if cfg.importIndex() != nil {
		t.Fatal("link importer can write to the read-only search backend")
	}
	t.Setenv("FREEHIRE_SEARCHDB", "0")
	if cfg.importIndex() != cfg.Search {
		t.Fatal("rollback did not restore the Meilisearch push")
	}
}
