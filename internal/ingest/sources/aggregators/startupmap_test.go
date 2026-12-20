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

func startupmapID(u string) string { return u[strings.LastIndex(u, "/")+1:] }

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
	id := startupmapID(u)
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
	code := startupmapID(u)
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

func startupmapFetch(f *startupmapFake, seen func(string) bool) ([]kit.Job, error) {
	return (startupmap{http: f}).FetchNew(context.Background(), kit.CompanyEntry{}, seen)
}

func TestStartupmapHydratesNewAndRefreshesSeen(t *testing.T) {
	f := newStartupmapFake(t)
	jobs, err := startupmapFetch(f, func(id string) bool { return id == "seen-1" })
	if err != nil {
		t.Fatal(err)
	}
	byID := jobsByID(jobs)
	if len(jobs) != 2 {
		t.Fatalf("jobs = %+v, want seen refresh + hydrated new (404 gone)", jobs)
	}
	if r := byID["seen-1"]; !r.SeenRefresh || r.Title != "Seen Role" {
		t.Errorf("seen = %+v", r)
	}
	j := byID["new-2"]
	if j.SeenRefresh || j.Title != "Software Engineer - Physical Reasoning" || j.Company != "Flink Robotics" ||
		j.URL != "https://startupmap.one/job/software-engineer-physical-reasoning-flink-robotics-5ttvybc4zc" || j.CompanyWebsite != "https://flink.so" {
		t.Errorf("job identity = %+v", j)
	}
	if j.Location != "Zurich" || !slices.Equal(j.Countries, []string{"ch"}) || !slices.Equal(j.FallbackCountries, []string{"ch"}) {
		t.Errorf("location=%q countries=%v fallback=%v", j.Location, j.Countries, j.FallbackCountries)
	}
	if j.PostedAt == nil || j.PostedAt.UTC().Format("2006-01-02") != "2026-12-19" || len(j.Skills) != 2 ||
		!strings.Contains(j.Description, "autonomous robots") || !strings.Contains(j.Description, "<strong>") {
		t.Errorf("posted=%v skills=%v description=%q", j.PostedAt, j.Skills, j.Description)
	}
	if !slices.Contains(f.jsonURLs, "https://startupmap.one/api/jobs/new-2") || !slices.Contains(f.htmlURLs, "https://startupmap.one/job/5ttvybc4zc") {
		t.Errorf("meta calls=%v page calls=%v", f.jsonURLs, f.htmlURLs)
	}
	if slices.Contains(f.jsonURLs, "https://startupmap.one/api/jobs/seen-1") {
		t.Error("fetched meta of a seen posting")
	}
}

func TestStartupmapGeographyFallbacks(t *testing.T) {
	cases := []struct {
		name, listing, fixture, wantLocation string
		wantCountries, wantFallback          []string
	}{
		{
			"listing location before office",
			`[{"jobs_id":"new-2","job_title":"Field Engineer","location_display":"Germany"}]`,
			"job_listing_location.html", "Germany", nil, []string{"ch"},
		},
		{
			"job country authoritative over employer country",
			`[{"jobs_id":"new-2","job_title":"Backend Engineer","location_display":"Berlin"}]`,
			"job_germany.html", "Berlin", []string{"de"}, []string{"ch"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newStartupmapFake(t)
			f.listing = tc.listing
			f.pages["5ttvybc4zc"] = startupmapFixture(t, tc.fixture)
			jobs, err := startupmapFetch(f, func(string) bool { return false })
			if err != nil || len(jobs) != 1 {
				t.Fatalf("jobs=%+v err=%v", jobs, err)
			}
			j := jobs[0]
			if j.Location != tc.wantLocation || !slices.Equal(j.Countries, tc.wantCountries) || !slices.Equal(j.FallbackCountries, tc.wantFallback) {
				t.Errorf("location=%q countries=%v fallback=%v, want %q %v %v", j.Location, j.Countries, j.FallbackCountries, tc.wantLocation, tc.wantCountries, tc.wantFallback)
			}
		})
	}
}

func TestStartupmapIsFullCatalogAndClosesDisappearedEmployer(t *testing.T) {
	f := newStartupmapFake(t)
	if _, ok := NewStartupmap(f).(interface{ FullCatalog() }); !ok {
		t.Fatal("startupmap must be a full catalogue: the API feed lists every live posting")
	}
	f.listing = `[{"jobs_id":"still-there","job_title":"Survivor","location_display":"Lisbon"}]`
	seen := func(id string) bool { return id == "still-there" || id == "departed-employer-job" }
	jobs, err := startupmapFetch(f, seen)
	if err != nil || len(jobs) != 1 || jobs[0].ExternalID != "still-there" || !jobs[0].SeenRefresh {
		t.Fatalf("jobs=%+v err=%v, want only the surviving employer's seen refresh", jobs, err)
	}
}

func TestStartupmapKeepsDeferredIdentitiesPastBudget(t *testing.T) {
	old := startupmapHydration.MaxNewPerRun
	startupmapHydration.MaxNewPerRun = 1
	t.Cleanup(func() { startupmapHydration.MaxNewPerRun = old })

	f := newStartupmapFake(t)
	jobs, err := startupmapFetch(f, func(id string) bool { return id == "seen-1" })
	if err != nil || len(jobs) != 3 {
		t.Fatalf("jobs=%+v err=%v, want seen refresh, hydrated new posting and deferred identity", jobs, err)
	}
	byID := jobsByID(jobs)
	if d := byID["gone-3"]; !d.Deferred || !d.Unreadable || d.SeenRefresh {
		t.Errorf("deferred identity = %+v", d)
	}
}

func TestStartupmapFailures(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*startupmapFake)
	}{
		{"empty listing", func(f *startupmapFake) { f.listing = `[]` }},
		{"listing error", func(f *startupmapFake) { f.listErr = errors.New("refused") }},
		{"no detail answers", func(f *startupmapFake) {
			f.listing = `[{"jobs_id":"new-2","job_title":"A"}]`
			f.metaErr["new-2"] = errors.New("refused")
		}},
		{"page without payload", func(f *startupmapFake) {
			f.listing = `[{"jobs_id":"new-2","job_title":"A"}]`
			f.pages["5ttvybc4zc"] = `<html>no posting</html>`
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newStartupmapFake(t)
			tc.setup(f)
			if _, err := startupmapFetch(f, func(string) bool { return false }); err == nil {
				t.Fatal("want an error")
			}
		})
	}
}
