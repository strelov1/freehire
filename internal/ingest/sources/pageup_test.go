package sources

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/regexp"
)

// pageupFeed wraps items the way careers.pageuppeople.com/<id>/cw/en/rss does (2026-12-24).
func pageupFeed(items ...string) string {
	return `<?xml version="1.0" encoding="utf-8"?><rss xmlns:a10="http://www.w3.org/2005/Atom" version="2.0">` +
		`<channel xmlns:job="http://pageuppeople.com/"><title /><link>https://careers.pageuppeople.com/1033/cw/en/listing/</link>` +
		`<description /><a10:link rel="self" href="https://careers.pageuppeople.com/1033/cw/en/latest_jobs.rss" />` +
		strings.Join(items, "") + `</channel></rss>`
}

// pageupItemAt is a real item, its body cut short and its link pointed at path.
func pageupItemAt(path string) string {
	return `<item><guid isPermaLink="true">https://careers.pageuppeople.com` + path + `</guid>` +
		`<link>https://careers.pageuppeople.com` + path + `</link><title>Employment Consultant</title>` +
		`<description>A teaser, not the posting.</description><pubDate>Wed, 16 Dec 2026 22:50:00 Z</pubDate>` +
		`<a10:updated>2026-12-16T22:50:00Z</a10:updated><job:category>Disability Employment Services &amp; SLES|Employment Consultant</job:category>` +
		`<job:refNo>495518</job:refNo><job:description>&lt;p&gt;Support people with &lt;strong&gt;disability&lt;/strong&gt;.&lt;/p&gt;</job:description>` +
		`<job:applyLink>https://secure.dc2.pageuppeople.com/apply/1033/gateway/default.aspx?c=apply&amp;lJobID=495518</job:applyLink>` +
		`<job:closingDate>Sat, 16 Jan 2027 12:55:00 GMT</job:closingDate><job:location>VIC|Victoria</job:location>` +
		`<job:workType>Full time</job:workType><job:businessLayer1>IEA</job:businessLayer1></item>`
}

// pageupTo is the search page redirecting to location.
func pageupTo(location string) error {
	return &StatusError{Method: http.MethodGet, Code: http.StatusFound, URL: "search", Location: location}
}

func fetchPageup(fake *routedHTTP, board string) ([]Job, error) {
	return NewPageUp(fake).Fetch(context.Background(), CompanyEntry{Company: "Afford", Provider: "pageup", Board: board})
}

func TestPageupMapsAFeedItem(t *testing.T) {
	fake := (&routedHTTP{}).
		route("/1033/cw/en/search/", `{"results":"<tr></tr>","count":1}`).
		route("/1033/cw/en/rss", pageupFeed(pageupItemAt("/1033/cw/en/job/495518")))
	jobs, err := fetchPageup(fake, "1033")
	if err != nil || len(jobs) != 1 {
		t.Fatalf("jobs = %+v, err = %v, want one job", jobs, err)
	}
	j := jobs[0]
	if j.ExternalID != "495518" || j.Title != "Employment Consultant" || j.Company != "Afford" ||
		j.URL != "https://careers.pageuppeople.com/1033/cw/en/job/495518" || j.Location != "Victoria, VIC" ||
		j.Description != "<p>Support people with <strong>disability</strong>.</p>" || j.EmploymentType != "full_time" {
		t.Errorf("job = %+v", j)
	}
	if want := time.Date(2026, 12, 16, 22, 50, 0, 0, time.UTC); j.PostedAt == nil || !j.PostedAt.Equal(want) {
		t.Errorf("PostedAt = %v, want %v", j.PostedAt, want)
	}
	if want := time.Date(2027, 1, 16, 12, 55, 0, 0, time.UTC); j.ApplicationDeadline == nil || !j.ApplicationDeadline.Equal(want) {
		t.Errorf("ApplicationDeadline = %v, want %v", j.ApplicationDeadline, want)
	}
}

