package sources

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/time/rate"
)

// umFake serves canned pages by URL, and the errors in errs.
type umFake struct {
	pages map[string]string
	errs  map[string]error
}

func (f *umFake) GetHTML(_ context.Context, u string) (*html.Node, error) {
	if err := f.errs[u]; err != nil {
		return nil, err
	}
	p, ok := f.pages[u]
	if !ok {
		return nil, errors.New("404")
	}
	return html.Parse(strings.NewReader(p))
}

// umRowHTML renders one listing row the way the table layout does (customer-configured
// columns: place, date, title).
func umRowHTML(id, title, place, date string) string {
	return `<tr class="tableaslist_contentrow1"><td><div class="tableaslist_cell">` +
		`<span class="tableaslist_text tableaslist_element_1152486">Group</span>` +
		`<span class="tableaslist_text tableaslist_element_1152487">&nbsp;|&nbsp;Online since: ` + date + `</span>` +
		`<span class="tableaslist_subtitle tableaslist_element_1152488"><a href="/Vacancies/` + id +
		`/Description/2" class="HSTableLinkSubTitle">` + title + `</a></span>` +
		`<span class="tableaslist_subtitle tableaslist_element_1152495">&nbsp;|&nbsp;` + place + `</span>` +
		`<a href="/Vacancies/` + id + `/Application/CheckLogin/2?v4login=1">Apply now</a>` +
		`</div></td></tr>`
}

func umListing(next string, rows ...string) string {
	attr := ""
	if next != "" {
		attr = ` data-pagination-next-href="` + next + `#connectortable_1"`
	}
	return `<html><body><span class="tableaslist_paging_top"` + attr + `></span><table>` +
		strings.Join(rows, "") + `</table></body></html>`
}

const umDetail = `<html><head><title>x</title><script>var a=1;</script></head><body>` +
	`<header><img src="/logo"></header><div class="content"><h1>Role</h1><p>Do the <b>work</b>.</p></div>` +
	`<form><input></form><script>track()</script></body></html>`

