package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/strelov1/freehire/internal/job/liveness"
)

// Adzuna's country sites carry separate inventories: www.adzuna.com answers 404 for a posting
// that is live on adzuna.de, adzuna.co.uk or adzuna.com.au. The page asked must be on the site
// the stored url names, and must keep its query, which is what gets a plain request past the
// challenge.
func TestAdzunaPageURLIsThePostingsOwnCountryPage(t *testing.T) {
	cases := []struct{ name, url, want string }{
		{
			"us hosted page", "https://www.adzuna.com/details/6009609594?utm_medium=api&utm_source=app",
			"https://www.adzuna.com/details/6009609594?utm_medium=api&utm_source=app",
		},
		{
			"uk hosted page", "https://www.adzuna.co.uk/jobs/details/6009609594?utm_medium=api&utm_source=app",
			"https://www.adzuna.co.uk/jobs/details/6009609594?utm_medium=api&utm_source=app",
		},
		{
			"australian hosted page", "https://www.adzuna.com.au/details/6009609594?utm_medium=api&utm_source=app",
			"https://www.adzuna.com.au/details/6009609594?utm_medium=api&utm_source=app",
		},
		{
			"german ad redirect", "https://www.adzuna.de/land/ad/6009609594?se=x1&utm_medium=api&utm_source=app&v=AB",
			"https://www.adzuna.de/details/6009609594?se=x1&utm_medium=api&utm_source=app&v=AB",
		},
		{
			"uk ad redirect", "https://www.adzuna.co.uk/jobs/land/ad/6009609594?se=x1&utm_medium=api&utm_source=app&v=AB",
			"https://www.adzuna.co.uk/jobs/details/6009609594?se=x1&utm_medium=api&utm_source=app&v=AB",
		},
	}
	for _, c := range cases {
		if got, ok := adzunaPageURL("it-jobs:6009609594", c.url); !ok || got != c.want {
			t.Errorf("%s: adzunaPageURL() = %q, %v; want %q", c.name, got, ok, c.want)
		}
	}
}

// A URL that is not provably this row's page must not be asked: a 404 from any other page would
// close a posting nobody asked about.
func TestAdzunaPageURLRefusesAURLThatCannotAnswerForTheRow(t *testing.T) {
	cases := []struct{ externalID, url string }{
		{"it-jobs:5922558051", "https://www.adzuna.de/details/5922558052?utm_medium=api"},
		{"it-jobs:5922558051", "https://www.adzuna.de/details/59225580511?utm_medium=api"},
		{"it-jobs:5922558051", "https://www.adzuna.de/search?ad=5922558051"},
		{"it-jobs:5922558051", "https://www.adzuna.de/other/details/5922558051"},
		{"it-jobs:5922558051", "https://www.adzuna.evil.com/details/5922558051"},
		{"it-jobs:5922558051", "https://jobs.example.com/details/5922558051"},
		{"it-jobs:5922558051", "http://www.adzuna.de/details/5922558051"},
		{"it-jobs:5922558051", ""},
		{"it-jobs:", "https://www.adzuna.de/details/"},
		{"it-jobs:59x2", "https://www.adzuna.de/details/59x2"},
	}
	for _, c := range cases {
		if got, ok := adzunaPageURL(c.externalID, c.url); ok {
			t.Errorf("adzunaPageURL(%q, %q) = %q, want refused", c.externalID, c.url, got)
		}
	}
}

func TestWellfoundPageURLIsTheStoredPostingPage(t *testing.T) {
	const url = "https://wellfound.com/jobs/4465590-senior-or-staff-full-stack-engineer"
	got, ok := wellfoundPageURL("software-engineer:4465590", url)
	if !ok || got != url {
		t.Fatalf("wellfoundPageURL() = %q, %v", got, ok)
	}
}

// Wellfound answers 404 for a LIVE posting asked for without its title slug
// (/jobs/4689896, measured 2026-10-30), so a URL that does not carry the slug, or names a
// different posting than the row, must not be probed: its 404 would close a live posting.
func TestWellfoundPageURLRefusesAURLThatCannotAnswerForTheRow(t *testing.T) {
	cases := []struct{ externalID, url string }{
		{"software-engineer:4465590", "https://wellfound.com/jobs/4465590"},
		{"software-engineer:4465590", "https://wellfound.com/jobs/4465591-other-posting"},
		{"software-engineer:4465590", "https://wellfound.com/jobs/44655900-longer-id"},
		{"software-engineer:4465590", "https://example.com/jobs/4465590-senior"},
		{"software-engineer:4465590", "http://wellfound.com/jobs/4465590-senior"},
		{"software-engineer:", "https://wellfound.com/jobs/-senior"},
		{"software-engineer:44x5", "https://wellfound.com/jobs/44x5-senior"},
	}
	for _, c := range cases {
		if got, ok := wellfoundPageURL(c.externalID, c.url); ok {
			t.Errorf("wellfoundPageURL(%q, %q) = %q, want refused", c.externalID, c.url, got)
		}
	}
}