// Where a tenant's career site is decides both the feed's path and the link a reader can open.
func TestPageupFollowsTheCareerSite(t *testing.T) {
	for _, tc := range []struct {
		name, board string
		fake        *routedHTTP
		wantURL     string
	}{
		{
			"own portal", "873",
			(&routedHTTP{}).
				routeErr("/873/cw/en/search/", pageupTo("https://careers.pageuppeople.com/873/cw/en-us/search?page-items=1")).
				route("/873/cw/en-us/search", `{"count":1}`).
				route("/873/cw/en-us/rss", pageupFeed(pageupItemAt("/873/cw/en-us/job/564868"))),
			"https://careers.pageuppeople.com/873/cw/en-us/job/564868",
		},
		{
			"own domain", "1000",
			(&routedHTTP{}).
				routeErr("/1000/cw/en/search/", pageupTo("https://careers.knox.vic.gov.au")).
				route("/1000/cw/en/rss", pageupFeed(pageupItemAt("/1000/cw/en/job/496713"))),
			"https://careers.knox.vic.gov.au/cw/en/job/496713",
		},
		{
			"own portal, then own domain", "1003",
			(&routedHTTP{}).
				routeErr("/1003/cw/en/search/", pageupTo("https://careers.pageuppeople.com/1003/cw/en-us/search?page-items=1")).
				routeErr("/1003/cw/en-us/search", pageupTo("https://careers.jccc.edu/")).
				route("/1003/cw/en-us/rss", pageupFeed(pageupItemAt("/1003/cw/en-us/job/499420"))),
			"https://careers.jccc.edu/cw/en/job/499420",
		},
		{
			"portal named only by the own domain", "1023",
			(&routedHTTP{}).
				routeErr("/1023/cw/en/search/", pageupTo("https://careers.pageuppeople.com/1023/cw/en-us/search?page-items=1")).
				routeErr("/1023/cw/en-us/search", pageupTo("https://jobs.northmemorial.com/nmh/en-us")).
				route("/1023/nmh/en-us/rss", pageupFeed(pageupItemAt("/1023/nmh/en-us/job/515001"))),
			"https://jobs.northmemorial.com/cw/en/job/515001",
		},
		{
			"no career site", "1155",
			(&routedHTTP{}).
				routeErr("/1155/cw/en/search/", &StatusError{Method: http.MethodGet, Code: http.StatusNotFound, URL: "search"}).
				route("/1155/cw/en/rss", pageupFeed(pageupItemAt("/1155/cw/en/job/506016"))),
			"https://secure.dc2.pageuppeople.com/apply/1033/gateway/default.aspx?c=apply&lJobID=495518",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			jobs, err := fetchPageup(tc.fake, tc.board)
			if err != nil || len(jobs) != 1 || jobs[0].URL != tc.wantURL {
				t.Fatalf("jobs = %+v, err = %v, want one job at %s", jobs, err, tc.wantURL)
			}
		})
	}
}

// Every one of these would otherwise read as a board whose postings are gone.
func TestPageupFailsOnAnAnswerThatIsNotTheWholeFeed(t *testing.T) {
	item := pageupItemAt("/1033/cw/en/job/495518")
	for _, tc := range []struct {
		name string
		fake *routedHTTP
	}{
		{"feed shorter than the search page's count", (&routedHTTP{}).
			route("/search/", `{"count":2}`).route("/rss", pageupFeed(item))},
		{"empty feed for a counted board", (&routedHTTP{}).
			route("/search/", `{"count":2}`).route("/rss", pageupFeed())},
		{"one posting twice where the search page counts two", (&routedHTTP{}).
			route("/search/", `{"count":2}`).route("/rss", pageupFeed(item, item))},
		{"an unreadable item on a board with no count", (&routedHTTP{}).
			routeErr("/search/", pageupTo("https://careers.jccc.edu/")).route("/rss", pageupFeed(item, pageupItemAt("/vacancy/1")))},
		{"no application form for a tenant without a career site", (&routedHTTP{}).
			routeErr("/search/", &StatusError{Method: http.MethodGet, Code: http.StatusNotFound, URL: "search"}).
			route("/rss", pageupFeed(regexp.MustCompile(`<job:applyLink>.*</job:applyLink>`).ReplaceAllString(item, "")))},
		{"a page instead of the feed", (&routedHTTP{}).
			route("/search/", `{"count":0}`).route("/rss", `<html><body>Maintenance</body></html>`)},
		{"search page redirecting to itself", (&routedHTTP{}).
			routeErr("/cw/en/search", pageupTo("https://careers.pageuppeople.com/1033/cw/en/search?page-items=1")).route("/rss", pageupFeed(item))},
		{"redirect to something else on the host", (&routedHTTP{}).
			routeErr("/search/", pageupTo("https://careers.pageuppeople.com/error")).route("/rss", pageupFeed(item))},
		{"redirect to another tenant", (&routedHTTP{}).
			routeErr("/1033/cw/en/search/", pageupTo("https://careers.pageuppeople.com/873/cw/en-us/search?page-items=1")).
			route("/873/cw/en-us/search", `{"count":1}`).route("/rss", pageupFeed(item))},
		{"refused search", (&routedHTTP{}).
			routeErr("/search/", &StatusError{Method: http.MethodGet, Code: http.StatusForbidden, URL: "search"}).route("/rss", pageupFeed(item))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if jobs, err := fetchPageup(tc.fake, "1033"); err == nil {
				t.Fatalf("jobs = %+v, want an error", jobs)
			}
		})
	}
}