func TestUmantisFetchPaginatesAndMaps(t *testing.T) {
	const host = "jobs.example.com"
	f := &umFake{pages: map[string]string{
		"https://" + host + "/Jobs/All": umListing("?tc1=p2&_search_token1=9",
			umRowHTML("9307", "Event Manager", "Switzerland (Mex)", "23.10.2026"),
			umRowHTML("9205", "Care Agent", "Ort: M&uuml;nchen", "14.10.2026")),
		"https://" + host + "/Jobs/All?tc1=p2&_search_token1=9": umListing("",
			umRowHTML("9205", "Care Agent", "Ort: München", "14.10.2026"), // repeat → one posting
			umRowHTML("8728", "Draftsman", "Remote", "bad")),
		"https://" + host + "/Vacancies/9307/Description/2": umDetail,
		"https://" + host + "/Vacancies/9205/Description/2": umDetail,
		"https://" + host + "/Vacancies/8728/Description/2": umDetail,
	}}
	jobs, err := NewUmantis(f, f).Fetch(context.Background(), CompanyEntry{Board: host, Company: "Example"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 3 {
		t.Fatalf("got %d jobs, want 3: %+v", len(jobs), jobs)
	}
	j := jobs[0]
	if j.ExternalID != "9307" || j.Title != "Event Manager" || j.Company != "Example" ||
		j.Location != "Switzerland (Mex)" || j.URL != "https://"+host+"/Vacancies/9307/Description/2" {
		t.Errorf("job 0 = %+v", j)
	}
	if want := time.Date(2026, 10, 23, 0, 0, 0, 0, time.UTC); j.PostedAt == nil || !j.PostedAt.Equal(want) {
		t.Errorf("PostedAt = %v, want %v", j.PostedAt, want)
	}
	if !strings.Contains(j.Description, "<b>work</b>") || strings.Contains(j.Description, "track()") ||
		strings.Contains(j.Description, "logo") {
		t.Errorf("Description = %q", j.Description)
	}
	if jobs[1].Location != "München" {
		t.Errorf("label not stripped: %q", jobs[1].Location)
	}
	if !jobs[2].Remote || jobs[2].PostedAt != nil {
		t.Errorf("job 2 remote=%v postedAt=%v, want remote with no date", jobs[2].Remote, jobs[2].PostedAt)
	}
}

// umLabelledRowHTML renders one row of the newer list layout, where each cell pairs a visually
// hidden label with its value and the element ids mean different columns on different sites.
func umLabelledRowHTML(id, title string, cells ...[2]string) string {
	var b strings.Builder
	b.WriteString(`<tr class="table-as-list__contentrow1"><td><ul><li><h3 class="tableaslist_element_1152488">` +
		`<a href="/Vacancies/` + id + `/Description/1">` + title + `</a></h3></li>`)
	for i, c := range cells {
		n := fmt.Sprint(1184117 + i)
		b.WriteString(`<li class="tableaslist_element_` + n + `"><span class="visually-hidden" id="column_label_` + n + `">` +
			c[0] + `</span><span class="column-value" id="column_value_` + n + `">` + c[1] + `</span></li>`)
	}
	b.WriteString(`</ul></td></tr>`)
	return b.String()
}

func TestUmantisReadsLabelledPlaceAndHostCountry(t *testing.T) {
	cases := []struct {
		host, location string
		cells          [][2]string
		want           []string
	}{
		// RUAG's layout: the place is the cell labelled Anstellungsort, not a fixed element id.
		{"recruiting.ruag.ch", "Bern", [][2]string{{"Art", "Vollzeit"}, {"Anstellungsort", "Bern"}}, []string{"ch"}},
		// The labelled place wins over a fixed element id (1184124) holding another column.
		{"recruiting.ruag.ch", "Thun", [][2]string{{"Anstellungsort", "Thun"}, {"x", "x"}, {"x", "x"}, {"x", "x"}, {"x", "x"}, {"x", "x"}, {"x", "x"}, {"Art", "Vollzeit"}}, []string{"ch"}},
		// Stadt Leverkusen shows no place at all: the German data centre still places it.
		{"recruitingapp-5165.de.umantis.com", "", [][2]string{{"Art", "Vollzeit"}, {"Unternehmensbereich", "Sport"}}, []string{"de"}},
		{"recruitingapp-2702.umantis.com", "", [][2]string{{"Type", "CDI"}}, []string{"ch"}},
		{"jobs.bobst.com", "", nil, nil},
	}
	for _, c := range cases {
		f := &umFake{pages: map[string]string{
			"https://" + c.host + "/Jobs/All":                      umListing("", umLabelledRowHTML("17700", "Architect", c.cells...)),
			"https://" + c.host + "/Vacancies/17700/Description/1": umDetail,
		}}
		jobs, err := NewUmantis(f, f).Fetch(context.Background(), CompanyEntry{Board: c.host, Company: "X"})
		if err != nil || len(jobs) != 1 {
			t.Fatalf("%s: Fetch = %+v, %v", c.host, jobs, err)
		}
		if jobs[0].Location != c.location || fmt.Sprint(jobs[0].FallbackCountries) != fmt.Sprint(c.want) {
			t.Errorf("%s: location %q fallback %v, want %q %v", c.host, jobs[0].Location, jobs[0].FallbackCountries, c.location, c.want)
		}
	}
}

// A stored posting costs no request: its page is not served here, and it is refreshed all the same.
func TestUmantisReadsOnlyNewPostings(t *testing.T) {
	const host = "recruitingapp-1.umantis.com"
	f := &umFake{pages: map[string]string{
		"https://" + host + "/Jobs/All": umListing("",
			umRowHTML("1", "Stored", "X", "01.01.2026"), umRowHTML("2", "New", "Y", "01.01.2026")),
		"https://" + host + "/Vacancies/2/Description/2": umDetail,
	}}
	fetch := func(stored ...string) ([]Job, error) {
		return NewUmantis(f, f).(HydratingSource).FetchNew(context.Background(), CompanyEntry{Board: host, Company: "X"},
			func(id string) bool { return slices.Contains(stored, id) })
	}
	jobs, err := fetch("1")
	if err != nil || len(jobs) != 2 || !jobs[0].SeenRefresh || jobs[0].ExternalID != "1" || jobs[0].Title != "Stored" ||
		jobs[1].SeenRefresh || jobs[1].Description == "" {
		t.Fatalf("jobs = %+v, err = %v; want the stored posting refreshed and the new one read", jobs, err)
	}
	if jobs, err = fetch("1", "2"); err != nil || len(jobs) != 2 {
		t.Errorf("a board with nothing new: jobs = %+v, err = %v", jobs, err)
	}
	if _, err = fetch("2"); err == nil {
		t.Error("a crawl that read none of its new postings must fail")
	}
}

// A posting link can lead to the employer's career page, which is the same for every opening: the
// posting's text and address are those of its /Default page.
func TestUmantisReadsARedirectedPostingAtDefault(t *testing.T) {
	const host = "recruitingapp-1.umantis.com"
	const link = "https://" + host + "/Vacancies/1/Description/2"
	f := &umFake{
		pages: map[string]string{
			"https://" + host + "/Jobs/All": umListing("", umRowHTML("1", "A", "X", "01.01.2026")),
			link + "/Default": `<html><body><div class="skip_navigation_links"><a href="#maincontent">Jump to main content</a></div>` +
				`<div id="maincontent"><p>Do the <b>work</b>.</p></div><div id="footer">Umantis</div></body></html>`,
		},
		errs: map[string]error{link: &StatusError{Method: "GET", Code: 302, URL: link, Location: "https://employer.example/jobs"}},
	}
	jobs, err := NewUmantis(f, f).Fetch(context.Background(), CompanyEntry{Board: host})
	if err != nil || len(jobs) != 1 || jobs[0].Description != "<p>Do the <b>work</b>.</p>" || jobs[0].URL != link+"/Default" {
		t.Fatalf("jobs = %+v, err = %v; want the text and the address of the /Default page", jobs, err)
	}
}

// An employer's own page can carry the vendor's mark on something smaller than the posting, such as
// the heading a "skip to content" link leads to.
func TestUmantisTakesAnEmployersPageWhole(t *testing.T) {
	page := `<html><body><h1 id="maincontent">Nurse</h1><p>Care for patients.</p></body></html>`
	if got := umBody(parseHTML(t, page)); !strings.Contains(got, "Care for patients.") {
		t.Errorf("umBody = %q, want the whole page", got)
	}
}

// A 404 is the site's own answer that the posting is gone, so it is dropped. Even as the only new
// posting it does not fail the board, whose stored postings are refreshed.
func TestUmantisDropsAGonePosting(t *testing.T) {
	const host = "recruitingapp-1.umantis.com"
	const gone = "https://" + host + "/Vacancies/2/Description/2"
	f := &umFake{
		pages: map[string]string{"https://" + host + "/Jobs/All": umListing("",
			umRowHTML("1", "Stored", "X", "01.01.2026"), umRowHTML("2", "Gone", "Y", "01.01.2026"))},
		errs: map[string]error{gone: &StatusError{Method: "GET", Code: 404, URL: gone}},
	}
	jobs, err := NewUmantis(f, f).(HydratingSource).FetchNew(context.Background(), CompanyEntry{Board: host},
		func(id string) bool { return id == "1" })
	if err != nil || len(jobs) != 1 || !jobs[0].SeenRefresh {
		t.Fatalf("jobs = %+v, err = %v; want the stored posting alone, refreshed", jobs, err)
	}
}

func TestUmantisMarksUnreadableDetail(t *testing.T) {
	const host = "recruitingapp-1.umantis.com"
	f := &umFake{pages: map[string]string{
		"https://" + host + "/Jobs/All": umListing("",
			umRowHTML("1", "A", "X", "01.01.2026"), umRowHTML("2", "B", "Y", "01.01.2026")),
		"https://" + host + "/Vacancies/2/Description/2": umDetail,
	}}
	jobs, err := NewUmantis(f, f).Fetch(context.Background(), CompanyEntry{Board: host})
	if err != nil || len(jobs) != 2 || !jobs[0].Unreadable || jobs[0].ExternalID != "1" || jobs[1].Unreadable {
		t.Fatalf("jobs = %+v, err = %v", jobs, err)
	}
}

func TestUmantisRowWithoutVacancyIDIsSkipped(t *testing.T) {
	const host = "recruitingapp-1.umantis.com"
	f := &umFake{pages: map[string]string{
		"https://" + host + "/Jobs/All": `<html><body><table><tr><td>` +
			`<a href="/Vacancies/abc/Description/1">bad</a><a href="/Jobs/All">all</a></td></tr></table></body></html>`,
	}}
	jobs, err := NewUmantis(f, f).Fetch(context.Background(), CompanyEntry{Board: host})
	if err != nil || len(jobs) != 0 {
		t.Fatalf("jobs = %+v, err = %v", jobs, err)
	}
}

func TestUmantisLaterPageFailureKeepsGathered(t *testing.T) {
	const host = "recruitingapp-1.umantis.com"
	f := &umFake{pages: map[string]string{
		"https://" + host + "/Jobs/All":                  umListing("?tc1=p2", umRowHTML("1", "A", "X", "01.01.2026")),
		"https://" + host + "/Vacancies/1/Description/2": umDetail,
	}}
	jobs, err := NewUmantis(f, f).Fetch(context.Background(), CompanyEntry{Board: host})
	if err != nil || len(jobs) != 1 {
		t.Fatalf("jobs = %+v, err = %v", jobs, err)
	}
}

func TestUmantisAllDetailsUnreadableFails(t *testing.T) {
	const host = "recruitingapp-1.umantis.com"
	f := &umFake{pages: map[string]string{
		"https://" + host + "/Jobs/All": umListing("", umRowHTML("1", "A", "X", "01.01.2026")),
	}}
	if _, err := NewUmantis(f, f).Fetch(context.Background(), CompanyEntry{Board: host}); err == nil {
		t.Error("a crawl that read none of its listed postings must fail")
	}
}

// The posting budget is the slow one, so at the end of a run its limiter turns requests away before
// the deadline. The board must carry that reason, which the pipeline reads as a run out of time.
func TestUmantisNamesTheLimitersRefusal(t *testing.T) {
	const host = "recruitingapp-1.umantis.com"
	f := &umFake{pages: map[string]string{
		"https://" + host + "/Jobs/All":                  umListing("", umRowHTML("1", "A", "X", "01.01.2026")),
		"https://" + host + "/Vacancies/1/Description/2": umDetail,
	}}
	spent := rate.NewLimiter(rate.Every(time.Hour), 1)
	spent.Allow()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	for name, s := range map[string]Source{
		"posting page": NewUmantis(f, rateLimitedHTMLGetter{inner: f, limiter: spent}),
		"later listing page": NewUmantis(&umFake{pages: map[string]string{
			"https://" + host + "/Jobs/All": umListing("?tc1=p2", umRowHTML("1", "A", "X", "01.01.2026")),
		}, errs: map[string]error{"https://" + host + "/Jobs/All?tc1=p2": spent.Wait(ctx)}}, f),
	} {
		if _, err := s.Fetch(ctx, CompanyEntry{Board: host}); err == nil || !limiterRefused(err) {
			t.Errorf("%s: err = %v, want the limiter's refusal", name, err)
		}
	}
}

func TestUmantisFirstPageFailureAndBadBoard(t *testing.T) {
	if _, err := NewUmantis(&umFake{}, &umFake{}).Fetch(context.Background(), CompanyEntry{Board: "recruitingapp-1.umantis.com"}); err == nil {
		t.Error("listing failure: want error")
	}
	for _, b := range []string{"", "host/path", "a b", "x?y"} {
		if _, err := NewUmantis(&umFake{}, &umFake{}).Fetch(context.Background(), CompanyEntry{Board: b}); err == nil {
			t.Errorf("board %q: want error", b)
		}
	}
}

func TestUmantisPageCapStopsEndlessPagination(t *testing.T) {
	const host = "recruitingapp-1.umantis.com"
	f := &umFake{pages: map[string]string{}}
	for i := 1; i <= umantisMaxPages+5; i++ {
		u := "https://" + host + "/Jobs/All"
		if i > 1 {
			u += fmt.Sprintf("?p=%d", i)
		}
		f.pages[u] = umListing(fmt.Sprintf("?p=%d", i+1), umRowHTML(fmt.Sprint(i), "T", "X", "01.01.2026"))
		f.pages[fmt.Sprintf("https://%s/Vacancies/%d/Description/2", host, i)] = umDetail
	}
	jobs, err := NewUmantis(f, f).Fetch(context.Background(), CompanyEntry{Board: host})
	if err != nil || len(jobs) != umantisMaxPages {
		t.Fatalf("got %d jobs, err %v; want %d", len(jobs), err, umantisMaxPages)
	}
}

// Every Umantis board draws on the same two budgets for the run: an origin meters a client's
// address across all its tenants, and serves posting pages far slower than listings. It counts
// retries and redirects too, so the posting client sends one request a call.
func TestUmantisIsPacedProviderWide(t *testing.T) {
	u := All(NewClient())["umantis"].(umantis)
	listings := u.listings.(rateLimitedHTMLGetter).limiter.(*rate.Limiter)
	if listings.Limit() != rate.Every(UmantisRequestInterval) || listings.Burst() != umantisRequestBurst {
		t.Error("the listing budget changed")
	}
	postings := u.postings.(rateLimitedHTMLGetter)
	if l := postings.limiter.(*rate.Limiter); l.Limit() >= 1 || l.Burst() != 1 {
		t.Error("posting pages are not held under one a second")
	}
	if c := postings.inner.(*Client); c.maxRetries != 0 || c.httpClient.CheckRedirect == nil {
		t.Error("a posting read can send more than one request")
	}
}

// UmantisPostingLinks is shared with the board prober (cmd/harvest-boards), so what it returns
// is a contract for two readers: one entry per vacancy link in document order, resolved against
// the listing and stripped of its query, and nothing for a link that addresses no vacancy.
func TestUmantisPostingLinks(t *testing.T) {
	base, err := url.Parse("https://jobs.example.com/Jobs/All?tc1=p2")
	if err != nil {
		t.Fatal(err)
	}
	page := `<html><body>` +
		`<a href="/Vacancies/9307/Description/2?v4login=1#top">  Event <b>Manager</b> </a>` +
		`<a href="/Vacancies/9307/Description/3">Duplicate language</a>` +
		`<a href="https://other.example/Vacancies/456/Description/2">Other host</a>` +
		`<a href="/Vacancies/abc/Description/2">Not a vacancy number</a>` +
		`<a href="/Vacancies/789/Application/CheckLogin/2">An apply link</a>` +
		`<a href="/Jobs/All?page=2">Next</a>` +
		`</body></html>`
	root := parseHTML(t, page)
	links := UmantisPostingLinks(base, root)
	want := []UmantisPostingLink{
		{ID: "9307", URL: "https://jobs.example.com/Vacancies/9307/Description/2", Title: "Event Manager"},
		{ID: "9307", URL: "https://jobs.example.com/Vacancies/9307/Description/3", Title: "Duplicate language"},
		{ID: "456", URL: "https://other.example/Vacancies/456/Description/2", Title: "Other host"},
	}
	if len(links) != len(want) {
		t.Fatalf("got %d links, want %d: %+v", len(links), len(want), links)
	}
	for i := range want {
		if links[i].ID != want[i].ID || links[i].URL != want[i].URL || links[i].Title != want[i].Title || links[i].Node == nil {
			t.Errorf("link[%d] = %+v, want %+v with its <a>", i, links[i], want[i])
		}
	}
}
