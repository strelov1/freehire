package sources

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"
)

// hirebridgeFake serves the GET listing and the GET detail the adapter calls. The adapter
// fans its detail fetches out across a worker pool, so the recorder is lock-guarded.
type hirebridgeFake struct {
	listings   map[string]string // cid -> double-encoded listing JSON
	listErr    bool              // the listing fetch fails
	details    map[string]string // "<cid>/<jid>" -> double-encoded detail JSON
	detailErr  map[string]bool   // "<cid>/<jid>" -> detail fetch fails
	mu         sync.Mutex
	detailURLs []string // detail URLs fetched, for asserting new-only hydration
}

// hirebridgeEnvelope wraps a response body the way the platform serves it: a JSON string
// whose contents are themselves JSON.
func hirebridgeBody(body string) string {
	b, _ := json.Marshal(body)
	return string(b)
}

func (f *hirebridgeFake) GetJSON(_ context.Context, url string, v any) error {
	switch {
	case strings.Contains(url, "/GetJobListings?"):
		if f.listErr {
			return errors.New("list boom")
		}
		cid := hirebridgeQueryParam(url, "cid")
		return json.Unmarshal([]byte(hirebridgeBody(f.listings[cid])), v)
	case strings.Contains(url, "/GetJobsWithDetails?"):
		key := hirebridgeQueryParam(url, "cid") + "/" + hirebridgeQueryParam(url, "jid")
		f.mu.Lock()
		f.detailURLs = append(f.detailURLs, url)
		f.mu.Unlock()
		if f.detailErr[key] {
			return errors.New("detail boom")
		}
		return json.Unmarshal([]byte(hirebridgeBody(f.details[key])), v)
	}
	return fmt.Errorf("hirebridgeFake: unexpected URL %q", url)
}

func hirebridgeQueryParam(url, name string) string {
	i := strings.Index(url, name+"=")
	if i < 0 {
		return ""
	}
	rest := url[i+len(name)+1:]
	if j := strings.IndexByte(rest, '&'); j >= 0 {
		rest = rest[:j]
	}
	return rest
}

// hirebridgeListingJSON builds a double-encoded listing naming the given postings.
func hirebridgeListingJSON(cid string, jids ...string) string {
	var rows []string
	for _, jid := range jids {
		rows = append(rows, fmt.Sprintf(
			`{"joblistid":%q,"jobtitle":"Engineer %s","companyid":%q,"companyname":"Applause",
			  "locations":"Germany-Berlin","jobloccountry":"DE","jobloccountryname":"Germany",
			  "jobtypename":"Full time","busunitname":"Applause GmbH","jobloc":"1011",
			  "createdate":"11/9/2026","description":"","applyurl":""}`, jid, jid, cid))
	}
	return fmt.Sprintf(`[%s]`, strings.Join(rows, ","))
}

// hirebridgeDetailJSON builds a detail row carrying the given description HTML.
func hirebridgeDetailJSON(cid, jid, desc string) string {
	return fmt.Sprintf(`[{"joblistid":%q,"jobtitle":"Engineer %s","companyid":%q,
		"locations":"Germany-Berlin","description":%q,"applyurl":""}]`, jid, jid, cid, desc)
}

