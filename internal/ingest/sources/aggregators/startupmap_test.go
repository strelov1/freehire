package aggregators

import (
	"context"
	"embed"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"

	xhtml "golang.org/x/net/html"

	"github.com/strelov1/freehire/internal/ingest/sources/kit"
	"github.com/strelov1/freehire/internal/platform/json"
)

//go:embed testdata/startupmap
var startupmapFixtures embed.FS

type startupmapFake struct {
	listing string
	listErr error
	meta    map[string]string
	pages   map[string]string
	metaErr map[string]error
	pageErr map[string]error

	mu       sync.Mutex
	jsonURLs []string
	htmlURLs []string
}

func (f *startupmapFake) GetStream(_ context.Context, _ string, _ string, fn func(io.Reader) error) error {
	if f.listErr != nil {
		return f.listErr
	}
	return fn(strings.NewReader(f.listing))
}

func (f *startupmapFake) GetJSON(_ context.Context, u string, v any) error {
	f.mu.Lock()
	f.jsonURLs = append(f.jsonURLs, u)
	f.mu.Unlock()
	id := u[strings.LastIndex(u, "/")+1:]
	if err := f.metaErr[id]; err != nil {
		return err
	}
	body, ok := f.meta[id]
	if !ok {
		return &kit.StatusError{Method: "GET", Code: 404, URL: u}
	}
	return json.Unmarshal([]byte(body), v)
}

func (f *startupmapFake) GetHTML(_ context.Context, u string) (*xhtml.Node, error) {
	f.mu.Lock()
	f.htmlURLs = append(f.htmlURLs, u)
	f.mu.Unlock()
	code := u[strings.LastIndex(u, "/")+1:]
	if err := f.pageErr[code]; err != nil {
		return nil, err
	}
	body, ok := f.pages[code]
	if !ok {
		return nil, &kit.StatusError{Method: "GET", Code: 404, URL: u}
	}
	return xhtml.Parse(strings.NewReader(body))
}

func startupmapFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := startupmapFixtures.ReadFile("testdata/startupmap/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func newStartupmapFake(t *testing.T) *startupmapFake {
	t.Helper()
	return &startupmapFake{
		listing: startupmapFixture(t, "listing.json"),
		meta: map[string]string{
			"new-2":  `{"jobs_id":"new-2","url_code":"5ttvybc4zc"}`,
			"gone-3": `{}`,
		},
		pages:   map[string]string{"5ttvybc4zc": startupmapFixture(t, "job.html")},
		metaErr: map[string]error{"gone-3": &kit.StatusError{Method: "GET", Code: 404}},
		pageErr: map[string]error{},
	}
}

func TestStartupmapHydratesNewAndRefreshesSeen(t *testing.T) {
	f := newStartupmapFake(t)
	if _, ok := NewStartupmap(f).(interface{ FullCatalog() }); !ok {
		t.Fatal("startupmap must be a full catalogue: the API feed lists every live posting")
	}
	seen := func(id string) bool { return id == "seen-1" }
	jobs, err := (startupmap{http: f}).FetchNew(context.Background(), kit.CompanyEntry{}, seen)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]kit.Job{}
	for _, j := range jobs {
		byID[j.ExternalID] = j
	}
	if len(jobs) != 2 {
		t.Fatalf("jobs = %+v, want seen refresh + hydrated new (404 gone)", jobs)
	}
	if r := byID["seen-1"]; !r.SeenRefresh || r.Title != "Seen Role" {
		t.Errorf("seen = %+v", r)
	}
	j := byID["new-2"]
	if j.SeenRefresh || j.Title != "Software Engineer - Physical Reasoning" || j.Company != "Flink Robotics" {
		t.Errorf("job identity = %+v", j)
	}
	if j.URL != "https://startupmap.one/job/software-engineer-physical-reasoning-flink-robotics-5ttvybc4zc" {
		t.Errorf("URL = %q", j.URL)
	}
	if j.CompanyWebsite != "https://flink.so" {
		t.Errorf("company website = %q", j.CompanyWebsite)
	}
	if j.Location != "Zurich" || !slices.Equal(j.Countries, []string{"ch"}) || !slices.Equal(j.FallbackCountries, []string{"ch"}) {
		t.Errorf("location = %q countries = %v fallback = %v", j.Location, j.Countries, j.FallbackCountries)
	}
	if j.PostedAt == nil || j.PostedAt.UTC().Format("2006-01-02") != "2026-12-19" {
		t.Errorf("posted at = %v", j.PostedAt)
	}
	if len(j.Skills) != 2 || !strings.Contains(j.Description, "autonomous robots") || !strings.Contains(j.Description, "<strong>") {
		t.Errorf("skills=%v description=%q", j.Skills, j.Description)
	}
	if !slices.Contains(f.jsonURLs, "https://startupmap.one/api/jobs/new-2") {
		t.Errorf("meta calls = %v", f.jsonURLs)
	}
	if !slices.Contains(f.htmlURLs, "https://startupmap.one/job/5ttvybc4zc") {
		t.Errorf("page calls = %v", f.htmlURLs)
	}
	for _, u := range f.jsonURLs {
		if strings.Contains(u, "seen-1") {
			t.Errorf("fetched meta of seen posting: %s", u)
		}
	}
}

