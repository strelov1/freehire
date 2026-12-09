package sources

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/strelov1/freehire/internal/platform/json"
	"golang.org/x/net/html"
)

// hhFake routes search calls by their page param (returning a page's embedded-state HTML) and
// detail calls by the vacancy id in the URL, so one fake drives both stages of the crawl.
type hhFake struct {
	searchByPage map[int][]hhVacancy // page -> vacancies in that page's state
	detailByID   map[string]string   // vacancy id -> ld+json description
	detailErr    map[string]bool     // vacancy id -> GetHTML returns an error
	searchPages  []int               // search pages requested, in order
	// The adapter fans its detail fetches out across a worker pool, so this recorder is
	// written from several goroutines at once and needs the lock. The assertions read it
	// after Fetch has joined the pool, which is already ordered.
	mu         sync.Mutex
	detailHits []string // vacancy ids whose detail page was fetched, in order
}

func (f *hhFake) GetHTML(_ context.Context, u string) (*html.Node, error) {
	pu, err := url.Parse(u)
	if err != nil {
		return nil, err
	}
	if strings.Contains(pu.Path, "/search/vacancy") {
		page, _ := strconv.Atoi(pu.Query().Get("page"))
		f.searchPages = append(f.searchPages, page)
		return html.Parse(strings.NewReader(hhSearchHTML(f.searchByPage[page])))
	}
	id := pu.Path[strings.LastIndex(pu.Path, "/")+1:]
	f.mu.Lock()
	f.detailHits = append(f.detailHits, id)
	f.mu.Unlock()
	if f.detailErr[id] {
		return nil, errors.New("detail boom")
	}
	return html.Parse(strings.NewReader(hhDetailHTML(f.detailByID[id])))
}

// hhSearchHTML wraps the vacancy list in an HH-Lux-InitialState template, mirroring the real
// server-rendered search page. Marshaling hhState round-trips through the adapter's own decode.
func hhSearchHTML(vs []hhVacancy) string {
	var st hhState
	st.VacancySearchResult.Vacancies = vs
	b, _ := json.Marshal(st)
	return `<html><body><template style="display:none" id="HH-Lux-InitialState">` +
		string(b) + `</template></body></html>`
}

// hhDetailHTML wraps a JobPosting ld+json carrying the given description, as the vacancy page does.
func hhDetailHTML(desc string) string {
	if desc == "" {
		return `<html><body><p>no ld+json here</p></body></html>`
	}
	b, _ := json.Marshal(map[string]any{"@type": "JobPosting", "description": desc})
	return `<html><body><script type="application/ld+json">` + string(b) + `</script></body></html>`
}

// hhVac builds a minimal usable listing vacancy (id, title, company, desktop link).
func hhVac(id int64, name, company string) hhVacancy {
	var v hhVacancy
	v.VacancyID = id
	v.Name = name
	v.Company.VisibleName = company
	v.Links.Desktop = hhVacancyURL + strconv.FormatInt(id, 10)
	return v
}

func i64(n int64) *int64 { return &n }
func boolp(b bool) *bool { return &b }