func TestPageupEmptyBoard(t *testing.T) {
	fake := (&routedHTTP{}).route("/search/", `{"count":0}`).route("/rss", pageupFeed())
	if jobs, err := fetchPageup(fake, "819"); err != nil || len(jobs) != 0 {
		t.Fatalf("jobs = %+v, err = %v, want none", jobs, err)
	}
}

func TestPageupUnknownBoardIsGone(t *testing.T) {
	notFound := &StatusError{Method: http.MethodGet, Code: http.StatusNotFound, URL: "u"}
	fake := (&routedHTTP{}).routeErr("/600/", notFound)
	if _, err := fetchPageup(fake, "600"); !errors.Is(err, ErrBoardGone) {
		t.Fatalf("err = %v, want ErrBoardGone", err)
	}
	// A tenant whose search page answers is there, whatever became of its feed.
	fake = (&routedHTTP{}).route("/search/", `{"count":1}`).routeErr("/rss", notFound)
	if _, err := fetchPageup(fake, "600"); err == nil || errors.Is(err, ErrBoardGone) {
		t.Fatalf("err = %v, want a failed crawl, not ErrBoardGone", err)
	}
}

func TestPageupLocation(t *testing.T) {
	for raw, want := range map[string]string{
		"":                            "",
		"Melbourne":                   "Melbourne",
		"CDL Facility - Edgerton, KS": "CDL Facility - Edgerton, KS",
		"VIC|Northern Suburbs":        "Northern Suburbs, VIC",
		"New Zealand grouping|Auckland office,VIC|Northern Suburbs": "Auckland office, New Zealand grouping; Northern Suburbs, VIC",
		"Troy, NY,Hybrid: in-office and remote work":                "Troy, NY; Hybrid: in-office and remote work",
	} {
		if got := pageupLocation(raw); got != want {
			t.Errorf("pageupLocation(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestPageupEmploymentType(t *testing.T) {
	for label, want := range map[string]string{
		"Full time":              "full_time",
		"Staff Full-Time":        "full_time",
		"Fulltime Staff":         "full_time",
		"Fixed-term (Full-time)": "full_time",
		"Permanent - Part Time":  "part_time",
		"Casual":                 "contract",
		"Instructional Faculty - Temporary/Lecturer": "contract",
		"Fixed Term Appointment":                     "contract",
		"Internship":                                 "internship",
		"Full time,Part time":                        "",
		"Management (MPP)":                           "",
		"":                                           "",
	} {
		if got := pageupEmploymentType(label); got != want {
			t.Errorf("pageupEmploymentType(%q) = %q, want %q", label, got, want)
		}
	}
}

func TestPageupRegistration(t *testing.T) {
	if !FullBoardListingProviders(All(nil))["pageup"] {
		t.Error("FullBoardListingProviders(All(nil)) should include pageup")
	}
	c := All(NewClient())["pageup"].(pageup).http.(*Client)
	if c.httpClient.CheckRedirect == nil {
		t.Error("pageup's client follows redirects, so the adapter cannot read where one points")
	}
	if c.httpClient.Timeout != longTimeout {
		t.Errorf("timeout = %v, want %v for the 40 MB feed", c.httpClient.Timeout, longTimeout)
	}
}
