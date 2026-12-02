package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/strelov1/freehire/internal/job/liveness"
)

func TestCeruleanExactSlugSearch(t *testing.T) {
	const live = `{"total":1,"hasMore":false,"results":[{"slug":"one-job"}]}`
	const gone = `{"total":0,"hasMore":false,"results":[]}`
	cases := []struct {
		name   string
		status int
		body   string
		want   pacedVerdict
	}{
		{"open", 200, live, pacedVerdict{verdict: liveness.Live}},
		{"absent from open index", 200, gone, pacedVerdict{verdict: liveness.Expired, reason: "cerulean_not_listed"}},
		{"different listing", 200, `{"total":1,"hasMore":false,"results":[{"slug":"other"}]}`, pacedVerdict{verdict: liveness.Uncertain}},
		{"missing result page", 200, `{"total":0,"hasMore":false}`, pacedVerdict{verdict: liveness.Uncertain}},
		{"inconsistent total", 200, `{"total":1,"hasMore":false,"results":[]}`, pacedVerdict{verdict: liveness.Uncertain}},
		{"more pages", 200, `{"total":0,"hasMore":true,"results":[]}`, pacedVerdict{verdict: liveness.Uncertain}},
		{"filter warning", 200, `{"total":0,"hasMore":false,"results":[],"warnings":[{"code":"unknown_param"}]}`, pacedVerdict{verdict: liveness.Uncertain}},
		{"truncated JSON", 200, `{"results":[]`, pacedVerdict{verdict: liveness.Uncertain}},
		{"missing API endpoint", 404, gone, pacedVerdict{verdict: liveness.Uncertain}},
		{"API unavailable", 503, gone, pacedVerdict{verdict: liveness.Uncertain}},
		{"forbidden", 403, "", pacedVerdict{verdict: liveness.Uncertain, refused: true}},
		{"rate limit", 429, "", pacedVerdict{verdict: liveness.Uncertain, refused: true}},
	}
	c := candidate{url: "https://ceruleanjobs.com/jobs/one-job/", externalID: "one-job"}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/search" || r.URL.RawQuery != "limit=1&slug=one-job" || r.UserAgent() != liveness.UserAgent {
					t.Errorf("unexpected search: %s (User-Agent %q)", r.URL, r.UserAgent())
				}
				w.WriteHeader(tc.status)
				if _, err := io.WriteString(w, tc.body); err != nil {
					t.Error(err)
				}
			}))
			t.Cleanup(server.Close)
			got := ceruleanPass(server.Client(), server.URL+"/api/search").check(context.Background(), c)
			if got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestCeruleanChecksTheStoredPostingIdentity(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("unexpected probe for a mismatched posting")
	}))
	t.Cleanup(server.Close)
	for _, c := range []candidate{
		{url: "https://elsewhere.com/jobs/one-job/", externalID: "one-job"},
		{url: "https://ceruleanjobs.com/jobs/one-job/", externalID: "another-job"},
		{url: "https://ceruleanjobs.com/jobs/", externalID: ":"},
	} {
		if got := ceruleanPass(server.Client(), server.URL).check(context.Background(), c); got.verdict != liveness.Uncertain {
			t.Errorf("candidate %+v: got %+v, want uncertain", c, got)
		}
	}
}

func TestCeruleanRedirectCannotCloseAListing(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/search" {
			http.Redirect(w, r, "/another-search", http.StatusFound)
			return
		}
		if _, err := io.WriteString(w, `{"total":0,"hasMore":false,"results":[]}`); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(server.Close)
	got := checkCeruleanSlug(context.Background(), server.Client(), server.URL+"/api/search", "one-job")
	if got.verdict != liveness.Uncertain {
		t.Errorf("redirected lookup: got %+v, want uncertain", got)
	}
}
