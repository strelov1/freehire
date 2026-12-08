package sources

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/platform/json"
)

// sourceflowFake answers the search POST from canned pages keyed by offset.
type sourceflowFake struct {
	total  int
	pages  map[int]string // offset -> JSON of the results array
	raw    string         // when set, every answer is this body verbatim
	err    error
	urls   []string
	bodies []string
}

func (f *sourceflowFake) PostJSON(_ context.Context, url string, body, v any) error {
	f.urls = append(f.urls, url)
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	f.bodies = append(f.bodies, string(b))
	if f.err != nil {
		return f.err
	}
	if f.raw != "" {
		return json.Unmarshal([]byte(f.raw), v)
	}
	req := body.(sourceflowRequest)
	rows, ok := f.pages[req.JobSearch.Offset]
	if !ok {
		rows = "[]"
	}
	return json.Unmarshal([]byte(fmt.Sprintf(`{"total_size":%d,"results":%s}`, f.total, rows)), v)
}

func sfRow(id, slug string) string {
	return fmt.Sprintf(`{"job":{"id":%q,"title":"Role %s","description":"<p>Body</p>","url_slug":%q,
		"original_location":"USA, Texas, Dallas","published_at":1794231308}}`, id, id, slug)
}

func TestSourceflowFetchMapsAPosting(t *testing.T) {
	fake := &sourceflowFake{total: 1, pages: map[int]string{0: `[{"job":{
		"id":"6d343ce0-e9a5-49c6-8409-3be5c07133ec",
		"title":" Project Scheduler - Remote ",
		"description":"<div class=\"job-description\"><p>Build schedules.</p><script>x()</script></div>",
		"addresses":["USA, Texas, Dallas"],
		"original_location":"USA, Texas, Dallas",
		"url_slug":"14962-project-scheduler-remote",
		"published_at":1794231308,
		"derived_info":{"locations":[{"postal_address":{"region_code":"US","locality":"Dallas"}}]},
		"categories":[
			{"name":"Consultant","values":[{"name":"Justin Levin"}]},
			{"name":"Work Arrangement","values":[{"name":"Remote"}]},
			{"name":"Employment Type","values":[{"name":"Contract"}]}
		]}}]`}}

	jobs, err := NewSourceflow(fake).Fetch(context.Background(), CompanyEntry{
		Provider: "sourceflow", Board: "www.kodastaff.com", Company: "Koda Staff",
	})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if got, want := fake.urls[0], "https://www.kodastaff.com/_sf/api/v1/jobs/search.json"; got != want {
		t.Errorf("URL = %q, want %q", got, want)
	}
	wantBody := `{"job_search":{"query":"","location":{},"filters":{},"commute_filter":{},"offset":0,"jobs_per_page":50}}`
	if fake.bodies[0] != wantBody {
		t.Errorf("body = %s, want %s", fake.bodies[0], wantBody)
	}
	if len(jobs) != 1 {
		t.Fatalf("len(jobs) = %d, want 1", len(jobs))
	}
	j := jobs[0]
	if j.ExternalID != "6d343ce0-e9a5-49c6-8409-3be5c07133ec" {
		t.Errorf("ExternalID = %q", j.ExternalID)
	}
	if j.URL != "https://www.kodastaff.com/jobs/14962-project-scheduler-remote" {
		t.Errorf("URL = %q", j.URL)
	}
	if j.Title != "Project Scheduler - Remote" || j.Company != "Koda Staff" || j.Location != "USA, Texas, Dallas" {
		t.Errorf("Title/Company/Location = %q / %q / %q", j.Title, j.Company, j.Location)
	}
	if !strings.Contains(j.Description, "Build schedules.") || strings.Contains(j.Description, "x()") {
		t.Errorf("Description not sanitized: %q", j.Description)
	}
	if j.PostedAt == nil || j.PostedAt.Unix() != 1794231308 {
		t.Errorf("PostedAt = %v", j.PostedAt)
	}
	if len(j.Countries) != 1 || j.Countries[0] != "us" {
		t.Errorf("Countries = %v, want [us]", j.Countries)
	}
	if j.WorkMode != "remote" || !j.Remote {
		t.Errorf("WorkMode/Remote = %q/%v, want remote/true", j.WorkMode, j.Remote)
	}
	if j.EmploymentType != "contract" {
		t.Errorf("EmploymentType = %q, want contract", j.EmploymentType)
	}
}

