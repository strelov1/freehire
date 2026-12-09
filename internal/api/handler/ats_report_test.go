package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/tmc/langchaingo/llms"

	"github.com/strelov1/freehire/internal/candidate/atscheck"
	"github.com/strelov1/freehire/internal/candidate/resume"
	"github.com/strelov1/freehire/internal/candidate/resumeextract"
	"github.com/strelov1/freehire/internal/identity/auth"
	"github.com/strelov1/freehire/internal/identity/userprofile"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/llm"
	"github.com/strelov1/freehire/internal/search/search"
)

// fakeATSCache is an in-memory atsReviewStore for the DB-less handler tests.
type fakeATSCache struct {
	blob        map[int64][]byte
	lastWrite   db.SetUserATSAnalysisParams
	rejectWrite bool
}

func newFakeATSCache() *fakeATSCache { return &fakeATSCache{blob: map[int64][]byte{}} }

func (f *fakeATSCache) GetUserATSAnalysis(_ context.Context, id int64) ([]byte, error) {
	return f.blob[id], nil
}
func (f *fakeATSCache) SetUserATSAnalysis(_ context.Context, arg db.SetUserATSAnalysisParams) (int64, error) {
	f.lastWrite = arg
	if f.rejectWrite {
		return 0, nil
	}
	f.blob[arg.ID] = arg.ResumeAtsAnalysis
	return 1, nil
}

// atsModel is a canned llms.Model for the LLM review path.
type atsModel struct{ resp string }

func (m atsModel) GenerateContent(context.Context, []llms.MessageContent, ...llms.CallOption) (*llms.ContentResponse, error) {
	return &llms.ContentResponse{Choices: []*llms.ContentChoice{{Content: m.resp}}}, nil
}
func (atsModel) Call(context.Context, string, ...llms.CallOption) (string, error) { return "", nil }

// atsFacets returns a role skills distribution for the keyword-match.
func atsFacets() *fakeFacetCounter {
	return &fakeFacetCounter{res: search.FacetResult{
		Total:  1000,
		Facets: map[string]map[string]int64{"skills": {"go": 600, "kubernetes": 400, "kafka": 300}},
	}}
}

func atsApp(t *testing.T, repo *fakeProfileRepo, fc facetCounter, store *resume.Store) (*fiber.App, string) {
	t.Helper()
	return atsAppWith(t, repo, fc, store, atscheck.NewAnalyzer(nil), newFakeATSCache())
}

func atsAppWith(t *testing.T, repo *fakeProfileRepo, fc facetCounter, store *resume.Store, analyzer *atscheck.Analyzer, cache atsReviewStore) (*fiber.App, string) {
	t.Helper()
	iss := auth.NewIssuer("test-secret", time.Hour)
	token, err := iss.Issue(1, testTokenVersion)
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	h := &resumeHandlers{
		userProfile: userprofile.New(repo),
		facets:      fc,
		resume:      store,
		atsAnalyzer: analyzer,
		atsCache:    cache,
	}
	app := fiber.New(fiber.Config{ErrorHandler: RenderError})
	g := auth.RequireAuth(iss, testVersions)
	app.Get("/api/v1/me/profile/ats-report", g, newContract(contractHandlers{resumeHandlers: h}))
	app.Post("/api/v1/me/profile/ats-report", g, markPaidAI(unmeteredAI), newContract(contractHandlers{resumeHandlers: h}))
	return app, token
}

