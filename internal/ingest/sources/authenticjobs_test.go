package sources

import (
	"context"
	"testing"
)

// The fixtures are trimmed from live authenticjobs.com responses fetched 2026-12-17: the
// job-sitemap cut to two postings plus a non-posting page and one page the site has taken down,
// and two posting pages cut to their JobPosting block (description shortened).

const (
	authenticjobsStripeURL     = "https://authenticjobs.com/job/40049/stripe-staff-software-engineer-core-infrastructure/"
	authenticjobsDatabricksURL = "https://authenticjobs.com/job/40066/databricks-sr-forward-deployed-engineer-financial-services/"
)

func newAuthenticjobsFake(t *testing.T) *sitemapBoardFake {
	t.Helper()
	return &sitemapBoardFake{t: t, dir: "authenticjobs", files: map[string]string{
		authenticjobsSitemapURL:    "sitemap.xml",
		authenticjobsStripeURL:     "posting-stripe.html",
		authenticjobsDatabricksURL: "posting-databricks.html",
	}}
}

func fastAuthenticjobs(f *sitemapBoardFake) authenticjobs {
	s := NewAuthenticJobs(f).(authenticjobs)
	s.limiter = noWait{}
	return s
}

func TestAuthenticjobsID(t *testing.T) {
	for loc, want := range map[string]string{
		authenticjobsStripeURL:                           "40049",
		"https://authenticjobs.com/pricing/":             "",
		"https://authenticjobs.com/job/":                 "",
		"https://authenticjobs.com/job/abc/x/":           "",
		authenticjobsStripeURL + "?utm=1":                "",
		"https://example.com/job/40049/stripe-staff-sw/": "",
	} {
		if got := authenticjobsID(loc); got != want {
			t.Errorf("authenticjobsID(%q) = %q, want %q", loc, got, want)
		}
	}
}

func TestAuthenticjobsMapsPostingsAndDropsAGonePage(t *testing.T) {
	f := newAuthenticjobsFake(t)
	jobs, err := fastAuthenticjobs(f).Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 2 {
		t.Fatalf("got %d jobs, want 2 (the gone page yields nothing): %+v", len(jobs), jobs)
	}
	byID := map[string]Job{}
	for _, j := range jobs {
		byID[j.ExternalID] = j
	}
	s, ok := byID["40049"]
	if !ok {
		t.Fatalf("stripe posting missing: %+v", jobs)
	}
	if s.Company != "Stripe" || s.Title != "Staff Software Engineer, Core Infrastructure" || s.URL != authenticjobsStripeURL {
		t.Errorf("stripe = %+v", s)
	}
	if s.Location == "" || s.Description == "" || s.PostedAt == nil || s.EmploymentType == "" {
		t.Errorf("stripe lacks location, body, date or employment type: %+v", s)
	}
	if d := byID["40066"]; d.Company != "Databricks" || d.Location == "" {
		t.Errorf("databricks = %+v", d)
	}
}

func TestAuthenticjobsIsABoardlessAggregator(t *testing.T) {
	s := NewAuthenticJobs(newAuthenticjobsFake(t))
	if _, ok := s.(interface{ Boardless() }); !ok {
		t.Error("not boardless")
	}
	if _, ok := s.(interface{ Aggregator() }); !ok {
		t.Error("not an aggregator")
	}
}
