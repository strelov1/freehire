package sources

import (
	"context"
	"strings"
	"sync"
	"testing"
)

const skipthedriveSitemap = `<urlset><url><loc>https://www.skipthedrive.com/</loc></url>
<url><loc>https://www.skipthedrive.com/job-category/remote-sales-jobs/</loc></url>
<url><loc>https://www.skipthedrive.com/job-category/remote-it-jobs/</loc></url></urlset>`

// row mirrors a live listing row: the company span leads with an &nbsp;.
func skipthedriveRow(slug, title, company string) string {
	return `<div class="post-content"><h2 class="post-title entry-title"><a href="https://www.skipthedrive.com/job/` + slug + `/">` + title +
		`</a></h2><div class='company_date_results_wrapper'><div id='favicon-div-wrapper'><span class='custom_fields_company_name_display_search_results'>&nbsp;` +
		company + `</span></div></div><p>excerpt</p></div>`
}

const skipthedriveDetail = `<html><head><meta property="article:published_time" content="2026-07-28T04:00:00+00:00"></head><body>
<div class="entry-content"><div class='job-meta-div'><div class="custom_fields_display"><span class="fa fa-map-marker"></span>Denver (United States)
</div></div><div id='skipthedrive_section'><h2>Description</h2><p>Build solar software</p></div>
<div class="apply_to_position_div"><button><a href="https://apply.workable.com/j/7CA9F2F7F8" target="_blank">Apply</a></button></div></div></body></html>`

func skipthedriveFake() *routedHTTP {
	return (&routedHTTP{}).
		route("sitemap.xml", skipthedriveSitemap).
		route("remote-sales-jobs/page/2/", `<html><body></body></html>`).
		route("remote-it-jobs/page/2/", `<html><body></body></html>`).
		route("remote-sales-jobs/", `<html><body>`+
			skipthedriveRow("acme-account-executive-111", "Account Executive", "Acme")+
			skipthedriveRow("nocompany-thing-222", "No Company", " ")+
			`<div class="post-content"><h2 class="post-title"><a href="https://www.skipthedrive.com/about-us/">x</a></h2></div></body></html>`).
		route("remote-it-jobs/", `<html><body>`+
			skipthedriveRow("acme-account-executive-111", "Account Executive", "Acme")+ // same posting in two categories
			skipthedriveRow("globex-sysadmin-333", "Sysadmin", "Globex")+`</body></html>`).
		route("acme-account-executive-111", skipthedriveDetail).
		route("globex-sysadmin-333", `<html><body>a wall</body></html>`)
}

func TestSkipTheDriveFetchDedupsAndMapsListing(t *testing.T) {
	jobs, err := NewSkipTheDrive(skipthedriveFake()).Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 2 {
		t.Fatalf("got %d jobs, want 2 (dup, company-less and non-job rows dropped): %+v", len(jobs), jobs)
	}
	j := jobs[0]
	if j.ExternalID != "111" || j.Title != "Account Executive" || j.Company != "Acme" || !j.Remote || j.WorkMode != "remote" ||
		j.URL != "https://www.skipthedrive.com/job/acme-account-executive-111/" {
		t.Errorf("mapped wrong: %+v", j)
	}
}

func TestSkipTheDriveFetchNewHydratesOnlyUnseen(t *testing.T) {
	seen := func(id string) bool { return id == "333" }
	jobs, err := NewSkipTheDrive(skipthedriveFake()).(HydratingSource).FetchNew(context.Background(), CompanyEntry{}, seen)
	if err != nil {
		t.Fatalf("FetchNew: %v", err)
	}
	byID := jobsByID(jobs)
	if !byID["333"].SeenRefresh {
		t.Errorf("seen posting should be a bare refresh: %+v", byID["333"])
	}
	a := byID["111"]
	if !strings.Contains(a.Description, "Build solar software") || a.Location != "Denver (United States)" ||
		a.ExternalApplyURL != "https://apply.workable.com/j/7CA9F2F7F8" || a.ApplyMethod != ApplyExternal ||
		a.PostedAt == nil || a.PostedAt.Format("2006-01-02") != "2026-07-28" {
		t.Errorf("detail mapped wrong: %+v", a)
	}
}

func TestSkipTheDriveFetchNewFailsWhenNoPageReadable(t *testing.T) {
	_, err := NewSkipTheDrive(skipthedriveFake()).(HydratingSource).FetchNew(context.Background(), CompanyEntry{},
		func(id string) bool { return id == "111" }) // only the walled page is due
	if err == nil {
		t.Fatal("want an error when every due page is unreadable")
	}
}

func TestSkipTheDriveSitemapWithoutCategoriesFails(t *testing.T) {
	fake := (&routedHTTP{}).route("sitemap.xml", `<urlset></urlset>`)
	if _, err := NewSkipTheDrive(fake).Fetch(context.Background(), CompanyEntry{}); err == nil {
		t.Fatal("want an error for a sitemap with no category")
	}
}

// waitingSite shows the bot wall's waiting page to the first ask for every address.
type waitingSite struct {
	*routedHTTP
	asked sync.Map
}

func (s *waitingSite) GetText(ctx context.Context, url string) (string, error) {
	if _, again := s.asked.LoadOrStore(url, true); !again {
		return `<html><head><title>One moment, please...</title></head><body>Please wait while your request is being verified...</body></html>`, nil
	}
	return s.routedHTTP.GetText(ctx, url)
}

// Taken at its word, the waiting page names no category, lists no posting and holds no body.
func TestSkipTheDriveAsksAgainPastTheWaitingPage(t *testing.T) {
	site := skipthedriveSite{&waitingSite{routedHTTP: skipthedriveFake()}}
	jobs, err := NewSkipTheDrive(site).(HydratingSource).FetchNew(context.Background(), CompanyEntry{}, func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	byID := jobsByID(jobs)
	if len(jobs) != 2 || !strings.Contains(byID["111"].Description, "Build solar software") {
		t.Errorf("read %+v, want both postings and the body of 111", jobs)
	}
}

func TestPacedSkipTheDriveSharesOneLimiterAcrossTextAndHTML(t *testing.T) {
	paced := pacedSkipTheDrive(skipthedriveFake()).(struct {
		TextGetter
		HTMLGetter
	})
	text := paced.TextGetter.(rateLimitedTextGetter)
	page := paced.HTMLGetter.(rateLimitedHTMLGetter)
	if text.limiter != page.limiter {
		t.Fatal("listing and posting requests draw on different limiters")
	}
}