func postATS(t *testing.T, app *fiber.App, target, token string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequestWithContext(context.Background(), fiber.MethodPost, target, nil)
	if token != "" {
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
	}
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("Test: %v", err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func getATS(t *testing.T, app *fiber.App, target, token string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequestWithContext(context.Background(), fiber.MethodGet, target, nil)
	if token != "" {
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
	}
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("Test: %v", err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func storeWithCV(t *testing.T, text string) *resume.Store {
	t.Helper()
	store := resume.New(newFakeResumeBlobs(), &fakeResumeRepo{})
	if _, err := store.Put(context.Background(), 1, "text/plain", []byte(text)); err != nil {
		t.Fatalf("seed CV: %v", err)
	}
	// The LLM ATS review reads the structured résumé (never the raw CV), so seed one.
	if err := store.SetStructured(context.Background(), 1, resumeextract.Structured{Summary: text, Skills: []string{"Go"}}, "test-model", resumeUploadedAt); err != nil {
		t.Fatalf("seed structured: %v", err)
	}
	return store
}

func TestGetATS_FacetsUnconfigured503(t *testing.T) {
	app, token := atsApp(t, ownedProfile(), nil, storeWithCV(t, "x"))
	if status, _ := getATS(t, app, "/api/v1/me/profile/ats-report", token); status != fiber.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", status)
	}
}

func TestGetATS_NoProfileOrCV(t *testing.T) {
	repo := &fakeProfileRepo{getErr: userprofile.ErrNotFound}
	store := resume.New(newFakeResumeBlobs(), &fakeResumeRepo{})
	app, token := atsApp(t, repo, atsFacets(), store)
	status, body := getATS(t, app, "/api/v1/me/profile/ats-report", token)
	if status != fiber.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	if data := body["data"].(map[string]any); data["has_cv"] != false {
		t.Errorf("has_cv = %v, want false", data["has_cv"])
	}
}

func TestGetATS_ScoresStoredCVWithoutProfile(t *testing.T) {
	repo := &fakeProfileRepo{getErr: userprofile.ErrNotFound}
	facets := atsFacets()
	app, token := atsApp(t, repo, facets, storeWithCV(t, "Senior Backend Engineer\nGolang and Kafka"))
	status, body := getATS(t, app, "/api/v1/me/profile/ats-report?category=backend", token)
	if status != fiber.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	data := body["data"].(map[string]any)
	if data["has_cv"] != true {
		t.Fatalf("has_cv = %v, want true", data["has_cv"])
	}
	if report := data["report"].(map[string]any); report["overall"].(float64) <= 0 {
		t.Errorf("overall = %v, want > 0", report["overall"])
	}
	want := search.FilterFromValues(url.Values{"category": {"backend"}})
	if want == nil || !reflect.DeepEqual(facets.got.Filter, want) {
		t.Errorf("facet filter = %v, want category backend (%v)", facets.got.Filter, want)
	}
}

func TestGetATS_NoCVStored(t *testing.T) {
	// Storage enabled but nothing stored → 200 with has_cv=false.
	store := resume.New(newFakeResumeBlobs(), &fakeResumeRepo{})
	app, token := atsApp(t, ownedProfile(), atsFacets(), store)
	status, body := getATS(t, app, "/api/v1/me/profile/ats-report", token)
	if status != fiber.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	d := body["data"].(map[string]any)
	if d["has_cv"] != false {
		t.Errorf("has_cv = %v, want false", d["has_cv"])
	}
}

func TestGetATS_HappyPathScoresStoredCV(t *testing.T) {
	// "Golang" (not bare "Go") so skilltag unambiguously extracts "go" — bare "go" is
	// deliberately not tagged, which is the matcher's precision guard.
	cv := `Ilya Ivanov
ilya@example.com  +1 415 555 0134

Experience
Senior Backend Engineer (2021 - 2026)
- Built distributed systems in Golang and Kafka
- Ran services on Kubernetes

Skills
Golang, Kafka, Kubernetes, PostgreSQL`
	app, token := atsApp(t, ownedProfile(), atsFacets(), storeWithCV(t, cv))
	status, body := getATS(t, app, "/api/v1/me/profile/ats-report", token)
	if status != fiber.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	d := body["data"].(map[string]any)
	if d["has_cv"] != true {
		t.Fatalf("has_cv = %v, want true", d["has_cv"])
	}
	report := d["report"].(map[string]any)
	// CV has go+kafka+kubernetes; role top skills are the same three → all three strong.
	if strong := report["strong_keywords"].([]any); len(strong) != 3 {
		t.Errorf("strong_keywords = %v, want 3", strong)
	}
	if report["overall"].(float64) <= 0 {
		t.Errorf("overall = %v, want > 0", report["overall"])
	}
	// Phase 1 (no LLM review): no suggestions (omitempty ⇒ absent).
	if _, ok := report["suggestions"]; ok {
		t.Errorf("suggestions present without an LLM review")
	}
}

func TestPostATS_RunsLLMReviewAndCaches(t *testing.T) {
	cache := newFakeATSCache()
	analyzer := atscheck.NewAnalyzer(llm.NewWithModel(atsModel{
		resp: `{"content_quality":80,"suggestions":["Quantify your impact."]}`,
	}))
	app, token := atsAppWith(t, ownedProfile(), atsFacets(), storeWithCV(t, "some cv text here"), analyzer, cache)

	status, body := postATS(t, app, "/api/v1/me/profile/ats-report", token)
	if status != fiber.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	report := dataOf(t, body)["report"].(map[string]any)
	if len(report["suggestions"].([]any)) != 1 {
		t.Errorf("suggestions = %v, want 1", report["suggestions"])
	}
	// content_quality 80 → the content_quality category scores round(80/100×15) = 12.
	if got := contentScore(t, report); got != 12 {
		t.Errorf("content_quality category score = %d, want 12", got)
	}
	if len(cache.blob[1]) == 0 {
		t.Errorf("review was not cached for the user")
	}
	if stamp := cache.lastWrite.ResumeUploadedAt; !stamp.Valid || !stamp.Time.Equal(resumeUploadedAt) {
		t.Errorf("cached review stamp = %v, want %v", stamp, resumeUploadedAt)
	}
}

func TestPostATS_DropsReviewWhenUploadWasReplaced(t *testing.T) {
	cache := newFakeATSCache()
	cache.rejectWrite = true
	analyzer := atscheck.NewAnalyzer(llm.NewWithModel(atsModel{
		resp: `{"content_quality":80,"suggestions":["Quantify your impact."]}`,
	}))
	app, token := atsAppWith(t, ownedProfile(), atsFacets(), storeWithCV(t, "some cv text here"), analyzer, cache)

	status, body := postATS(t, app, "/api/v1/me/profile/ats-report", token)
	if status != fiber.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	report := dataOf(t, body)["report"].(map[string]any)
	if report["reviewed"] == true || report["suggestions"] != nil {
		t.Errorf("replaced upload applied the old review: reviewed=%v suggestions=%v", report["reviewed"], report["suggestions"])
	}
	if cache.lastWrite.ID != 1 {
		t.Errorf("cache write attempt for user %d, want 1", cache.lastWrite.ID)
	}
}

// contentScore digs the content_quality category's score out of the JSON report.
func contentScore(t *testing.T, report map[string]any) int {
	t.Helper()
	for _, c := range report["categories"].([]any) {
		cat := c.(map[string]any)
		if cat["id"] == "content_quality" {
			return int(cat["score"].(float64))
		}
	}
	t.Fatalf("no content_quality category in %v", report["categories"])
	return 0
}

func TestPostATS_NoLLMDegrades(t *testing.T) {
	// Nil analyzer (LLM off) → 200 deterministic, no content-quality, nothing cached.
	cache := newFakeATSCache()
	app, token := atsAppWith(t, ownedProfile(), atsFacets(), storeWithCV(t, "some cv text here"),
		atscheck.NewAnalyzer(nil), cache)
	status, body := postATS(t, app, "/api/v1/me/profile/ats-report", token)
	if status != fiber.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	if _, ok := dataOf(t, body)["report"].(map[string]any)["suggestions"]; ok {
		t.Errorf("suggestions present with LLM off")
	}
	if len(cache.blob[1]) != 0 {
		t.Errorf("nothing should be cached with LLM off")
	}
}
