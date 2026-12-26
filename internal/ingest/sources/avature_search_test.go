package sources

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// avatureSearchHTML mirrors a SearchJobs page: every posting is linked more than once (its title,
// its Details button, the share links), and the pager's "next" link is the only way on.
func avatureSearchHTML(next string, postings ...string) string {
	var b strings.Builder
	b.WriteString(`<html><body><a href="https://koch.avature.net/en_US/careers/Login">Sign in</a>` +
		`<form method="post" action="https://koch.avature.net/en_US/careers/SearchJobs"></form>`)
	for _, p := range postings {
		b.WriteString(`<article><h3><a href="` + p + `">Title</a></h3>` +
			`<a href="https://www.facebook.com/sharer/sharer.php?u=https%3A%2F%2Fkoch.avature.net%2Fen_US%2Fcareers%2FJobDetail%2FOther%2F999999">Share</a>` +
			`<a href="` + p + `">Details</a></article>`)
	}
	if next != "" {
		b.WriteString(`<div class="list-controls__pagination"><a class="list-controls__pagination__item paginationNextLink" href="` +
			strings.ReplaceAll(next, "&", "&amp;") + `">Next &gt;&gt;</a></div>`)
	}
	b.WriteString(`</body></html>`)
	return b.String()
}

const (
	avatureKochPortal = "https://koch.avature.net/en_US/careers/"
	avatureKochPage2  = avatureKochPortal + "SearchJobs/?jobRecordsPerPage=2&jobOffset=2"
)

// avatureKoch is Koch's shape since November 2026: the en_US sitemap answers but names only
// utility routes, and the postings are on the search page.
func avatureKoch() *routedHTTP {
	return (&routedHTTP{}).
		route("/careers/sitemap_index.xml", avatureSitemapIndex(avatureKochPortal+"sitemap.xml", "https://koch.avature.net/es_ES/careers/sitemap.xml")).
		route("/en_US/careers/sitemap.xml", avatureURLset(avatureKochPortal+"RelatedJobs", avatureKochPortal+"WidgetRelatedJobs"))
}

func avatureIDs(jobs []Job) []string {
	ids := make([]string, 0, len(jobs))
	for _, j := range jobs {
		ids = append(ids, j.ExternalID)
	}
	return ids
}