func TestHirebridgeFetchMapsListing(t *testing.T) {
	fake := &hirebridgeFake{listings: map[string]string{
		"7866": hirebridgeListingJSON("7866", "612836"),
	}}
	jobs, err := NewHirebridge(fake).Fetch(context.Background(), CompanyEntry{Board: "7866"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 1 {
		t.Fatalf("want 1 job, got %d", len(jobs))
	}
	j := jobs[0]
	if j.ExternalID != "7866_612836" {
		t.Errorf("ExternalID = %q", j.ExternalID)
	}
	wantURL := "https://recruit.hirebridge.com/v3/CareerCenter/v2/details.aspx?cid=7866&jid=612836&locvalue=1011&language="
	if j.URL != wantURL {
		t.Errorf("URL = %q, want %q", j.URL, wantURL)
	}
	if j.Title != "Engineer 612836" || j.Company != "Applause" || j.Location != "Germany-Berlin" {
		t.Errorf("title/company/location = %q/%q/%q", j.Title, j.Company, j.Location)
	}
	if j.Team != "Applause GmbH" {
		t.Errorf("Team = %q", j.Team)
	}
	if len(j.Countries) != 1 || j.Countries[0] != "de" {
		t.Errorf("Countries = %v, want [de]", j.Countries)
	}
	if j.PostedAt == nil || j.PostedAt.UTC().Month() != time.November || j.PostedAt.UTC().Year() != 2026 {
		t.Errorf("PostedAt = %v, want 2026-11-09", j.PostedAt)
	}
	if j.EmploymentType != "full_time" {
		t.Errorf("EmploymentType = %q, want full_time", j.EmploymentType)
	}
}

func TestHirebridgeFetchDropsUnusable(t *testing.T) {
	// A row without a jid or title cannot be addressed or shown; it is dropped.
	fake := &hirebridgeFake{listings: map[string]string{"7866": `[
		{"joblistid":"","jobtitle":"No id","companyid":"7866"},
		{"joblistid":"2","jobtitle":"","companyid":"7866"},
		{"joblistid":"3","jobtitle":"Fine","companyid":"7866"}
	]`}}
	jobs, err := NewHirebridge(fake).Fetch(context.Background(), CompanyEntry{Board: "7866"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 1 || jobs[0].ExternalID != "7866_3" {
		t.Fatalf("want only 7866_3, got %+v", jobs)
	}
}

func TestHirebridgeFetchNewHydratesUnseenOnly(t *testing.T) {
	fake := &hirebridgeFake{
		listings: map[string]string{
			"7866": hirebridgeListingJSON("7866", "SEEN", "NEW"),
		},
		details: map[string]string{
			"7866/NEW": hirebridgeDetailJSON("7866", "NEW", "<p>About us</p>"),
		},
	}
	seen := map[string]bool{"7866_SEEN": true}
	jobs, err := NewHirebridge(fake).(HydratingSource).FetchNew(context.Background(),
		CompanyEntry{Board: "7866"}, func(id string) bool { return seen[id] })
	if err != nil {
		t.Fatalf("FetchNew: %v", err)
	}
	if len(fake.detailURLs) != 1 || !strings.Contains(fake.detailURLs[0], "jid=NEW") {
		t.Fatalf("detail should be fetched for jid=NEW only, got %v", fake.detailURLs)
	}
	byID := map[string]Job{}
	for _, j := range jobs {
		byID[j.ExternalID] = j
	}
	seenJob, ok := byID["7866_SEEN"]
	if !ok || !seenJob.SeenRefresh {
		t.Errorf("seen posting must be a SeenRefresh, got %+v", seenJob)
	}
	if seenJob.Description != "" {
		t.Errorf("seen posting must not carry a description")
	}
	newJob := byID["7866_NEW"]
	if newJob.Description != "<p>About us</p>" {
		t.Errorf("new posting description = %q", newJob.Description)
	}
}

func TestHirebridgeFetchNewDetailFailureIngestsListOnly(t *testing.T) {
	// One detail fails beside one that answers: the failed posting still ingests list-only.
	fake := &hirebridgeFake{
		listings:  map[string]string{"7866": hirebridgeListingJSON("7866", "BAD", "OK")},
		details:   map[string]string{"7866/OK": hirebridgeDetailJSON("7866", "OK", "<p>Body</p>")},
		detailErr: map[string]bool{"7866/BAD": true},
	}
	jobs, err := NewHirebridge(fake).(HydratingSource).FetchNew(context.Background(),
		CompanyEntry{Board: "7866"}, func(string) bool { return false })
	if err != nil {
		t.Fatalf("FetchNew: %v", err)
	}
	byID := map[string]Job{}
	for _, j := range jobs {
		byID[j.ExternalID] = j
	}
	if bad, ok := byID["7866_BAD"]; !ok || bad.Description != "" {
		t.Fatalf("a failed detail must still ingest list-only, got %+v", jobs)
	}
	if byID["7866_OK"].Description != "<p>Body</p>" {
		t.Fatalf("the answered detail must hydrate, got %+v", jobs)
	}
}

func TestHirebridgeFetchNewAllDetailsFailedFailsBoard(t *testing.T) {
	fake := &hirebridgeFake{
		listings:  map[string]string{"7866": hirebridgeListingJSON("7866", "A", "B")},
		detailErr: map[string]bool{"7866/A": true, "7866/B": true},
	}
	if _, err := NewHirebridge(fake).(HydratingSource).FetchNew(context.Background(),
		CompanyEntry{Board: "7866"}, func(string) bool { return false }); err == nil {
		t.Fatal("a crawl whose every detail failed must fail the board")
	}
}

func TestHirebridgeFetchNewAllSeenSucceeds(t *testing.T) {
	// No detail is asked for, so a failing detail endpoint cannot fail the crawl.
	fake := &hirebridgeFake{
		listings:  map[string]string{"7866": hirebridgeListingJSON("7866", "A")},
		detailErr: map[string]bool{"7866/A": true},
	}
	jobs, err := NewHirebridge(fake).(HydratingSource).FetchNew(context.Background(),
		CompanyEntry{Board: "7866"}, func(string) bool { return true })
	if err != nil || len(jobs) != 1 || !jobs[0].SeenRefresh {
		t.Fatalf("all-seen crawl: jobs=%+v err=%v", jobs, err)
	}
}

func TestHirebridgeFetchNewUnknownPostingCountsAsAnswered(t *testing.T) {
	// An unknown jid answers []: the API responded, so the crawl succeeds list-only.
	fake := &hirebridgeFake{
		listings: map[string]string{"7866": hirebridgeListingJSON("7866", "GONE")},
		details:  map[string]string{"7866/GONE": "[]"},
	}
	jobs, err := NewHirebridge(fake).(HydratingSource).FetchNew(context.Background(),
		CompanyEntry{Board: "7866"}, func(string) bool { return false })
	if err != nil || len(jobs) != 1 {
		t.Fatalf("jobs=%+v err=%v", jobs, err)
	}
}

func TestHirebridgeEmptyBoardSucceeds(t *testing.T) {
	// An unknown cid and a known-but-empty one both answer []; a quiet board is not a
	// broken one.
	fake := &hirebridgeFake{listings: map[string]string{"999999": "[]"}}
	jobs, err := NewHirebridge(fake).Fetch(context.Background(), CompanyEntry{Board: "999999"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 0 {
		t.Fatalf("want no jobs, got %+v", jobs)
	}
}

func TestHirebridgeListErrorFailsBoard(t *testing.T) {
	fake := &hirebridgeFake{listErr: true}
	if _, err := NewHirebridge(fake).Fetch(context.Background(), CompanyEntry{Board: "7866"}); err == nil {
		t.Fatal("a failed listing must fail the board")
	}
}

func TestHirebridgeEmploymentTypeVocabulary(t *testing.T) {
	cases := map[string]string{
		"Full time":         "full_time",
		"Part time":         "part_time",
		"Intern":            "internship",
		"Contract":          "contract",
		"Temporary":         "contract",
		"":                  "",
		"Other":             "",
		"Volunteer":         "",
		"Full-time":         "full_time",
		"Internship":        "internship",
		"Internal transfer": "",
		"Partner":           "",
	}
	for in, want := range cases {
		if got := hirebridgeEmploymentType(in); got != want {
			t.Errorf("hirebridgeEmploymentType(%q) = %q, want %q", in, got, want)
		}
	}
}
