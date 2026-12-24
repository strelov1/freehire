package sources

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"
	"golang.org/x/net/html"
)

type levtechProj struct {
	ID       int
	Name     string
	Closed   bool
	Remote   int
	Dispatch bool
	Station  string
	Pref     string
}

// levtechListPage is a listing page the way the site serves it: the projects sit in the Next.js
// flight stream, under projectPage, cut into chunks at any byte.
func levtechListPage(projects ...levtechProj) string {
	items := []any{}
	for _, p := range projects {
		contract := levtechSubcontract
		if p.Dispatch {
			contract = 2
		}
		items = append(items, map[string]any{
			"baseData": map[string]any{
				"contractType": contract, "id": p.ID, "name": p.Name,
				"payUpperLimit": 900000, "payType": 4,
				"stationName": p.Station, "stationPrefectureName": p.Pref,
				"skills": []any{},
			},
			"isClosed":         p.Closed,
			"remoteWorkTypeId": map[string]any{"value": p.Remote},
		})
	}
	list, _ := json.Marshal(items)
	flight := `a:["$","$L1f",null,{"items":["decoy-not-a-project-list"],"projectPage":{"items":` + string(list) +
		`,"pagination":{"currentPage":1,"itemsPerPage":40,"totalPages":3061},"source":"matches"}}]` + "\n"
	var page strings.Builder
	page.WriteString("<html><body>")
	for _, chunk := range []string{flight[:len(flight)/2], flight[len(flight)/2:]} {
		encoded, _ := json.Marshal(chunk)
		page.WriteString("<script>self.__next_f.push([1," + string(encoded) + "])</script>")
	}
	page.WriteString("</body></html>")
	return page.String()
}

func levtechDetailPage(id int, unit, value, locality string) string {
	ld := map[string]any{
		"@context": "http://schema.org", "@type": "JobPosting",
		"title":       "x",
		"description": "<span>・単価：900,000／月</span><br><h2>◆職務内容</h2><br><h3>AWS環境の構築</h3>",
		"datePosted":  "2026-11-17",
		"url":         levtechDetailURL(fmt.Sprint(id)),
		"baseSalary": map[string]any{"@type": "MonetaryAmount", "currency": "JPY",
			"value": map[string]any{"@type": "QuantitativeValue", "unitText": unit, "value": value}},
		"jobLocation": map[string]any{"@type": "Place", "address": map[string]any{
			"addressCountry": "JP", "addressLocality": locality, "addressRegion": "愛知県"}},
	}
	b, _ := json.Marshal(ld)
	return `<html><head><script type="application/ld+json">` + string(b) + `</script></head><body></body></html>`
}

// levtechFake serves a fixed set of pages by URL; anything else is a 404.
type levtechFake struct {
	mu    sync.Mutex
	pages map[string]string
	fail  map[string]bool
	// refuse holds how many more times a URL answers 403 before it is served.
	refuse map[string]int
	asked  []string
}

func (f *levtechFake) GetHTML(_ context.Context, u string) (*html.Node, error) {
	f.mu.Lock()
	f.asked = append(f.asked, u)
	refused := f.refuse[u] > 0
	if refused {
		f.refuse[u]--
	}
	f.mu.Unlock()
	if refused {
		return nil, &StatusError{Method: "GET", Code: 403, URL: u}
	}
	if f.fail[u] {
		return nil, &StatusError{Method: "GET", Code: 503, URL: u}
	}
	body, ok := f.pages[u]
	if !ok {
		return nil, &StatusError{Method: "GET", Code: 404, URL: u}
	}
	return html.Parse(strings.NewReader(body))
}

func (f *levtechFake) details() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, u := range f.asked {
		if strings.Contains(u, "/project/detail/") {
			n++
		}
	}
	return n
}