func TestStartupmapUsesListingLocationBeforeEmployerOffice(t *testing.T) {
	f := newStartupmapFake(t)
	f.listing = `[{"jobs_id":"new-2","job_title":"Field Engineer","location_display":"Germany","is_remote":false}]`
	f.pages["5ttvybc4zc"] = startupmapFixture(t, "job_listing_location.html")
	jobs, err := (startupmap{http: f}).FetchNew(context.Background(), kit.CompanyEntry{}, func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 {
		t.Fatalf("jobs = %+v, want one", jobs)
	}
	j := jobs[0]
	if j.Location != "Germany" {
		t.Errorf("Location = %q, want the listing location Germany before the Zurich office", j.Location)
	}
	if len(j.Countries) != 0 || !slices.Equal(j.FallbackCountries, []string{"ch"}) {
		t.Errorf("Countries = %v FallbackCountries = %v, want no authoritative country and employer-country fallback ch", j.Countries, j.FallbackCountries)
	}
}

func TestStartupmapKeepsEmployerCountryAsFallbackOnly(t *testing.T) {
	f := newStartupmapFake(t)
	f.listing = `[{"jobs_id":"new-2","job_title":"Backend Engineer","location_display":"Berlin","is_remote":false}]`
	f.pages["5ttvybc4zc"] = startupmapFixture(t, "job_germany.html")
	jobs, err := (startupmap{http: f}).FetchNew(context.Background(), kit.CompanyEntry{}, func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 {
		t.Fatalf("jobs = %+v, want one", jobs)
	}
	j := jobs[0]
	if j.Location != "Berlin" || !slices.Equal(j.Countries, []string{"de"}) || !slices.Equal(j.FallbackCountries, []string{"ch"}) {
		t.Errorf("location = %q countries = %v fallback = %v, want Berlin/de with ch fallback", j.Location, j.Countries, j.FallbackCountries)
	}
}

func TestStartupmapIngestsPostingWithEmptyDescription(t *testing.T) {
	f := newStartupmapFake(t)
	f.listing = `[{"jobs_id":"no-desc","job_title":"Founding Engineer","location_display":"Leuven","is_remote":false}]`
	f.meta["no-desc"] = `{"url_code":"abc"}`
	f.pages["abc"] = `<html><body>
<script id="__job__" type="application/json">{"jobsId":"no-desc","urlCode":"abc","closed":false,"job":{"jobs_id":"no-desc","job_title":"Founding Engineer","location_display":"Leuven","job_country":"Belgium"},"text":{"description":"","facts":{}}}</script>
<script id="__startup__" type="application/json">{"canonical":"https://startupmap.one/job/founding-engineer-acme-abc","startup":{"name":"Acme","country":"Belgium","office_city":"Leuven"}}</script>
</body></html>`
	jobs, err := (startupmap{http: f}).FetchNew(context.Background(), kit.CompanyEntry{}, func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || jobs[0].Company != "Acme" || jobs[0].Description != "" {
		t.Fatalf("jobs = %+v, want Acme posting with empty body", jobs)
	}
	if jobs[0].URL != "https://startupmap.one/job/founding-engineer-acme-abc" {
		t.Errorf("URL = %q", jobs[0].URL)
	}
}

func TestStartupmapSkipsClosedPosting(t *testing.T) {
	f := newStartupmapFake(t)
	f.listing = `[{"jobs_id":"new-2","job_title":"Software Engineer"}]`
	f.pages["5ttvybc4zc"] = strings.Replace(startupmapFixture(t, "job.html"), `"closed": false`, `"closed": true`, 1)
	jobs, err := (startupmap{http: f}).FetchNew(context.Background(), kit.CompanyEntry{}, func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 0 {
		t.Fatalf("jobs = %+v, want closed posting skipped", jobs)
	}
}

func TestStartupmapClosesDisappearedEmployer(t *testing.T) {
	f := newStartupmapFake(t)
	f.listing = `[{"jobs_id":"still-there","job_title":"Survivor","location_display":"Lisbon"}]`
	seen := func(id string) bool { return id == "still-there" || id == "departed-employer-job" }
	jobs, err := (startupmap{http: f}).FetchNew(context.Background(), kit.CompanyEntry{}, seen)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || jobs[0].ExternalID != "still-there" || !jobs[0].SeenRefresh {
		t.Fatalf("jobs = %+v, want only the surviving employer's seen refresh; the departed employer's last posting is omitted for the source sweep", jobs)
	}
}

func TestStartupmapKeepsDeferredIdentitiesPastBudget(t *testing.T) {
	old := startupmapHydration.MaxNewPerRun
	startupmapHydration.MaxNewPerRun = 1
	t.Cleanup(func() { startupmapHydration.MaxNewPerRun = old })

	f := newStartupmapFake(t)
	seen := func(id string) bool { return id == "seen-1" }
	jobs, err := (startupmap{http: f}).FetchNew(context.Background(), kit.CompanyEntry{}, seen)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 3 {
		t.Fatalf("jobs = %+v, want seen refresh, hydrated new posting and deferred identity", jobs)
	}
	deferred := map[string]bool{}
	for _, j := range jobs {
		if j.Deferred {
			if !j.Unreadable || j.SeenRefresh || j.ExternalID == "" {
				t.Errorf("deferred identity = %+v", j)
			}
			deferred[j.ExternalID] = true
		}
	}
	if !deferred["gone-3"] {
		t.Errorf("deferred ids = %v, want gone-3 past the budget", deferred)
	}
}

func TestStartupmapFailsWhenNoDetailAnswers(t *testing.T) {
	f := newStartupmapFake(t)
	f.metaErr = map[string]error{"new-2": errors.New("connection refused")}
	f.metaErr["gone-3"] = errors.New("connection refused")
	f.listing = `[{"jobs_id":"new-2","job_title":"A"},{"jobs_id":"gone-3","job_title":"B"}]`
	if _, err := (startupmap{http: f}).FetchNew(context.Background(), kit.CompanyEntry{}, func(string) bool { return false }); err == nil {
		t.Fatal("want an error when no detail answers")
	}
}

func TestStartupmapFailsOnEmptyListing(t *testing.T) {
	f := newStartupmapFake(t)
	f.listing = `[]`
	if _, err := (startupmap{http: f}).FetchNew(context.Background(), kit.CompanyEntry{}, func(string) bool { return false }); err == nil {
		t.Fatal("want an error for an empty listing")
	}
}

func TestStartupmapListingFailureFailsCrawl(t *testing.T) {
	f := newStartupmapFake(t)
	f.listErr = errors.New("connection refused")
	if _, err := (startupmap{http: f}).FetchNew(context.Background(), kit.CompanyEntry{}, func(string) bool { return false }); err == nil {
		t.Fatal("want an error for a failed listing")
	}
}

func TestStartupmapDefersUnreadableDetailWhenAnotherAnswers(t *testing.T) {
	f := newStartupmapFake(t)
	f.listing = `[{"jobs_id":"new-2","job_title":"A"},{"jobs_id":"broken-4","job_title":"B"}]`
	f.pageErr = map[string]error{}
	f.meta["broken-4"] = `{"url_code":"broken"}`
	f.pageErr["broken"] = errors.New("timeout")
	jobs, err := (startupmap{http: f}).FetchNew(context.Background(), kit.CompanyEntry{}, func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 2 {
		t.Fatalf("jobs = %+v, want hydrated new-2 and deferred broken-4", jobs)
	}
	var found bool
	for _, j := range jobs {
		if j.ExternalID == "broken-4" && j.Deferred && j.Unreadable {
			found = true
		}
	}
	if !found {
		t.Errorf("missing deferred identity for broken-4: %+v", jobs)
	}
}

func TestStartupmapRejectsPageWithoutPayload(t *testing.T) {
	f := newStartupmapFake(t)
	f.listing = `[{"jobs_id":"new-2","job_title":"A"}]`
	f.pages["5ttvybc4zc"] = `<html><body>no posting</body></html>`
	if _, err := (startupmap{http: f}).FetchNew(context.Background(), kit.CompanyEntry{}, func(string) bool { return false }); err == nil {
		t.Fatal("want an error when the only listing page has no payload")
	}
}
