package sources

import (
	"context"
	"slices"
	"testing"
)

// The fixtures are trimmed from live freelancermap.com responses fetched 2026-12-17: the sitemap
// cut to three live projects plus a withdrawn one and a non-project URL, and three pages cut to
// their JobPosting block (description shortened). page-gone.html is NOT live: the one gone page
// the site was reported to serve (200, no JobPosting, "no longer available") did not turn up in
// 51 sampled projects, so its markup is a stand-in for that answer.

const (
	freelancermapRemoteURL   = "https://www.freelancermap.com/project/sap-abap-developer-3075873"
	freelancermapOnsiteURL   = "https://www.freelancermap.com/project/solutions-architect-3087124"
	freelancermapFullTimeURL = "https://www.freelancermap.com/project/sap-pi-po-consultant-milan-remote"
	freelancermapGoneURL     = "https://www.freelancermap.com/project/withdrawn-project-3000001"
)

func newFreelancermapFake(t *testing.T) *sitemapBoardFake {
	t.Helper()
	return &sitemapBoardFake{t: t, dir: "freelancermap", files: map[string]string{
		freelancermapSitemapURL:  "sitemap.xml",
		freelancermapRemoteURL:   "posting-contract-remote.html",
		freelancermapOnsiteURL:   "posting-onsite.html",
		freelancermapFullTimeURL: "posting-fulltime.html",
		freelancermapGoneURL:     "page-gone.html",
	}}
}

func fastFreelancermap(f *sitemapBoardFake) freelancermap {
	s := NewFreelancermap(f).(freelancermap)
	s.limiter = noWait{}
	return s
}

func TestFreelancermapID(t *testing.T) {
	for loc, want := range map[string]string{
		freelancermapRemoteURL: "sap-abap-developer-3075873",
		"https://www.freelancermap.com/project/sap-pi-po-consultant-milan-remote":      "sap-pi-po-consultant-milan-remote",
		"https://www.freelancermap.com/project/programme-manager-3086781-6b2121.48028": "programme-manager-3086781-6b2121.48028",
		"https://www.freelancermap.com/projects/sap":                                   "",
		"https://www.freelancermap.com/project/":                                       "",
		"https://www.freelancermap.com/project/a?x=1":                                  "",
	} {
		if got := freelancermapID(loc); got != want {
			t.Errorf("freelancermapID(%q) = %q, want %q", loc, got, want)
		}
	}
}

func TestFreelancermapMapsProjectsAndDropsAGonePage(t *testing.T) {
	f := newFreelancermapFake(t)
	jobs, err := fastFreelancermap(f).Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 3 {
		t.Fatalf("got %d jobs, want 3 (the withdrawn project yields nothing, nor the non-project URL): %+v", len(jobs), jobs)
	}
	byURL := map[string]*Job{}
	for i := range jobs {
		byURL[jobs[i].URL] = &jobs[i]
	}
	r, o, ft := byURL[freelancermapRemoteURL], byURL[freelancermapOnsiteURL], byURL[freelancermapFullTimeURL]
	if r == nil || o == nil || ft == nil {
		t.Fatalf("missing a project: %+v", jobs)
	}
	if r.ExternalID != "sap-abap-developer-3075873" || r.Title != "SAP ABAP Developer" || r.Company != "Amass Technology" {
		t.Errorf("identity = %q / %q / %q", r.ExternalID, r.Title, r.Company)
	}
	if !r.Remote || r.WorkMode != "remote" || r.Description == "" || !slices.Equal(r.Countries, []string{"pl"}) {
		t.Errorf("remote project: remote=%v mode=%q countries=%v body=%d", r.Remote, r.WorkMode, r.Countries, len(r.Description))
	}
	if o.Remote || o.Location != "Dublin" || !slices.Equal(o.Countries, []string{"ie"}) {
		t.Errorf("on-site project: remote=%v location=%q countries=%v", o.Remote, o.Location, o.Countries)
	}
	for _, j := range []*Job{r, o, ft} {
		if j.EmploymentType != "contract" {
			t.Errorf("%s: employment type = %q, want contract (the site is a freelance marketplace, even for FULL_TIME markup)", j.ExternalID, j.EmploymentType)
		}
	}
	if r.PostedAt == nil || r.PostedAt.Format("2006-01-02") != "2026-11-19" {
		t.Errorf("posted at = %v", r.PostedAt)
	}
	// validThrough is a calendar day in the site's own zone, not shifted into UTC.
	if r.ApplicationDeadline == nil || r.ApplicationDeadline.Format("2006-01-02") != "2027-05-19" {
		t.Errorf("deadline = %v, want 2027-05-19", r.ApplicationDeadline)
	}
	if ft.ApplicationDeadline == nil || ft.ApplicationDeadline.Format("2006-01-02") != "2026-12-17" {
		t.Errorf("deadline = %v, want 2026-12-17", ft.ApplicationDeadline)
	}
	if f.fetched("https://www.freelancermap.com/projects/sap") {
		t.Error("a non-project page was fetched")
	}
}

// A page with no JobPosting that does not say it is gone is a read that failed, not a removal.
func TestFreelancermapAPageWithoutAPostingIsUnreadableUnlessItSaysGone(t *testing.T) {
	f := newFreelancermapFake(t)
	f.files[freelancermapOnsiteURL] = "page-gone.html"
	f.files[freelancermapFullTimeURL] = "posting-fulltime.html"
	s := fastFreelancermap(f)
	jobs, err := s.Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 2 {
		t.Fatalf("got %d jobs, want 2: a gone-worded page is dropped: %+v", len(jobs), jobs)
	}
	f.files[freelancermapOnsiteURL] = "posting-none.html"
	jobs, err = s.Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatal(err)
	}
	var unreadable int
	for _, j := range jobs {
		if j.Unreadable {
			unreadable++
		}
	}
	if unreadable != 1 {
		t.Errorf("got %d unreadable markers, want 1: %+v", unreadable, jobs)
	}
}

func TestFreelancermapRefreshesStoredProjectsByIdentity(t *testing.T) {
	f := newFreelancermapFake(t)
	seen := func(id string) bool { return id == freelancermapID(freelancermapRemoteURL) }
	jobs, err := fastFreelancermap(f).FetchNew(context.Background(), CompanyEntry{}, seen)
	if err != nil {
		t.Fatal(err)
	}
	if f.fetched(freelancermapRemoteURL) {
		t.Error("a stored project's page was fetched")
	}
	var refreshed bool
	for _, j := range jobs {
		refreshed = refreshed || (j.SeenRefresh && j.ExternalID == freelancermapID(freelancermapRemoteURL))
	}
	if !refreshed {
		t.Errorf("the stored project was not refreshed by identity: %+v", jobs)
	}
}

func TestFreelancermapIsABoardlessAggregator(t *testing.T) {
	s := NewFreelancermap(newFreelancermapFake(t))
	if _, ok := s.(interface{ Boardless() }); !ok {
		t.Error("not boardless")
	}
	if _, ok := s.(interface{ Aggregator() }); !ok {
		t.Error("not an aggregator")
	}
	if !isFullCatalog(s) {
		t.Error("not fullCatalog")
	}
}