func TestSourceflowFetchWalksOffsetsToTotal(t *testing.T) {
	var first []string
	for i := range 50 {
		first = append(first, sfRow(fmt.Sprintf("id-%d", i), fmt.Sprintf("slug-%d", i)))
	}
	fake := &sourceflowFake{total: 52, pages: map[int]string{
		0:  "[" + strings.Join(first, ",") + "]",
		50: "[" + sfRow("id-50", "slug-50") + "," + sfRow("id-51", "slug-51") + "]",
	}}
	jobs, err := NewSourceflow(fake).Fetch(context.Background(), CompanyEntry{Board: "www.xcede.com", Company: "Xcede"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(fake.urls) != 2 {
		t.Errorf("requests = %d, want 2", len(fake.urls))
	}
	if !strings.Contains(fake.bodies[1], `"offset":50`) {
		t.Errorf("second page body = %s, want offset 50", fake.bodies[1])
	}
	if len(jobs) != 52 {
		t.Errorf("len(jobs) = %d, want 52", len(jobs))
	}
}

// A repeated row reaches total_size by count but not by distinct postings: the posting it
// displaced was never read, so the walk must fail rather than authorize the sweep.
func TestSourceflowFetchFailsWhenARepeatHidesAPosting(t *testing.T) {
	fake := &sourceflowFake{total: 2, pages: map[int]string{0: "[" + sfRow("a", "a") + "," + sfRow("a", "a") + "]"}}
	if _, err := NewSourceflow(fake).Fetch(context.Background(), CompanyEntry{Board: "www.xcede.com"}); err == nil {
		t.Fatal("Fetch = nil error, want failure: 2 rows but 1 distinct posting of 2")
	}
}

// A listed posting missing its slug is yielded Unreadable, never dropped: an empty result
// would read as an emptied board and close it.
func TestSourceflowFetchYieldsAnIncompleteRowUnreadable(t *testing.T) {
	fake := &sourceflowFake{total: 1, pages: map[int]string{0: `[{"job":{"id":"u-1","title":"Role"}}]`}}
	jobs, err := NewSourceflow(fake).Fetch(context.Background(), CompanyEntry{Board: "www.xcede.com", Company: "Xcede"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 1 || !jobs[0].Unreadable || jobs[0].ExternalID != "u-1" {
		t.Fatalf("jobs = %+v, want one Unreadable posting u-1", jobs)
	}
}

func TestSourceflowFetchFailsOnAShortWalk(t *testing.T) {
	fake := &sourceflowFake{total: 80, pages: map[int]string{0: "[" + sfRow("a", "a") + "]"}}
	if _, err := NewSourceflow(fake).Fetch(context.Background(), CompanyEntry{Board: "www.hero.ie"}); err == nil {
		t.Fatal("Fetch = nil error, want failure when the walk ends before total_size")
	}
}

func TestSourceflowFetchEmptyAndAbsentListings(t *testing.T) {
	empty := &sourceflowFake{total: 0, pages: map[int]string{0: "[]"}}
	jobs, err := NewSourceflow(empty).Fetch(context.Background(), CompanyEntry{Board: "www.kodastaff.com"})
	if err != nil || len(jobs) != 0 {
		t.Fatalf("empty board: jobs=%d err=%v, want 0, nil", len(jobs), err)
	}

	for body, field := range map[string]string{
		`{"error":"not found"}`:            `"results"`,
		`{"results":[]}`:                   `"total_size"`,
		`{"total_size":-1,"results":[]}`:   `"total_size"`,
		`{"total_size":null,"results":[]}`: `"total_size"`,
	} {
		_, err = NewSourceflow(&sourceflowFake{raw: body}).Fetch(context.Background(), CompanyEntry{Board: "www.kodastaff.com"})
		if err == nil || !strings.Contains(err.Error(), field) {
			t.Errorf("%s: err = %v, want the listing-absent failure naming %s", body, err, field)
		}
	}

	failing := &sourceflowFake{err: errors.New("boom")}
	if _, err := NewSourceflow(failing).Fetch(context.Background(), CompanyEntry{Board: "www.kodastaff.com"}); err == nil {
		t.Fatal("transport error: want failure")
	}
}

func TestSourceflowValidateBoard(t *testing.T) {
	s := sourceflow{}
	for _, ok := range []string{"www.kodastaff.com", "www.vetrorecruitment.co.uk"} {
		if err := s.ValidateBoard(ok); err != nil {
			t.Errorf("ValidateBoard(%q) = %v, want nil", ok, err)
		}
	}
	for _, bad := range []string{"", "kodastaff", "https://www.kodastaff.com", "www.kodastaff.com/jobs", "user@host.com", "host.com:8080", "host.com?x=1"} {
		if err := s.ValidateBoard(bad); err == nil {
			t.Errorf("ValidateBoard(%q) = nil, want error", bad)
		}
	}
}

func TestSourceflowEmploymentType(t *testing.T) {
	cases := map[string]string{"Permanent": "", "Temporary": "contract", "Contract": "contract", "Part Time": "part_time", "Full-Time": "full_time"}
	for in, want := range cases {
		if got := sourceflowEmploymentType(in); got != want {
			t.Errorf("sourceflowEmploymentType(%q) = %q, want %q", in, got, want)
		}
	}
}
