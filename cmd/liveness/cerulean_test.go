package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/strelov1/freehire/internal/job/liveness"
)

func TestCeruleanListingStatus(t *testing.T) {
	const open = `{"job":{"slug":"one-job"},"status":"open","canApply":true}`
	const closed = `{"job":{"slug":"one-job"},"status":"closed","canApply":false}`
	uncertain := pacedVerdict{verdict: liveness.Uncertain}
	cases := []struct {
		name   string
		status int
		body   string
		want   pacedVerdict
	}{
		{"open", 200, open, pacedVerdict{verdict: liveness.Live}},
		{"open without an apply link", 200, `{"job":{"slug":"one-job"},"status":"open","canApply":false}`, pacedVerdict{verdict: liveness.Live}},
		{"explicit closure", 200, closed, pacedVerdict{verdict: liveness.Expired, reason: "cerulean_closed"}},
		{"different closed listing", 200, `{"job":{"slug":"other"},"status":"closed","canApply":false}`, uncertain},
		{"missing identity", 200, `{"status":"closed","canApply":false}`, uncertain},
		{"missing status", 200, `{"job":{"slug":"one-job"},"canApply":false}`, uncertain},
		{"missing apply state", 200, `{"job":{"slug":"one-job"},"status":"closed"}`, uncertain},
		{"contradictory closure", 200, `{"job":{"slug":"one-job"},"status":"closed","canApply":true}`, uncertain},
		{"unknown status", 200, `{"job":{"slug":"one-job"},"status":"paused","canApply":false}`, uncertain},
		{"truncated JSON", 200, `{"job":`, uncertain},
		{"unknown or outside index cap", 404, `{"error":{"code":"not_found"}}`, uncertain},
		{"API unavailable", 503, closed, uncertain},
		{"forbidden", 403, "", pacedVerdict{verdict: liveness.Uncertain, refused: true}},
		{"rate limit", 429, "", pacedVerdict{verdict: liveness.Uncertain, refused: true}},
	}
	c := candidate{url: "https://ceruleanjobs.com/jobs/one-job/", externalID: "one-job"}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/jobs/one-job" || r.URL.RawQuery != "" || r.UserAgent() != liveness.UserAgent {
					t.Errorf("unexpected listing request: %s (User-Agent %q)", r.URL, r.UserAgent())
				}
				w.WriteHeader(tc.status)
				if _, err := io.WriteString(w, tc.body); err != nil {
					t.Error(err)
				}
			}))
			t.Cleanup(server.Close)
			got := ceruleanPass(server.Client(), server.URL+"/api/jobs/").check(context.Background(), c)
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
		if r.URL.Path == "/api/jobs/one-job" {
			http.Redirect(w, r, "/another-listing", http.StatusFound)
			return
		}
		if _, err := io.WriteString(w, `{"job":{"slug":"one-job"},"status":"closed","canApply":false}`); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(server.Close)
	got := checkCeruleanSlug(context.Background(), server.Client(), server.URL+"/api/jobs/", "one-job")
	if got.verdict != liveness.Uncertain {
		t.Errorf("redirected lookup: got %+v, want uncertain", got)
	}
}