func TestHHFetchMapsListingAndSkipsAds(t *testing.T) {
	dev := hhVac(101, "Go Developer", "Контур")
	dev.Area.Name = "Новосибирск"
	dev.Employment.Type = "FULL"
	dev.WorkFormats = []struct {
		Elements []string `json:"workFormatsElement"`
	}{{Elements: []string{"REMOTE", "HYBRID"}}}
	dev.PublicationTime.Value = "2026-07-06T20:42:48.702+03:00"
	dev.Compensation = hhCompensation{From: i64(200000), To: i64(300000), CurrencyCode: "RUR", Gross: boolp(true)}

	ad := hhVac(999, "Promoted elsewhere", "AdCo")
	ad.IsAdv = true

	fake := &hhFake{searchByPage: map[int][]hhVacancy{0: {dev, ad}}}
	jobs, err := NewHH(fake).Fetch(context.Background(), CompanyEntry{Provider: "hh", Board: "96"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 1 {
		t.Fatalf("len(jobs) = %d, want 1 (ad skipped)", len(jobs))
	}
	j := jobs[0]
	if j.ExternalID != "101" || j.Title != "Go Developer" || j.Company != "Контур" {
		t.Errorf("id/title/company wrong: %q / %q / %q", j.ExternalID, j.Title, j.Company)
	}
	if j.URL != "https://hh.ru/vacancy/101" || j.Location != "Новосибирск" {
		t.Errorf("url/location wrong: %q / %q", j.URL, j.Location)
	}
	if !j.Remote || j.WorkMode != "remote" {
		t.Errorf("workFormats REMOTE → Remote=%v WorkMode=%q, want true/remote", j.Remote, j.WorkMode)
	}
	if j.EmploymentType != "full_time" {
		t.Errorf("EmploymentType = %q, want full_time", j.EmploymentType)
	}
	if j.PostedAt == nil || j.PostedAt.Format("2006-01-02") != "2026-07-06" {
		t.Errorf("PostedAt = %v, want 2026-07-06", j.PostedAt)
	}
	// Fetch is list-only: the salary the list carries is folded in, but there is no body yet.
	if !strings.Contains(j.Description, "200000–300000 RUR") || !strings.Contains(j.Description, "до вычета налогов") {
		t.Errorf("salary paragraph missing from description: %q", j.Description)
	}
}

func TestHHWorkModeAndEmploymentMapping(t *testing.T) {
	wf := func(els ...string) []struct {
		Elements []string `json:"workFormatsElement"`
	} {
		return []struct {
			Elements []string `json:"workFormatsElement"`
		}{{Elements: els}}
	}
	cases := []struct {
		formats  []string
		wantMode string
	}{
		{[]string{"ON_SITE", "HYBRID"}, "hybrid"},
		{[]string{"ON_SITE"}, "onsite"},
		{[]string{"REMOTE", "ON_SITE"}, "remote"},
		{nil, ""},
	}
	for _, c := range cases {
		v := hhVac(1, "T", "Co")
		v.WorkFormats = wf(c.formats...)
		if c.formats == nil {
			v.WorkFormats = nil
		}
		if got := v.workMode(); got != c.wantMode {
			t.Errorf("workMode(%v) = %q, want %q", c.formats, got, c.wantMode)
		}
	}
	for typ, want := range map[string]string{"FULL": "full_time", "PART": "part_time", "PROJECT": "contract", "PROBATION": ""} {
		if got := hhEmploymentType(typ); got != want {
			t.Errorf("hhEmploymentType(%q) = %q, want %q", typ, got, want)
		}
	}
}

func TestHHCleansCompanyOrgSuffix(t *testing.T) {
	v := hhVac(1, "T", "HeadHunter::Analytics/Data Science")
	j, ok := v.toJob()
	if !ok || j.Company != "HeadHunter" {
		t.Errorf("company = %q, want HeadHunter (org-path suffix stripped)", j.Company)
	}
	// A clean name (no "::") is untouched.
	if got := hhCompanyName("МТС Банк. Головной офис"); got != "МТС Банк. Головной офис" {
		t.Errorf("clean company altered: %q", got)
	}
}

func TestHHDropsUnusablePostings(t *testing.T) {
	noCompany := hhVac(1, "T", "")
	noID := hhVac(0, "T", "Co")
	fake := &hhFake{searchByPage: map[int][]hhVacancy{0: {hhVac(2, "Ok", "Co"), noCompany, noID}}}
	jobs, err := NewHH(fake).Fetch(context.Background(), CompanyEntry{Board: "96"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 1 || jobs[0].ExternalID != "2" {
		t.Fatalf("want only the usable posting; got %d jobs", len(jobs))
	}
}

func TestHHFetchNewHydratesOnlyNew(t *testing.T) {
	newV := hhVac(101, "New role", "Co")
	seenV := hhVac(202, "Seen role", "Co")
	failV := hhVac(303, "Detail fails", "Co")
	fake := &hhFake{
		searchByPage: map[int][]hhVacancy{0: {newV, seenV, failV}},
		detailByID:   map[string]string{"101": "<p>Full body for the new role.</p>"},
		detailErr:    map[string]bool{"303": true},
	}
	seen := func(id string) bool { return id == "202" }
	jobs, err := NewHH(fake).(HydratingSource).FetchNew(context.Background(), CompanyEntry{Board: "96"}, seen)
	if err != nil {
		t.Fatalf("FetchNew: %v", err)
	}
	if len(jobs) != 2 {
		t.Fatalf("len(jobs) = %d, want 2", len(jobs))
	}
	byID := map[string]Job{}
	for _, j := range jobs {
		byID[j.ExternalID] = j
	}
	// The new posting is hydrated with its body; the seen one is a SeenRefresh with no detail fetch.
	if d := byID["101"].Description; !strings.Contains(d, "Full body for the new role") {
		t.Errorf("new posting not hydrated: %q", d)
	}
	if byID["101"].SeenRefresh {
		t.Error("new posting must not be marked SeenRefresh")
	}
	if !byID["202"].SeenRefresh {
		t.Error("seen posting must be marked SeenRefresh")
	}
	// Only the new and the (attempted) failing posting hit the detail page; the seen one is skipped.
	if slices.Contains(fake.detailHits, "202") {
		t.Errorf("seen posting should not fetch detail; detail hits = %v", fake.detailHits)
	}
	// A detail failure defers the posting: stored list-only it would be seen and never hydrated.
	if _, ok := byID["303"]; ok {
		t.Error("posting with failing detail must be deferred, not emitted list-only")
	}
}

// hhNewRoles builds n new vacancies (ids from 1) and the detail bodies for those in ok.
func hhNewRoles(n int, ok func(id int) bool) *hhFake {
	fake := &hhFake{searchByPage: map[int][]hhVacancy{}, detailByID: map[string]string{}}
	for id := 1; id <= n; id++ {
		fake.searchByPage[0] = append(fake.searchByPage[0], hhVac(int64(id), "Role", "Co"))
		if ok(id) {
			fake.detailByID[strconv.Itoa(id)] = "<p>Body.</p>"
		}
	}
	return fake
}

func hhNone(string) bool { return false }

func TestHHDetailBudgetIsSharedAcrossRolesAndDefersTheRest(t *testing.T) {
	fake := hhNewRoles(4, func(int) bool { return true })
	src := hh{http: fake, detailHTTP: fake, details: &hhDetailRun{budget: 3}}
	first, err := src.FetchNew(context.Background(), CompanyEntry{Board: "96"}, hhNone)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 3 || len(fake.detailHits) != 3 {
		t.Fatalf("first role: %d jobs from %d vacancy pages, want 3 from 3", len(first), len(fake.detailHits))
	}
	for _, j := range first {
		if !strings.Contains(j.Description, "Body.") {
			t.Errorf("posting %s emitted without its body", j.ExternalID)
		}
	}
	// The second role of the same run finds the budget spent and asks for nothing.
	second, err := src.FetchNew(context.Background(), CompanyEntry{Board: "124"}, hhNone)
	if err != nil {
		t.Fatal(err)
	}
	if len(second) != 0 || len(fake.detailHits) != 3 {
		t.Errorf("second role: %d jobs, %d vacancy pages in total; want 0 and 3", len(second), len(fake.detailHits))
	}
}

func TestHHStopsHydratingAfterARunOfPagesWithoutAPosting(t *testing.T) {
	// A captcha is a 200 page with no JobPosting: every vacancy page misses.
	fake := hhNewRoles(hhDetailMissLimit+40, func(int) bool { return false })
	src := hh{http: fake, detailHTTP: fake, details: &hhDetailRun{budget: 1000}}
	jobs, err := src.FetchNew(context.Background(), CompanyEntry{Board: "96"}, hhNone)
	// A role that read none of the pages it needed is an outage, not a quiet crawl.
	if err == nil || len(jobs) != 0 {
		t.Errorf("jobs = %d, err = %v; want no jobs and an error", len(jobs), err)
	}
	// Requests already in flight when the limit is reached still land, hence the worker slack.
	if max := hhDetailMissLimit + defaultDetailWorkers; len(fake.detailHits) > max {
		t.Errorf("%d vacancy pages requested after the run should have stopped (limit %d)", len(fake.detailHits), max)
	}
	// A later role of the stopped run asks for nothing and fails the same way.
	asked := len(fake.detailHits)
	if _, err := src.FetchNew(context.Background(), CompanyEntry{Board: "124"}, hhNone); err == nil {
		t.Error("a role with new postings in a stopped run must fail")
	}
	if len(fake.detailHits) != asked {
		t.Errorf("a stopped run requested %d more vacancy pages", len(fake.detailHits)-asked)
	}
}

func TestHHSeenPostingsAreRefreshedWhenTheBudgetIsSpent(t *testing.T) {
	fake := hhNewRoles(3, func(int) bool { return true })
	src := hh{http: fake, detailHTTP: fake, details: &hhDetailRun{budget: 0}}
	jobs, err := src.FetchNew(context.Background(), CompanyEntry{Board: "96"},
		func(id string) bool { return id == "2" })
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || jobs[0].ExternalID != "2" || !jobs[0].SeenRefresh {
		t.Errorf("jobs = %+v, want only the seen posting as a SeenRefresh", jobs)
	}
	if len(fake.detailHits) != 0 {
		t.Errorf("vacancy pages requested with no budget: %v", fake.detailHits)
	}
}

func TestHHAnIsolatedMissDoesNotStopTheRun(t *testing.T) {
	r := &hhDetailRun{budget: 100}
	for i := 0; i < 3*hhDetailMissLimit; i++ {
		if r.acquire() != hhDetailGranted {
			t.Fatalf("run stopped at request %d on misses that were never consecutive", i)
		}
		r.settle(i%hhDetailMissLimit != 0)
	}
}

// hhListingOnlyFake serves only the search/listing page, one vacancy on page 0 and an empty
// page thereafter (so crawl() stops after confirming the end). A detail request reaching it is
// a wiring bug (listing and detail must be on separate getters), so it records what it saw
// rather than silently answering it.
type hhListingOnlyFake struct {
	hits []string
}

func (f *hhListingOnlyFake) GetHTML(_ context.Context, u string) (*html.Node, error) {
	f.hits = append(f.hits, u)
	pu, err := url.Parse(u)
	if err != nil {
		return nil, err
	}
	if pu.Query().Get("page") != "0" {
		return html.Parse(strings.NewReader(hhSearchHTML(nil)))
	}
	return html.Parse(strings.NewReader(hhSearchHTML([]hhVacancy{hhVac(101, "New role", "Co")})))
}

// hhDetailOnlyFake serves only vacancy detail pages, recording which URLs it was asked for.
type hhDetailOnlyFake struct {
	hits []string
}

func (f *hhDetailOnlyFake) GetHTML(_ context.Context, u string) (*html.Node, error) {
	f.hits = append(f.hits, u)
	return html.Parse(strings.NewReader(hhDetailHTML("<p>Full body.</p>")))
}

func TestHHWithDetailGetterSplitsListingAndDetailTransports(t *testing.T) {
	listing := &hhListingOnlyFake{}
	detail := &hhDetailOnlyFake{}
	seen := func(string) bool { return false }

	jobs, err := NewHHWithDetailGetter(listing, detail).(HydratingSource).
		FetchNew(context.Background(), CompanyEntry{Board: "96"}, seen)
	if err != nil {
		t.Fatalf("FetchNew: %v", err)
	}
	if len(jobs) != 1 {
		t.Fatalf("len(jobs) = %d, want 1", len(jobs))
	}
	if !strings.Contains(jobs[0].Description, "Full body") {
		t.Errorf("job not hydrated from the detail getter: %q", jobs[0].Description)
	}
	for _, u := range listing.hits {
		if !strings.Contains(u, "/search/vacancy") {
			t.Errorf("listing getter received a non-listing request: %q (all hits = %v)", u, listing.hits)
		}
	}
	if len(listing.hits) == 0 {
		t.Error("listing getter received no requests")
	}
	if len(detail.hits) != 1 || !strings.Contains(detail.hits[0], "/vacancy/101") {
		t.Errorf("detail getter hits = %v, want exactly one /vacancy/101 request", detail.hits)
	}
}

func TestHHPaginatesAndStops(t *testing.T) {
	full := make([]hhVacancy, hhPageSize)
	for i := range full {
		full[i] = hhVac(int64(1000+i), "T", "Co")
	}
	short := []hhVacancy{hhVac(1, "T", "Co"), hhVac(2, "T", "Co")}
	fake := &hhFake{searchByPage: map[int][]hhVacancy{0: full, 1: short}} // page 2 absent → empty → stop
	jobs, err := NewHH(fake).Fetch(context.Background(), CompanyEntry{Board: "96"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if !slices.Equal(fake.searchPages, []int{0, 1, 2}) {
		t.Errorf("requested pages = %v, want [0 1 2] (0/1 full/short, 2 empty stops)", fake.searchPages)
	}
	if len(jobs) != hhPageSize+2 {
		t.Errorf("len(jobs) = %d, want %d", len(jobs), hhPageSize+2)
	}
}

func TestHHFirstPageFailureIsBoardError(t *testing.T) {
	fake := &hhFake{searchByPage: map[int][]hhVacancy{}} // page 0 yields empty state, not an error
	// An empty first page is not an error — it is a role with no fresh vacancies.
	jobs, err := NewHH(fake).Fetch(context.Background(), CompanyEntry{Board: "96"})
	if err != nil || len(jobs) != 0 {
		t.Fatalf("empty first page: jobs=%d err=%v, want 0/nil", len(jobs), err)
	}
}

func TestHHProviderRegisteredAndAggregator(t *testing.T) {
	if got := NewHH(nil).Provider(); got != "hh" {
		t.Errorf("Provider() = %q, want hh", got)
	}
	if _, ok := All(nil)["hh"]; !ok {
		t.Error("All() should register provider hh")
	}
	if !slices.Contains(FilterableProviders(), "hh") {
		t.Error("FilterableProviders() should include hh")
	}
	if !slices.Contains(AggregatorProviders(All(nil)), "hh") {
		t.Error("AggregatorProviders() should include hh (multi-company aggregator)")
	}
}

// hh deliberately does NOT earn fullBoardListing: hh.ru's own search UI caps a query's reachable
// depth at ~2000 results independent of a role's true count (confirmed live against a
// currently-configured board, see crawl's own comment in hhru.go), so treating that cap as a hard
// Fetch failure would fail a busy board's crawl on every run rather than surface a genuine
// truncation.
func TestHHNotRegisteredAsFullBoardListing(t *testing.T) {
	if _, ok := NewHH(nil).(fullBoardListing); ok {
		t.Error("hh should NOT implement the fullBoardListing marker (see hhru.go's own note)")
	}
	if FullBoardListingProviders(All(nil))["hh"] {
		t.Error("FullBoardListingProviders(All(nil)) should not include hh")
	}
}

// hhEndlessFake serves a fresh vacancy on every page requested, so it never yields a genuinely
// empty page.
type hhEndlessFake struct{ calls int }

func (f *hhEndlessFake) GetHTML(_ context.Context, u string) (*html.Node, error) {
	f.calls++
	pu, err := url.Parse(u)
	if err != nil {
		return nil, err
	}
	page, _ := strconv.Atoi(pu.Query().Get("page"))
	return html.Parse(strings.NewReader(hhSearchHTML([]hhVacancy{hhVac(int64(10000+page), "T", "Co")})))
}

// A role busy enough to exhaust hhMaxPages without a genuinely empty page is NOT a Fetch failure
// — that is hh.ru's own search depth cap, not evidence of a truncated crawl (see crawl's comment
// in hhru.go). The walk returns everything gathered up to the cap as an ordinary success.
func TestHHFetchSucceedsWhenARoleExhaustsThePageCap(t *testing.T) {
	fake := &hhEndlessFake{}
	jobs, err := NewHH(fake).Fetch(context.Background(), CompanyEntry{Board: "96"})
	if err != nil {
		t.Fatalf("Fetch: %v, want a plain success capped at hhMaxPages", err)
	}
	if fake.calls != hhMaxPages {
		t.Errorf("got %d listing calls, want exactly %d (the cap, no more)", fake.calls, hhMaxPages)
	}
	if len(jobs) != hhMaxPages {
		t.Errorf("got %d jobs, want %d (one new vacancy per page up to the cap)", len(jobs), hhMaxPages)
	}
}

func TestHHDetailRunTellsASpentBudgetFromAStoppedRun(t *testing.T) {
	// The reason is fixed when the page is refused: a role turned away by the budget stays a
	// quiet deferral even if another role's misses stop the run a moment later.
	r := &hhDetailRun{budget: hhDetailMissLimit}
	for range hhDetailMissLimit - 1 {
		r.acquire()
		r.settle(false)
	}
	r.acquire()
	if got := r.acquire(); got != hhDetailBudgetSpent {
		t.Errorf("acquire past the budget = %v, want hhDetailBudgetSpent", got)
	}
	r.settle(false) // the last in-flight page misses and stops the run
	if got := r.acquire(); got != hhDetailRunStopped {
		t.Errorf("acquire after the stop = %v, want hhDetailRunStopped", got)
	}
}
