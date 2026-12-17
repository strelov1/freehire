package sources

import (
	"context"
	"os"
	"slices"
	"testing"
	"time"
)

// The fixtures are trimmed from live jobs.secrettelaviv.com responses fetched 2026-12-17: the RSS
// feed cut to two real items (descriptions shortened) plus a withdrawn one and a non-job link,
// and two posting pages cut to their JobPosting block. A page of an expired posting answers 200
// with no JobPosting (checked on three sitemap entries); posting-expired.html stands for it.

const (
	tlvFiverrURL    = "https://jobs.secrettelaviv.com/job/hr-full-stack-business-partner/"
	tlvRyloURL      = "https://jobs.secrettelaviv.com/job/product-growth-manager-14/"
	tlvWithdrawnURL = "https://jobs.secrettelaviv.com/job/withdrawn-role/"
)

func newSecretTelAvivFake(t *testing.T) *sitemapBoardFake {
	t.Helper()
	return &sitemapBoardFake{t: t, dir: "secrettelaviv", files: map[string]string{
		tlvFeedURL:   "feed.xml",
		tlvFiverrURL: "posting-fiverr.html",
		tlvRyloURL:   "posting-rylo.html",
	}}
}

func fastSecretTelAviv(f *sitemapBoardFake) secrettelaviv {
	s := NewSecretTelAviv(f).(secrettelaviv)
	s.limiter = noWait{}
	return s
}

func TestSecretTelAvivID(t *testing.T) {
	for loc, want := range map[string]string{
		tlvFiverrURL:                                       "hr-full-stack-business-partner",
		"https://jobs.secrettelaviv.com/job/x":             "x",
		"https://jobs.secrettelaviv.com/company/acme/":     "",
		"https://jobs.secrettelaviv.com/job/":              "",
		"https://jobs.secrettelaviv.com/job/x/?form=apply": "",
	} {
		if got := secrettelavivID(loc); got != want {
			t.Errorf("secrettelavivID(%q) = %q, want %q", loc, got, want)
		}
	}
}

func TestSecretTelAvivHydratesFeedItemsAndDropsAGonePage(t *testing.T) {
	f := newSecretTelAvivFake(t)
	jobs, err := fastSecretTelAviv(f).Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatal(err)
	}
	// Fiverr and Rylo are read; the withdrawn one 404s and is dropped; the company link is no job.
	if len(jobs) != 2 {
		t.Fatalf("got %d jobs, want 2: %+v", len(jobs), jobs)
	}
	byURL := map[string]*Job{}
	for i := range jobs {
		byURL[jobs[i].URL] = &jobs[i]
	}
	j := byURL[tlvFiverrURL]
	if j == nil || byURL[tlvRyloURL] == nil {
		t.Fatalf("a posting is missing: %+v", jobs)
	}
	if j.ExternalID != "hr-full-stack-business-partner" || j.Title != "HR Full Stack Business Partner" || j.Company != "Fiverr" {
		t.Errorf("identity = %q / %q / %q", j.ExternalID, j.Title, j.Company)
	}
	if j.Location != "Tel Aviv/ Ramat Gan" || j.EmploymentType != "full_time" || j.Description == "" {
		t.Errorf("location=%q type=%q body=%d", j.Location, j.EmploymentType, len(j.Description))
	}
	// addressCountry is "0" on the site, so the country comes from the board itself.
	if j.Countries != nil || !slices.Equal(j.FallbackCountries, []string{"il"}) {
		t.Errorf("countries = %v / fallback %v", j.Countries, j.FallbackCountries)
	}
	if j.PostedAt == nil || j.PostedAt.Format("2006-01-02") != "2026-12-17" {
		t.Errorf("posted at = %v", j.PostedAt)
	}
	// validThrough is 9999-12-31 on every page: no deadline.
	if j.ApplicationDeadline != nil && j.ApplicationDeadline.Year() == 9999 {
		t.Errorf("a placeholder validThrough became the deadline: %v", j.ApplicationDeadline)
	}
	if j.ApplyMethod == ApplyExternal || j.ExternalApplyURL != "" {
		t.Errorf("apply is an on-site form, got %q %q", j.ApplyMethod, j.ExternalApplyURL)
	}
	if f.fetched("https://jobs.secrettelaviv.com/company/acme/") {
		t.Error("a non-posting link was fetched")
	}
}

