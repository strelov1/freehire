package aggregators

import (
	"context"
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

type startupmapFake struct {
	listing string
	meta    map[string]string
	pages   map[string]string
	metaErr map[string]error
	pageErr map[string]error

	mu       sync.Mutex
	jsonURLs []string
	htmlURLs []string
}

func (f *startupmapFake) GetStream(_ context.Context, _ string, _ string, fn func(io.Reader) error) error {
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

const startupmapListingJSON = `[
 {"jobs_id":"seen-1","job_title":"Seen Role","location_display":"Lisbon","is_remote":false,"workplace_type":"onsite"},
 {"jobs_id":"new-2","job_title":"Software Engineer","location_display":"Zurich","is_remote":false,"workplace_type":"onsite","posted_at":"2026-12-19T12:59:21.693Z"},
 {"jobs_id":"gone-3","job_title":"Gone Role","location_display":"Berlin","is_remote":true,"workplace_type":"remote"}
]`

const startupmapJobHTML = `<html><body>
<script type="application/json" id="__job__">{
 "jobsId": "new-2",
 "startupId": "flinkrobotics",
 "urlCode": "5ttvybc4zc",
 "closed": false,
 "job": {"jobs_id":"new-2","startup_id":"flinkrobotics","job_title":"Software Engineer - Physical Reasoning","job_location":"Zurich","location_display":"Zurich","job_country":"Switzerland","workplace_type":"onsite","posted_at":"2026-12-19T12:59:21.693Z"},
 "text": {"description": "**Software Engineer**\n\nBuild autonomous robots at Flink.", "facts": {"stack": ["Python", "Docker"]}}
}</script>
<script type="application/json" id="__startup__">{
 "startupId": "flinkrobotics",
 "path": "/job/software-engineer-physical-reasoning-flink-robotics-5ttvybc4zc",
 "canonical": "https://startupmap.one/job/software-engineer-physical-reasoning-flink-robotics-5ttvybc4zc",
 "startup": {"startup_id":"flinkrobotics","name":"Flink Robotics","country":"Switzerland","office_city":"Zurich","website_url":"https://flink.so"}
}</script>
</body></html>`

func newStartupmapFake() *startupmapFake {
	return &startupmapFake{
		listing: startupmapListingJSON,
		meta: map[string]string{
			"new-2":  `{"jobs_id":"new-2","url_code":"5ttvybc4zc"}`,
			"gone-3": `{}`,
		},
		pages:   map[string]string{"5ttvybc4zc": startupmapJobHTML},
		metaErr: map[string]error{"gone-3": &kit.StatusError{Method: "GET", Code: 404}},
		pageErr: map[string]error{},
	}
}

func TestStartupmapHydratesNewAndRefreshesSeen(t *testing.T) {
	f := newStartupmapFake()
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
	if j.Location != "Zurich" || !slices.Equal(j.Countries, []string{"ch"}) {
		t.Errorf("location = %q countries = %v", j.Location, j.Countries)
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

func TestStartupmapIngestsPostingWithEmptyDescription(t *testing.T) {
	f := newStartupmapFake()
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
	f := newStartupmapFake()
	f.listing = `[{"jobs_id":"new-2","job_title":"Software Engineer"}]`
	f.pages["5ttvybc4zc"] = strings.Replace(startupmapJobHTML, `"closed": false`, `"closed": true`, 1)
	jobs, err := (startupmap{http: f}).FetchNew(context.Background(), kit.CompanyEntry{}, func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 0 {
		t.Fatalf("jobs = %+v, want closed posting skipped", jobs)
	}
}

func TestStartupmapFailsWhenNoDetailAnswers(t *testing.T) {
	f := newStartupmapFake()
	f.metaErr = map[string]error{"new-2": errors.New("connection refused")}
	f.metaErr["gone-3"] = errors.New("connection refused")
	f.listing = `[{"jobs_id":"new-2","job_title":"A"},{"jobs_id":"gone-3","job_title":"B"}]`
	if _, err := (startupmap{http: f}).FetchNew(context.Background(), kit.CompanyEntry{}, func(string) bool { return false }); err == nil {
		t.Fatal("want an error when no detail answers")
	}
}

func TestStartupmapFailsOnEmptyListing(t *testing.T) {
	f := newStartupmapFake()
	f.listing = `[]`
	if _, err := (startupmap{http: f}).FetchNew(context.Background(), kit.CompanyEntry{}, func(string) bool { return false }); err == nil {
		t.Fatal("want an error for an empty listing")
	}
}

func TestStartupmapDefersUnreadableDetailWhenAnotherAnswers(t *testing.T) {
	f := newStartupmapFake()
	f.listing = `[{"jobs_id":"new-2","job_title":"A"},{"jobs_id":"broken-4","job_title":"B"}]`
	f.pageErr = map[string]error{}
	f.meta["broken-4"] = `{"url_code":"broken"}`
	f.pageErr["broken"] = errors.New("timeout")
	jobs, err := (startupmap{http: f}).FetchNew(context.Background(), kit.CompanyEntry{}, func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || jobs[0].ExternalID != "new-2" {
		t.Fatalf("jobs = %+v, want only new-2", jobs)
	}
}

func TestStartupmapRejectsPageWithoutPayload(t *testing.T) {
	f := newStartupmapFake()
	f.listing = `[{"jobs_id":"new-2","job_title":"A"}]`
	f.pages["5ttvybc4zc"] = `<html><body>no posting</body></html>`
	if _, err := (startupmap{http: f}).FetchNew(context.Background(), kit.CompanyEntry{}, func(string) bool { return false }); err == nil {
		t.Fatal("want an error when the only listing page has no payload")
	}
}