func newLevtechFake() *levtechFake {
	return &levtechFake{
		fail:   map[string]bool{},
		refuse: map[string]int{},
		pages: map[string]string{
			levtechPageURL(1): levtechListPage(
				levtechProj{ID: 101, Name: "【AWS】AWS環境構築", Remote: 1, Station: "名古屋", Pref: "愛知県"},
				levtechProj{ID: 102, Name: "【Java】基幹システム開発", Remote: 2, Station: "渋谷", Pref: "東京都"}),
			levtechPageURL(2): levtechListPage(
				levtechProj{ID: 102, Name: "【Java】基幹システム開発", Remote: 2},
				levtechProj{ID: 103, Name: "【UI】UIデザイン", Remote: 999999999, Dispatch: true, Station: "新宿", Pref: "東京都"},
				levtechProj{ID: 900, Name: "closed", Closed: true}),
			levtechPageURL(3):       levtechListPage(levtechProj{ID: 901, Name: "closed", Closed: true}),
			levtechDetailURL("101"): levtechDetailPage(101, "MONTH", "770000", "名古屋市中村区"),
			levtechDetailURL("102"): levtechDetailPage(102, "MONTH", "900000", "渋谷区"),
			levtechDetailURL("103"): levtechDetailPage(103, "HOUR", "2800", "新宿区"),
		},
	}
}

func levtechByID(jobs []Job) map[string]Job {
	m := map[string]Job{}
	for _, j := range jobs {
		m[j.ExternalID] = j
	}
	return m
}

func TestLevtechWalksOpenPagesAndMapsFields(t *testing.T) {
	f := newLevtechFake()
	jobs, err := NewLevtech(f).Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatal(err)
	}
	got := levtechByID(jobs)
	if len(jobs) != 3 || len(got) != 3 {
		t.Fatalf("jobs = %d, want 3 (duplicate 102 collapsed, closed projects dropped): %+v", len(jobs), jobs)
	}
	a := got["101"]
	if a.Title != "【AWS】AWS環境構築" || a.Company != levtechCompany || a.URL != levtechDetailURL("101") {
		t.Errorf("101 identity = %+v", a)
	}
	if !a.Remote || a.WorkMode != "remote" || a.EmploymentType != "contract" || !a.IsTechHint {
		t.Errorf("101 facets: remote=%v mode=%q type=%q tech=%v", a.Remote, a.WorkMode, a.EmploymentType, a.IsTechHint)
	}
	if a.Location != "名古屋市中村区, 愛知県" || len(a.Countries) != 1 || a.Countries[0] != "jp" {
		t.Errorf("101 place = %q %v", a.Location, a.Countries)
	}
	if !strings.Contains(a.Description, "AWS環境の構築") {
		t.Errorf("101 body = %q", a.Description)
	}
	if a.SalaryMax == nil || *a.SalaryMax != 770000 || a.SalaryMin != nil || a.SalaryCurrency != "JPY" || a.SalaryPeriod != "month" {
		t.Errorf("101 salary = %v-%v %q %q", a.SalaryMin, a.SalaryMax, a.SalaryCurrency, a.SalaryPeriod)
	}
	if b := got["102"]; b.WorkMode != "hybrid" || b.Remote {
		t.Errorf("102 mode = %q remote=%v, want hybrid", b.WorkMode, b.Remote)
	}
	c := got["103"]
	if c.WorkMode != "" || c.EmploymentType != "" {
		t.Errorf("103 stated no arrangement and is a dispatch project: mode=%q type=%q", c.WorkMode, c.EmploymentType)
	}
	if c.SalaryMax == nil || *c.SalaryMax != 2800 || c.SalaryPeriod != "hour" {
		t.Errorf("103 salary = %v %q, want 2800 per hour", c.SalaryMax, c.SalaryPeriod)
	}
}

func TestLevtechSeenPostingCostsNoDetailRequest(t *testing.T) {
	f := newLevtechFake()
	seen := func(id string) bool { return id != "103" }
	jobs, err := NewLevtech(f).(levtech).FetchNew(context.Background(), CompanyEntry{}, seen)
	if err != nil {
		t.Fatal(err)
	}
	if n := f.details(); n != 1 {
		t.Errorf("detail requests = %d, want 1 (only the unseen posting)", n)
	}
	got := levtechByID(jobs)
	if !got["101"].SeenRefresh || !got["102"].SeenRefresh || got["103"].SeenRefresh || got["103"].Description == "" {
		t.Errorf("refresh flags wrong: %+v", got)
	}
}

func TestLevtechDetailGoneIsDroppedAndFailureDefers(t *testing.T) {
	f := newLevtechFake()
	delete(f.pages, levtechDetailURL("102")) // 404: the platform says it is gone
	f.fail[levtechDetailURL("103")] = true   // 503: unreadable, not gone
	jobs, err := NewLevtech(f).Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || jobs[0].ExternalID != "101" {
		t.Errorf("jobs = %+v, want only 101", jobs)
	}
}