func TestSecretTelAvivRefreshesSeenItemsAndReadsOnlyNewPages(t *testing.T) {
	f := newSecretTelAvivFake(t)
	seen := func(id string) bool { return id == secrettelavivID(tlvFiverrURL) }
	jobs, err := fastSecretTelAviv(f).FetchNew(context.Background(), CompanyEntry{}, seen)
	if err != nil {
		t.Fatal(err)
	}
	if f.fetched(tlvFiverrURL) {
		t.Error("a seen posting's page was fetched")
	}
	var refreshed bool
	for _, j := range jobs {
		refreshed = refreshed || (j.SeenRefresh && j.ExternalID == "hr-full-stack-business-partner")
	}
	if !refreshed {
		t.Errorf("the seen posting was not refreshed by identity: %+v", jobs)
	}
}

// A feed item whose page answers 200 without a JobPosting is a read that failed, not a removal.
func TestSecretTelAvivAPageWithoutAPostingIsUnreadable(t *testing.T) {
	f := newSecretTelAvivFake(t)
	f.files[tlvRyloURL] = "posting-expired.html"
	jobs, err := fastSecretTelAviv(f).Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatal(err)
	}
	var unreadable []string
	for _, j := range jobs {
		if j.Unreadable {
			unreadable = append(unreadable, j.ExternalID)
		}
	}
	if !slices.Equal(unreadable, []string{"product-growth-manager-14"}) {
		t.Errorf("unreadable = %v, want the Rylo posting", unreadable)
	}
}

func TestSecretTelAvivFailsWhenNoPageAnswers(t *testing.T) {
	f := newSecretTelAvivFake(t)
	delete(f.files, tlvFiverrURL)
	delete(f.files, tlvRyloURL)
	f.missingDetailStatus = 503
	if _, err := fastSecretTelAviv(f).Fetch(context.Background(), CompanyEntry{}); err == nil {
		t.Error("a run whose every page failed reported success")
	}
}

// The feed holds only the newest 50, so absence from it closes nothing by itself: no fullCatalog,
// and a sweep window wider than the default.
func TestSecretTelAvivClosingIsAgeBasedNotCatalogBased(t *testing.T) {
	s := NewSecretTelAviv(newSecretTelAvivFake(t))
	if isFullCatalog(s) {
		t.Error("fullCatalog: the feed lists only the newest 50")
	}
	g, ok := s.(interface{ SweepGrace() time.Duration })
	if !ok || g.SweepGrace() < 21*24*time.Hour {
		t.Errorf("sweep grace = %v, want a window past the ~10 days a posting stays in the feed", g)
	}
	if _, ok := s.(interface{ Boardless() }); !ok {
		t.Error("not boardless")
	}
	if _, ok := s.(interface{ Aggregator() }); !ok {
		t.Error("not an aggregator")
	}
}

func TestSecretTelAvivEmptyFeedIsASuccessButANonFeedBodyIsNot(t *testing.T) {
	cases := map[string]struct {
		body    string
		wantErr bool
	}{
		"empty channel": {`<?xml version="1.0"?><rss version="2.0"><channel><title>x</title></channel></rss>`, false},
		"not a feed":    {`<html><body>blocked</body></html>`, true},
		"links fail":    {`<rss><channel><item><link>https://jobs.secrettelaviv.com/company/acme/</link></item></channel></rss>`, true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := newSecretTelAvivFake(t)
			f.files = map[string]string{tlvFeedURL: name + ".xml"}
			dir := "testdata/secrettelaviv/"
			if err := os.WriteFile(dir+name+".xml", []byte(c.body), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Remove(dir + name + ".xml") })
			jobs, err := fastSecretTelAviv(f).Fetch(context.Background(), CompanyEntry{})
			if (err != nil) != c.wantErr || len(jobs) != 0 {
				t.Errorf("err=%v jobs=%d, wantErr=%v", err, len(jobs), c.wantErr)
			}
		})
	}
}