func TestClassifyReadsTheShapesASourceAnswers(t *testing.T) {
	const page = "https://www.adzuna.co.uk/jobs/details/6005190048?utm_medium=api"
	cases := []struct {
		name     string
		status   int
		body     string
		want     liveness.Verdict
		answered bool
	}{
		{"removed: page not found", 404, "<title>Page not found - adzuna.com.au</title>", liveness.Expired, true},
		{"removed: gone", 410, "<title>Oracle PL/SQL Developer</title> no longer available", liveness.Expired, true},
		{"live posting", 200, `<script type="application/ld+json">{"@type":"JobPosting"}</script>`, liveness.Live, true},
		// Some live postings carry no JobPosting block; the page still names itself the posting's own.
		{
			"live posting without structured data", 200,
			`<link rel="canonical" href="https://www.adzuna.co.uk/jobs/details/6005190048" />`,
			liveness.Live, true,
		},
		{
			"live posting without structured data, href first", 200,
			`<link href="https://www.adzuna.co.uk/jobs/details/6005190048" rel="canonical"/>`,
			liveness.Live, true,
		},
		{
			"another posting's page", 200,
			`<link rel="canonical" href="https://www.adzuna.co.uk/jobs/details/60051900481" />`,
			liveness.Uncertain, false,
		},
		{"challenge", 405, "<title>Human Verification</title>", liveness.Uncertain, false},
		{"redirect elsewhere", 302, "", liveness.Uncertain, false},
		{"rate limit", 429, "Too Many Requests", liveness.Uncertain, false},
		// A 200 that is not a posting page is not evidence the posting is live.
		{"200 without a posting", 200, "<title>Human Verification</title>", liveness.Uncertain, false},
		{"bot wall", 403, "ERROR: The request could not be satisfied", liveness.Uncertain, false},
		{"server error", 503, "", liveness.Uncertain, false},
	}
	for _, c := range cases {
		got, answered := classify(page, c.status, c.body)
		if got != c.want || answered != c.answered {
			t.Errorf("%s: classify() = %v, %v; want %v, %v", c.name, got, answered, c.want, c.answered)
		}
	}
}

// A probe that gave up on the first refusal would answer little through a rotating exit. It must
// keep asking until the source answers, and stop the moment it does.
func TestProbeRetriesPastTheChallengeAndStopsAtTheAnswer(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) < 4 {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusGone)
	}))
	defer srv.Close()

	verdict, tries, err := probe(context.Background(), proxied(srv.Client()), srv.URL, 25)
	if err != nil || verdict != liveness.Expired || tries != 4 {
		t.Fatalf("probe() = %v, %d, %v; want Expired after 4 tries", verdict, tries, err)
	}
	if calls.Load() != 4 {
		t.Fatalf("server saw %d requests, want 4 — the probe must stop at the first answer", calls.Load())
	}
}

func TestProbeLeavesAPostingUncertainWhenNoAttemptGetsThrough(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusMethodNotAllowed)
	}))
	defer srv.Close()

	verdict, tries, _ := probe(context.Background(), proxied(srv.Client()), srv.URL, 5)
	if verdict != liveness.Uncertain || tries != 5 {
		t.Fatalf("probe() = %v after %d tries, want Uncertain after 5", verdict, tries)
	}
}

// A 404 is evidence only from the posting's own page. A redirect must not be followed to some
// other page whose status would then be read as the posting's.
func TestDirectReadsThePostingsOwnAnswerAndSaysWhoAsks(t *testing.T) {
	var agent atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/elsewhere" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		agent.Store(r.UserAgent())
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	}))
	defer srv.Close()

	verdict, _, err := probe(context.Background(), direct(srv.Client()), srv.URL+"/details/1", 1)
	if err != nil || verdict != liveness.Uncertain {
		t.Fatalf("probe() = %v, %v; want Uncertain for a redirect", verdict, err)
	}
	if agent.Load() != liveness.UserAgent {
		t.Fatalf("User-Agent = %v, want %q", agent.Load(), liveness.UserAgent)
	}
}
