package aggregators

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/strelov1/freehire/internal/ingest/sources/kit"
	"github.com/strelov1/freehire/internal/platform/json"
	"golang.org/x/time/rate"
)

// worknewFake serves the sitemap fixture and answers the Softr proxy from a recordId-keyed
// fixture of live job-details responses (2026-12-06). The proxy URL is the same for every
// posting; the record is named only inside the forwarded URL in the body.
type worknewFake struct {
	t           *testing.T
	sitemapErr  error
	sitemapBody []byte
	detailErr   error
	mu          sync.Mutex
	detailCalls []string
}

func (f *worknewFake) GetXML(_ context.Context, u string, v any) error {
	if f.sitemapErr != nil {
		return f.sitemapErr
	}
	if u != worknewSitemapURL {
		return fmt.Errorf("unexpected sitemap url %s", u)
	}
	if f.sitemapBody != nil {
		return xml.Unmarshal(f.sitemapBody, v)
	}
	b, err := os.ReadFile("testdata/worknew/sitemap.xml")
	if err != nil {
		f.t.Fatal(err)
	}
	return xml.Unmarshal(b, v)
}

func (f *worknewFake) PostJSON(_ context.Context, u string, body, v any) error {
	if u != worknewProxyURL {
		return fmt.Errorf("unexpected proxy url %s", u)
	}
	req, ok := body.(worknewProxyRequest)
	if !ok || req.Method != http.MethodGet {
		return fmt.Errorf("unexpected proxy body %#v", body)
	}
	forwarded, err := url.Parse(req.URL)
	if err != nil || forwarded.Query().Get("scope") != "public" {
		return fmt.Errorf("unexpected forwarded url %q", req.URL)
	}
	id := forwarded.Query().Get("recordId")
	f.mu.Lock()
	f.detailCalls = append(f.detailCalls, id)
	f.mu.Unlock()
	if f.detailErr != nil {
		return f.detailErr
	}
	b, err := os.ReadFile("testdata/worknew/details.json")
	if err != nil {
		f.t.Fatal(err)
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(b, &all); err != nil {
		f.t.Fatal(err)
	}
	raw, ok := all[id]
	if !ok {
		return fmt.Errorf("no fixture for %s", id)
	}
	return json.Unmarshal(raw, v)
}

func newTestWorkNew(t *testing.T) (worknew, *worknewFake) {
	t.Helper()
	fake := &worknewFake{t: t}
	s := NewWorkNew(fake).(worknew)
	s.limiter = rate.NewLimiter(rate.Inf, 1)
	return s, fake
}

func worknewByID(jobs []kit.Job) map[string]kit.Job {
	out := make(map[string]kit.Job, len(jobs))
	for _, j := range jobs {
		out[j.ExternalID] = j
	}
	return out
}

func TestWorkNewEmptySitemapFailsTheCrawl(t *testing.T) {
	s, fake := newTestWorkNew(t)
	fake.sitemapBody = []byte(`<urlset><url><loc>https://www.worknew.co/</loc></url></urlset>`)
	if _, err := s.Fetch(context.Background(), kit.CompanyEntry{Provider: "worknew"}); err == nil {
		t.Fatal("a sitemap naming no posting must fail the crawl, or the full-catalogue sweep closes everything")
	}
}

func keys(m map[string]kit.Job) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestWorkNewIsABoardlessHydratingAggregator(t *testing.T) {
	s := NewWorkNew(&worknewFake{t: t})
	if s.Provider() != "worknew" {
		t.Fatalf("provider = %q", s.Provider())
	}
	if _, ok := s.(interface{ Boardless() }); !ok {
		t.Error("worknew must be boardless: one sitemap names every posting")
	}
	if _, ok := s.(interface{ Aggregator() }); !ok {
		t.Error("worknew must be an aggregator: the end client is read per posting")
	}
	if _, ok := s.(interface{ FullCatalog() }); !ok {
		t.Error("worknew must be a full catalogue: the sitemap names every open posting, so the sweep may close by source")
	}
	if _, ok := s.(kit.HydratingSource); !ok {
		t.Error("worknew must be a HydratingSource: the body costs a request")
	}
}

func TestWorkNewMapsOpenPostings(t *testing.T) {
	s, _ := newTestWorkNew(t)
	jobs, err := s.FetchNew(context.Background(), kit.CompanyEntry{Provider: "worknew"}, func(string) bool { return false })
	if err != nil {
		t.Fatalf("FetchNew: %v", err)
	}
	got := worknewByID(jobs)
	if len(jobs) != 4 {
		t.Fatalf("jobs = %d %v, want the 4 open postings (closed status, missing record and non-record URLs dropped)", len(jobs), keys(got))
	}

	k := got["recDxYZBvMpyjNSvv"]
	if k.Title != "Senior Test Engineer" || k.Company != "Kadaster" || k.Location != "Arnhem" ||
		k.URL != "https://www.worknew.co/job/kadaster-senior-test-engineer/r/recDxYZBvMpyjNSvv" {
		t.Errorf("Kadaster posting = %q %q %q %q", k.Title, k.Company, k.Location, k.URL)
	}
	if k.EmploymentType != "contract" || len(k.Engagement) != 0 || !k.IsTechHint {
		t.Errorf("Kadaster type/engagement/tech = %q %v %v", k.EmploymentType, k.Engagement, k.IsTechHint)
	}
	if k.SalaryMin == nil || *k.SalaryMin != 90 || k.SalaryMax != nil || k.SalaryPeriod != "hour" || k.SalaryCurrency != "EUR" {
		t.Errorf("Kadaster rate = %v-%v %s/%s, want from €90 an hour", k.SalaryMin, k.SalaryMax, k.SalaryCurrency, k.SalaryPeriod)
	}
	if k.PostedAt == nil || k.ApplicationDeadline == nil || k.ApplicationDeadline.Format("2006-01-02") != "2026-12-06" {
		t.Errorf("Kadaster posted/deadline = %v %v", k.PostedAt, k.ApplicationDeadline)
	}
	if len(k.FallbackCountries) != 1 || k.FallbackCountries[0] != "nl" {
		t.Errorf("Kadaster fallback countries = %v", k.FallbackCountries)
	}
	for _, want := range []string{"Robot Framework", "<h2>Eisen</h2>", "ISTQB Full Advanced", "Omvang: 40 uur per week", "Contractvorm: Detachering"} {
		if !strings.Contains(k.Description, want) {
			t.Errorf("Kadaster description lacks %q", want)
		}
	}

	anon := got["rec3fY5JkWcbWcjuA"]
	if anon.Company != "WorkNew" {
		t.Errorf("a posting naming no client = company %q, want WorkNew", anon.Company)
	}
	if anon.SalaryMin == nil || *anon.SalaryMin != 6300 || anon.SalaryMax == nil || *anon.SalaryMax != 6800 || anon.SalaryPeriod != "month" {
		t.Errorf("monthly rate = %v-%v/%s", anon.SalaryMin, anon.SalaryMax, anon.SalaryPeriod)
	}

	free := got["rec28zX6w6mahY1Hm"]
	if len(free.Engagement) != 1 || free.Engagement[0] != "zzp" || free.IsTechHint {
		t.Errorf("freelance posting engagement/tech = %v %v", free.Engagement, free.IsTechHint)
	}
	if free.SalaryMin != nil || free.SalaryMax != nil || free.SalaryPeriod != "" {
		t.Errorf("a posting with no published rate has salary %v-%v/%s", free.SalaryMin, free.SalaryMax, free.SalaryPeriod)
	}

	upTo := got["recF8GD89y8KhFrvs"]
	if upTo.SalaryMin != nil || upTo.SalaryMax == nil || *upTo.SalaryMax != 115 {
		t.Errorf("an up-to rate = %v-%v, want up to 115", upTo.SalaryMin, upTo.SalaryMax)
	}
}

func TestWorkNewHydratesMostRecentlyModifiedFirst(t *testing.T) {
	s, _ := newTestWorkNew(t)
	s.maxNewPerRun = 1
	jobs, err := s.FetchNew(context.Background(), kit.CompanyEntry{Provider: "worknew"}, func(string) bool { return false })
	if err != nil {
		t.Fatalf("FetchNew: %v", err)
	}
	if len(jobs) != 1 || jobs[0].ExternalID != "recDxYZBvMpyjNSvv" {
		t.Fatalf("jobs = %+v, want only the latest-modified posting", jobs)
	}
}

func TestWorkNewRefreshesSeenPostingsWithoutADetailRequest(t *testing.T) {
	s, fake := newTestWorkNew(t)
	jobs, err := s.FetchNew(context.Background(), kit.CompanyEntry{Provider: "worknew"}, func(string) bool { return true })
	if err != nil {
		t.Fatalf("FetchNew: %v", err)
	}
	if len(jobs) != 6 || len(fake.detailCalls) != 0 {
		t.Fatalf("jobs/detail requests = %d/%d, want 6 refreshes (one per distinct record) and no detail request", len(jobs), len(fake.detailCalls))
	}
	for _, j := range jobs {
		if !j.SeenRefresh {
			t.Errorf("%s is not a seen refresh", j.ExternalID)
		}
	}
}

func TestWorkNewFailsWhenNoDetailAnswers(t *testing.T) {
	s, fake := newTestWorkNew(t)
	fake.detailErr = errors.New("proxy: 404")
	if _, err := s.FetchNew(context.Background(), kit.CompanyEntry{Provider: "worknew"}, func(string) bool { return false }); err == nil {
		t.Fatal("a crawl whose every detail request fails (a rebuilt Softr page) must fail, not go quiet")
	}
}

func TestWorkNewSitemapFailureFailsTheCrawl(t *testing.T) {
	s, fake := newTestWorkNew(t)
	fake.sitemapErr = errors.New("503")
	if _, err := s.Fetch(context.Background(), kit.CompanyEntry{Provider: "worknew"}); err == nil {
		t.Fatal("a sitemap that cannot be read must fail the crawl")
	}
}

func TestWorkNewDeadlineIsTheAmsterdamDayAndMayBeInTheFuture(t *testing.T) {
	for in, want := range map[string]string{
		"2027-03-01T23:30:00.000Z": "2027-03-02", // 00:30 the next day in Amsterdam
		"2026-12-09T11:23:00.000Z": "2026-12-09",
	} {
		got := worknewDeadline(in)
		if got == nil || got.Format("2006-01-02") != want {
			t.Errorf("worknewDeadline(%q) = %v, want %s", in, got, want)
		}
	}
	for _, in := range []string{"", "soon"} {
		if got := worknewDeadline(in); got != nil {
			t.Errorf("worknewDeadline(%q) = %v, want nil", in, got)
		}
	}
}
