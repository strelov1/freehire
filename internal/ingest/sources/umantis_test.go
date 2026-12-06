package sources

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/time/rate"
)

// umFake serves canned pages by URL and records the requests.
type umFake struct {
	pages map[string]string
}

func (f *umFake) GetHTML(_ context.Context, u string) (*html.Node, error) {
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

func TestUmantisProvider(t *testing.T) {
	if got := NewUmantis(nil).Provider(); got != "umantis" {
		t.Errorf("Provider() = %q, want umantis", got)
	}
}

func TestUmantisRegisteredInAll(t *testing.T) {
	if _, ok := All(nil)["umantis"]; !ok {
		t.Fatal("All() missing provider umantis")
	}
}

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
	jobs, err := NewUmantis(f).Fetch(context.Background(), CompanyEntry{Board: host, Company: "Example"})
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
		jobs, err := NewUmantis(f).Fetch(context.Background(), CompanyEntry{Board: c.host, Company: "X"})
		if err != nil || len(jobs) != 1 {
			t.Fatalf("%s: Fetch = %+v, %v", c.host, jobs, err)
		}
		if jobs[0].Location != c.location || fmt.Sprint(jobs[0].FallbackCountries) != fmt.Sprint(c.want) {
			t.Errorf("%s: location %q fallback %v, want %q %v", c.host, jobs[0].Location, jobs[0].FallbackCountries, c.location, c.want)
		}
	}
}

func TestUmantisMarksUnreadableDetail(t *testing.T) {
	const host = "recruitingapp-1.umantis.com"
	f := &umFake{pages: map[string]string{
		"https://" + host + "/Jobs/All": umListing("",
			umRowHTML("1", "A", "X", "01.01.2026"), umRowHTML("2", "B", "Y", "01.01.2026")),
		"https://" + host + "/Vacancies/2/Description/2": umDetail,
	}}
	jobs, err := NewUmantis(f).Fetch(context.Background(), CompanyEntry{Board: host})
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
	jobs, err := NewUmantis(f).Fetch(context.Background(), CompanyEntry{Board: host})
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
	jobs, err := NewUmantis(f).Fetch(context.Background(), CompanyEntry{Board: host})
	if err != nil || len(jobs) != 1 {
		t.Fatalf("jobs = %+v, err = %v", jobs, err)
	}
}

func TestUmantisAllDetailsUnreadableFails(t *testing.T) {
	const host = "recruitingapp-1.umantis.com"
	f := &umFake{pages: map[string]string{
		"https://" + host + "/Jobs/All": umListing("", umRowHTML("1", "A", "X", "01.01.2026")),
	}}
	if _, err := NewUmantis(f).Fetch(context.Background(), CompanyEntry{Board: host}); err == nil {
		t.Error("a crawl that read none of its listed postings must fail")
	}
}

func TestUmantisFirstPageFailureAndBadBoard(t *testing.T) {
	if _, err := NewUmantis(&umFake{}).Fetch(context.Background(), CompanyEntry{Board: "recruitingapp-1.umantis.com"}); err == nil {
		t.Error("listing failure: want error")
	}
	for _, b := range []string{"", "host/path", "a b", "x?y"} {
		if _, err := NewUmantis(&umFake{}).Fetch(context.Background(), CompanyEntry{Board: b}); err == nil {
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
	jobs, err := NewUmantis(f).Fetch(context.Background(), CompanyEntry{Board: host})
	if err != nil || len(jobs) != umantisMaxPages {
		t.Fatalf("got %d jobs, err %v; want %d", len(jobs), err, umantisMaxPages)
	}
}

// Every Umantis board draws on one request budget for the run: the tenant hosts share an
// origin that answers 429 per client IP once parallel boards fan out unpaced.
func TestUmantisIsPacedProviderWide(t *testing.T) {
	u := All(NewClient())["umantis"].(umantis)
	paced, ok := u.http.(rateLimitedHTMLGetter)
	if !ok {
		t.Fatal("umantis is not paced")
	}
	limiter := paced.limiter.(*rate.Limiter)
	if limiter.Limit() != rate.Every(UmantisRequestInterval) || limiter.Burst() != umantisRequestBurst {
		t.Fatal("umantis budget changed")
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
	root, err := html.Parse(strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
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