func TestLevtechAllDetailsFailingFailsTheCrawl(t *testing.T) {
	f := newLevtechFake()
	for _, id := range []string{"101", "102", "103"} {
		f.fail[levtechDetailURL(id)] = true
	}
	if _, err := NewLevtech(f).Fetch(context.Background(), CompanyEntry{}); err == nil {
		t.Fatal("a crawl that listed postings and read none of them must fail")
	}
}

func TestLevtechDetailBudgetBoundsARun(t *testing.T) {
	f := &levtechFake{fail: map[string]bool{}, pages: map[string]string{}}
	var projs []levtechProj
	for i := 1; i <= levtechDetailBudget+5; i++ {
		projs = append(projs, levtechProj{ID: i, Name: "p"})
		f.pages[levtechDetailURL(fmt.Sprint(i))] = levtechDetailPage(i, "MONTH", "700000", "渋谷区")
	}
	f.pages[levtechPageURL(1)] = levtechListPage(projs...)
	f.pages[levtechPageURL(2)] = levtechListPage(levtechProj{ID: 9999, Closed: true})
	jobs, err := NewLevtech(f).Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatal(err)
	}
	if n := f.details(); n != levtechDetailBudget || len(jobs) != levtechDetailBudget {
		t.Errorf("detail requests = %d, jobs = %d, want %d each", n, len(jobs), levtechDetailBudget)
	}
}

func TestLevtechListingFailuresFailTheCrawl(t *testing.T) {
	f := newLevtechFake()
	f.fail[levtechPageURL(2)] = true
	if _, err := NewLevtech(f).Fetch(context.Background(), CompanyEntry{}); err == nil {
		t.Error("a failing later page must fail the crawl, not end it short")
	}

	f = newLevtechFake()
	f.pages[levtechPageURL(1)] = `<html><body>challenge</body></html>`
	if _, err := NewLevtech(f).Fetch(context.Background(), CompanyEntry{}); err == nil {
		t.Error("a page with no payload is not a results page")
	}

	f = newLevtechFake()
	f.pages[levtechPageURL(1)] = `<script>self.__next_f.push([1,"a:{\"projectPage\":{\"items\":null},\"facets\":[]}"])</script>`
	if _, err := NewLevtech(f).Fetch(context.Background(), CompanyEntry{}); err == nil {
		t.Error("an unrelated empty array was read as an empty results page")
	}

	f = newLevtechFake()
	f.pages[levtechPageURL(2)] = `<script>self.__next_f.push([1,"a:{\"projectPage\":{\"items\":[]}}"])</script>`
	if jobs, err := NewLevtech(f).Fetch(context.Background(), CompanyEntry{}); err == nil {
		t.Errorf("an empty page before the closed projects ended the list at %d postings", len(jobs))
	}
}

func TestLevtechIsBoardlessAggregator(t *testing.T) {
	s := NewLevtech(nil)
	if _, ok := s.(boardless); !ok {
		t.Error("levtech must be boardless")
	}
	if _, ok := s.(aggregator); !ok {
		t.Error("levtech must be an aggregator")
	}
}

func TestLevtechAsksARefusedExitAgain(t *testing.T) {
	f := newLevtechFake()
	f.refuse[levtechPageURL(2)] = 3
	f.refuse[levtechDetailURL("101")] = 2
	src := levtech{http: f, spent: new(atomic.Int64), refusedBackoff: time.Millisecond}
	jobs, err := src.Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatalf("a 403 from one rotating exit must be asked again, got %v", err)
	}
	if got := levtechByID(jobs); len(got) != 3 || got["101"].Description == "" {
		t.Fatalf("jobs = %+v, want all 3 with 101's body read after its refusals", jobs)
	}

	f = newLevtechFake()
	f.refuse[levtechPageURL(2)] = levtechRefusedRetries + 1
	src = levtech{http: f, spent: new(atomic.Int64), refusedBackoff: time.Millisecond}
	if _, err := src.Fetch(context.Background(), CompanyEntry{}); err == nil {
		t.Error("a page refused on every retry must still fail the crawl")
	}
}