func TestAvatureReadsTheSearchPageWhenTheSitemapNamesNoPostings(t *testing.T) {
	fake := avatureKoch().
		// A page may repeat a posting of the one before, or link another tenant's.
		route("jobOffset=2", avatureSearchHTML("", avatureKochPortal+"JobDetail/Tax-Manager/198423", avatureKochPortal+"JobDetail/Product-Engineer/199649",
			"https://georgiapacific.avature.net/careers/JobDetail/Sister-Company/7")).
		route("/careers/SearchJobs", avatureSearchHTML(avatureKochPage2,
			avatureKochPortal+"JobDetail/ASIC-Design-Engineer/19066?businessTitle=Verification+Design+Engineer",
			avatureKochPortal+"JobDetail/Tax-Manager/198423")).
		route("/JobDetail/", avatureDetailHTML)

	jobs, err := NewAvature(fake).Fetch(context.Background(), CompanyEntry{Company: "Koch", Board: "koch.avature.net"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if got, want := avatureIDs(jobs), []string{"199649", "198423", "19066"}; !slices.Equal(got, want) {
		t.Fatalf("ids = %v, want %v, the newest first", got, want)
	}
	if want := avatureKochPortal + "JobDetail/ASIC-Design-Engineer/19066"; jobs[2].URL != want {
		t.Errorf("URL = %q, want %q without the search page's display parameter", jobs[2].URL, want)
	}
	if jobs[0].Title != "Senior Product Manager" || jobs[0].PostedAt != nil {
		t.Errorf("Title = %q, PostedAt = %v; want the page's title and no date", jobs[0].Title, jobs[0].PostedAt)
	}
}

func TestAvatureTruncatedSearchWalkFailsTheBoard(t *testing.T) {
	// The sweep closes what a successful crawl did not list, so a walk that lost a page must not
	// pass for a shorter board, nor give way to a smaller portal of the tenant.
	const campus = "https://koch.avature.net/en_US/CollegeRecruiting/"
	board := func() *routedHTTP {
		return avatureKoch().
			route("/robots.txt", "Sitemap: https://koch.avature.net/CollegeRecruiting/sitemap_index.xml").
			route("/CollegeRecruiting/sitemap_index.xml", avatureSitemapIndex(campus+"sitemap.xml")).
			route("/en_US/CollegeRecruiting/sitemap.xml", avatureURLset(campus+"JobDetail/Intern/190032")).
			route("/JobDetail/", avatureDetailHTML)
	}
	first := avatureSearchHTML(avatureKochPage2, avatureKochPortal+"JobDetail/Product-Engineer/199649")
	refused := board().
		routeErr("jobOffset=2", &StatusError{Code: 406}).
		route("/careers/SearchJobs", first)
	refusedAtOnce := board().routeErr("/careers/SearchJobs", &StatusError{Code: 406})
	blank := board().
		route("jobOffset=2", avatureSearchHTML(avatureKochPortal+"SearchJobs/?jobOffset=4")).
		route("/careers/SearchJobs", first)
	stuck := board().
		route("jobOffset=2", avatureSearchHTML(avatureKochPortal+"SearchJobs/?jobOffset=4", avatureKochPortal+"JobDetail/Product-Engineer/199649")).
		route("/careers/SearchJobs", first)
	blankEnd := board().route("jobOffset=2", "<html></html>").route("/careers/SearchJobs", first)
	repeatedEnd := board().
		route("jobOffset=2", avatureSearchHTML("", avatureKochPortal+"JobDetail/Product-Engineer/199649")).
		route("/careers/SearchJobs", first)
	blankAtOnce := board().route("/careers/SearchJobs", "<html></html>")
	unreadable := board().route("/careers/SearchJobs", avatureSearchHTML(avatureKochPage2))
	foreign := board().route("/careers/SearchJobs", avatureSearchHTML("", "https://georgiapacific.avature.net/careers/JobDetail/Sister-Company/7"))
	elsewhere := board().
		route("/careers/SearchJobs", avatureSearchHTML("https://georgiapacific.avature.net/careers/SearchJobs/?jobOffset=2", avatureKochPortal+"JobDetail/Product-Engineer/199649"))

	for name, fake := range map[string]*routedHTTP{
		"a later page is refused":           refused,
		"the first page is refused":         refusedAtOnce,
		"a later page lists nothing":        blank,
		"a later page repeats":              stuck,
		"the last page is blank":            blankEnd,
		"the last page repeats":             repeatedEnd,
		"the first page is blank":           blankAtOnce,
		"no posting but a next page":        unreadable,
		"every posting is another tenant's": foreign,
		"the next page is another tenant's": elsewhere,
	} {
		jobs, err := NewAvature(fake).Fetch(context.Background(), CompanyEntry{Board: "koch.avature.net"})
		if !errors.Is(err, errAvatureSearch) {
			t.Errorf("%s: got %v, %v; want errAvatureSearch", name, avatureIDs(jobs), err)
		}
	}

	for name, fake := range map[string]*routedHTTP{
		"no search page":    board().routeErr("/careers/SearchJobs", &StatusError{Code: 404}),
		"an empty listing":  board().route("/careers/SearchJobs", avatureSearchHTML("")),
		"a login page":      board().route("/careers/SearchJobs", `<form><input type="password" name="password"></form>`),
		"a login elsewhere": board().route("/careers/SearchJobs", `<form action="https://login.example.com/saml2"><input type="hidden" name="SAMLRequest"></form>`),
		"no careers portal": board().routeErr("/careers/sitemap_index.xml", &StatusError{Code: 404}),
	} {
		jobs, err := NewAvature(fake).Fetch(context.Background(), CompanyEntry{Board: "koch.avature.net"})
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if got, want := avatureIDs(jobs), []string{"190032"}; !slices.Equal(got, want) {
			t.Errorf("%s: ids = %v, want %v from the tenant's next portal", name, got, want)
		}
	}
}

func TestAvatureReadsTheSearchPageBehindAnUnreadableSitemap(t *testing.T) {
	// Radiology Partners' sitemap answers 200 with an empty body.
	const host = "https://radpartners.avature.net/"
	board := func() *routedHTTP {
		return (&routedHTTP{}).
			route("/careers/sitemap_index.xml", avatureSitemapIndex(host+"careers/sitemap.xml")).
			route("/careers/sitemap.xml", "").
			route("/JobDetail/", avatureDetailHTML)
	}
	jobs, err := NewAvature(board().route("/careers/SearchJobs", avatureSearchHTML("", host+"careers/JobDetail/Radiologist/31"))).
		Fetch(context.Background(), CompanyEntry{Board: "radpartners.avature.net"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if got, want := avatureIDs(jobs), []string{"31"}; !slices.Equal(got, want) {
		t.Errorf("ids = %v, want %v", got, want)
	}

	_, err = NewAvature(board().routeErr("/careers/SearchJobs", &StatusError{Code: 404})).
		Fetch(context.Background(), CompanyEntry{Board: "radpartners.avature.net"})
	if err == nil || !strings.Contains(err.Error(), "/careers/sitemap.xml") {
		t.Errorf("no search page either: err = %v, want the sitemap's", err)
	}
}

// avatureLongList serves a search listing of the postings 1 to size, 20 a page, the way Avature
// does: in the order the request asks for, and with 406 to any offset of 2,000 or more.
type avatureLongList struct {
	*routedHTTP
	size    int
	ordered bool // whether the page honours jobSortDirection
	cut     int  // where the pager of the newest-first listing ends too early, 0 when it does not
}

func (f avatureLongList) GetHTML(ctx context.Context, pageURL string) (*html.Node, error) {
	u, err := url.Parse(pageURL)
	if err != nil || !strings.HasSuffix(strings.TrimSuffix(u.Path, "/"), "/SearchJobs") {
		return f.routedHTTP.GetHTML(ctx, pageURL)
	}
	query := u.Query()
	offset, _ := strconv.Atoi(query.Get("jobOffset"))
	if offset >= 2000 {
		return nil, &StatusError{Code: 406}
	}
	var postings []string
	for n := offset; n < min(offset+20, f.size); n++ {
		id := f.size - n
		if f.ordered && query.Get("jobSortDirection") == "ASC" {
			id = n + 1
		}
		postings = append(postings, fmt.Sprintf("%sJobDetail/Posting/%d", avatureKochPortal, id))
	}
	next := ""
	if offset+20 < f.size && (f.cut == 0 || offset < f.cut || query.Get("jobSortDirection") == "ASC") {
		query.Set("jobOffset", strconv.Itoa(offset+20))
		next = avatureKochPortal + "SearchJobs/?" + query.Encode()
	}
	return html.Parse(strings.NewReader(avatureSearchHTML(next, postings...)))
}

func TestAvatureListsMoreThanOneSearchWalkCanReach(t *testing.T) {
	read := func(size int, ordered bool, cut int) ([]string, error) {
		fake := avatureLongList{avatureKoch().route("/JobDetail/", avatureDetailHTML), size, ordered, cut}
		jobs, err := NewAvature(fake).(HydratingSource).FetchNew(context.Background(),
			CompanyEntry{Board: "koch.avature.net"}, func(string) bool { return true })
		return avatureIDs(jobs), err
	}

	for _, size := range []int{1890, 2150, 3790} {
		ids, err := read(size, true, 0)
		if err != nil {
			t.Fatalf("%d postings: %v", size, err)
		}
		var want []string
		for id := size; id > 0; id-- {
			want = append(want, strconv.Itoa(id))
		}
		if !slices.Equal(ids, want) {
			t.Errorf("%d postings: listed %d, want each once and the newest first", size, len(ids))
		}
	}
	if ids, err := read(4000, true, 0); !errors.Is(err, errAvatureSearch) {
		t.Errorf("walks that do not meet: got %d postings, %v; want errAvatureSearch", len(ids), err)
	}
	if ids, err := read(3790, true, 600); !errors.Is(err, errAvatureSearch) {
		t.Errorf("the second walk ends before it meets the first: got %d postings, %v; want errAvatureSearch", len(ids), err)
	}
	if ids, err := read(2150, false, 0); !errors.Is(err, errAvatureSearch) {
		t.Errorf("a page that ignores the order: got %d postings, %v; want errAvatureSearch", len(ids), err)
	}
}

func TestAvatureReadsTheMarketplacePortalAndSkipsTheInternalOne(t *testing.T) {
	// Fortrex dropped /careers/ for a "careersmarketplace" portal, listed in robots.txt after the
	// staff-only one, which answers with postings too.
	const host = "https://fortrex.avature.net/"
	gone := &StatusError{Code: 404}
	for name, careers := range map[string]*routedHTTP{
		"no index":                   (&routedHTTP{}).routeErr("/careers/sitemap_index.xml", gone),
		"an index without a sitemap": (&routedHTTP{}).route("/careers/sitemap_index.xml", avatureSitemapIndex(host+"careers/sitemap.xml")).routeErr("/careers/sitemap.xml", gone).routeErr("/careers/SearchJobs", gone),
	} {
		fake := careers.
			route("/robots.txt", strings.Join([]string{
				"Sitemap: " + host + "hiringmanager/sitemap_index.xml",
				"Sitemap: " + host + "internalcareers/sitemap_index.xml",
				"Sitemap: " + host + "careersmarketplace/sitemap_index.xml",
			}, "\n")).
			route("/internalcareers/sitemap_index.xml", avatureSitemapIndex(host+"internalcareers/sitemap.xml")).
			route("/internalcareers/sitemap.xml", avatureURLset(host+"internalcareers/JobDetail/Staff-Only/1")).
			route("/careersmarketplace/sitemap_index.xml", avatureSitemapIndex(host+"en_US/careersmarketplace/sitemap.xml")).
			route("/en_US/careersmarketplace/sitemap.xml", avatureURLset(host+"en_US/careersmarketplace/Home")).
			route("/en_US/careersmarketplace/SearchJobs", avatureSearchHTML("", host+"en_US/careersmarketplace/JobDetail/Site-Supervisor/3962")).
			route("/JobDetail/", avatureDetailHTML)

		jobs, err := NewAvature(fake).Fetch(context.Background(), CompanyEntry{Board: "fortrex.avature.net"})
		if err != nil {
			t.Fatalf("%s: Fetch: %v", name, err)
		}
		if got, want := avatureIDs(jobs), []string{"3962"}; !slices.Equal(got, want) {
			t.Fatalf("%s: ids = %v, want %v", name, got, want)
		}
	}
}

func TestAvatureListingOfClosedPostingsFailsTheBoard(t *testing.T) {
	// Bupa's shape: every portal of the tenant lists one search index, which keeps closed postings.
	const host = "https://bupaanz.avature.net/"
	read := func(gone ...string) ([]Job, error) {
		fake := (&routedHTTP{}).
			routeErr("/careers/sitemap_index.xml", &StatusError{Code: 404}).
			route("/robots.txt", "Sitemap: "+host+"careersau/sitemap_index.xml\nSitemap: "+host+"careersnz/sitemap_index.xml").
			route("/careersau/sitemap_index.xml", avatureSitemapIndex(host+"careersau/sitemap.xml")).
			route("/careersau/sitemap.xml", avatureURLset(host+"careersau/Home")).
			route("jobOffset=4", avatureSearchHTML("", host+"careersau/JobDetail/Dentist/5")).
			route("/careersau/SearchJobs", avatureSearchHTML(host+"careersau/SearchJobs/?jobOffset=4", host+"careersau/JobDetail/Carer/1",
				host+"careersau/JobDetail/Carer/2", host+"careersau/JobDetail/Carer/3", host+"careersau/JobDetail/Dentist/4")).
			route("/JobDetail/", avatureDetailHTML).
			routeErr("/careersnz/", errors.New("another portal of the tenant must not be walked"))
		for _, posting := range gone {
			fake.routeErr(posting, &StatusError{Code: 404})
		}
		return NewAvature(fake).Fetch(context.Background(), CompanyEntry{Board: "bupaanz.avature.net"})
	}

	if jobs, err := read("/Carer/1", "/Carer/2", "/Carer/3"); !errors.Is(err, errAvatureListsClosed) {
		t.Errorf("the oldest postings all gone: got %v, %v; want errAvatureListsClosed", avatureIDs(jobs), err)
	}
	jobs, err := read("/Carer/1", "/Carer/3")
	if err != nil {
		t.Fatalf("one of the oldest postings open: %v", err)
	}
	if got, want := avatureIDs(jobs), []string{"5", "4", "2"}; !slices.Equal(got, want) {
		t.Errorf("ids = %v, want %v", got, want)
	}
}

func TestAvatureListSitemapPrefersEnglish(t *testing.T) {
	const host = "https://careers.example.com/"
	cases := map[string]struct {
		locs []string
		want string
	}{
		"en_US over an earlier English": {[]string{host + "en_GB/careers/sitemap.xml", host + "en_US/careers/sitemap.xml"}, host + "en_US/careers/sitemap.xml"},
		"another English without en_US": {[]string{host + "de_DE/careers/sitemap.xml", host + "en_GB/careers/sitemap.xml"}, host + "en_GB/careers/sitemap.xml"},
		"no English is not guessed":     {[]string{host + "pt_PT/careers/sitemap.xml"}, ""},
		"no locale split":               {[]string{host + "global/sitemap.xml"}, host + "global/sitemap.xml"},
	}
	for name, tc := range cases {
		var index sitemapDoc
		for _, l := range tc.locs {
			index.Sitemaps = append(index.Sitemaps, sitemapLoc{Loc: l})
		}
		if got := avatureListSitemap(index); got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}

func TestAvatureFetchNewReadsOnlyUnseenPostings(t *testing.T) {
	fake := avatureKoch().
		route("/careers/SearchJobs", avatureSearchHTML("",
			avatureKochPortal+"JobDetail/New/1", avatureKochPortal+"JobDetail/Stored/2",
			avatureKochPortal+"JobDetail/Gone/3", avatureKochPortal+"JobDetail/Blank/4")).
		routeErr("/JobDetail/Stored/2", errors.New("a stored posting's page must not be read")).
		routeErr("/JobDetail/Gone/3", &StatusError{Code: 404}).
		route("/JobDetail/Blank/4", "<html><body></body></html>").
		route("/JobDetail/New/1", avatureDetailHTML)

	jobs, err := NewAvature(fake).(HydratingSource).FetchNew(context.Background(),
		CompanyEntry{Company: "Koch", Board: "koch.avature.net"}, func(id string) bool { return id == "2" })
	if err != nil {
		t.Fatalf("FetchNew: %v", err)
	}
	if got, want := avatureIDs(jobs), []string{"2", "1", "4"}; !slices.Equal(got, want) {
		t.Fatalf("ids = %v, want %v (a gone posting is dropped)", got, want)
	}
	if !jobs[0].SeenRefresh || jobs[1].Description == "" || !jobs[2].Deferred {
		t.Errorf("want a refresh, a read posting and a deferred one; got %+v", jobs)
	}
}

func TestPacedAvatureGatesEveryRequestKind(t *testing.T) {
	w := &recordingWaiter{}
	c := rateLimitedAvature{inner: avatureKoch().route("/robots.txt", "").route("/SearchJobs", "<html></html>"), limiter: w}
	ctx := context.Background()
	if _, err := getSitemap(ctx, c, "https://koch.avature.net/careers/sitemap_index.xml"); err != nil {
		t.Error(err)
	}
	if _, err := c.GetText(ctx, "https://koch.avature.net/robots.txt"); err != nil {
		t.Error(err)
	}
	if _, err := c.GetHTML(ctx, avatureKochPortal+"SearchJobs"); err != nil {
		t.Error(err)
	}
	if w.calls != 3 {
		t.Errorf("limiter admitted %d requests, want 3", w.calls)
	}
}
