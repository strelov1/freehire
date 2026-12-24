package aggregators

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/ingest/sources/kit"
	"github.com/strelov1/freehire/internal/platform/json"
)

const wantapplyTestKey = "wpf_test-secret"

// wantapplyFake serves pages by cursor ("" is the first page).
type wantapplyFake struct {
	pages map[string]string
	urls  []string
}

func (f *wantapplyFake) GetJSONWithHeaders(_ context.Context, raw string, headers map[string]string, dst any) error {
	f.urls = append(f.urls, raw)
	if headers["x-api-key"] != wantapplyTestKey {
		return errors.New("missing key header")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	body, ok := f.pages[u.Query().Get("cursor")]
	if !ok {
		return &kit.StatusError{Method: "GET", Code: 503, URL: raw}
	}
	return json.Unmarshal([]byte(body), dst)
}

func wantapplyTestPage(next string, jobs ...string) string {
	cursor := "null"
	if next != "" {
		cursor = `"` + next + `"`
	}
	return fmt.Sprintf(`{"schemaVersion":1,"data":[%s],"nextCursor":%s}`, strings.Join(jobs, ","), cursor)
}

func wantapplyTestJob(id, slug, extra string) string {
	return fmt.Sprintf(`{"id":%q,"title":"Backend Engineer","company":{"id":"c","name":"Acme"},"wantapplyUrl":"https://wantapply.com/%s"%s}`, id, slug, extra)
}

func fetchWantapply(f *wantapplyFake) ([]kit.Job, error) {
	return NewWantapply(f, wantapplyTestKey).Fetch(context.Background(), kit.CompanyEntry{})
}

func TestWantapplyReadsTheWholeFeed(t *testing.T) {
	first := wantapplyTestJob("0a", "backend-at-acme", `,"summary":"Build <b>Go</b> & more","locations":[{"iso3":"CYP","name":"Cyprus"},{"iso3":"ESP","name":"Spain"}],"regions":[{"id":3,"name":"Europe"}],"employmentTypes":["seasonal","fulltime"],"workplaceTypes":["hybrid"],"remote":false,"salary":"$4,000–6,000 gross","salaryCurrency":"USD","salaryMin":4000,"salaryMax":6000,"salaryUnit":"MONTH","publishedAt":"2026-12-22T12:29:59.314Z"`)
	second := wantapplyTestJob("0b", "frontend-at-acme", `,"summary":null,"salary":"","salaryCurrency":null,"salaryMin":null,"salaryUnit":null,"publishedAt":null,"workplaceTypes":["hybrid","remote"],"employmentTypes":["freelance"]`)
	f := &wantapplyFake{pages: map[string]string{"": wantapplyTestPage("0A", first), "0A": wantapplyTestPage("", second)}}
	jobs, err := fetchWantapply(f)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{wantapplyFeedURL, wantapplyFeedURL + "?cursor=0A"}; !slices.Equal(f.urls, want) {
		t.Fatalf("requests = %v, want %v", f.urls, want)
	}
	if len(jobs) != 2 {
		t.Fatalf("jobs = %d, want 2", len(jobs))
	}
	a, b := jobs[0], jobs[1]
	if a.ExternalID != "backend-at-acme" || a.URL != "https://wantapply.com/backend-at-acme" || a.Company != "Acme" {
		t.Errorf("identity: %+v", a)
	}
	if want := "<p>Build &lt;b&gt;Go&lt;/b&gt; &amp; more</p><p>Salary: $4,000–6,000 gross</p>"; a.Description != want {
		t.Errorf("description = %q, want %q", a.Description, want)
	}
	if a.Location != "Cyprus; Spain; Europe" || !slices.Equal(a.Countries, []string{"cy", "es"}) || a.WorkMode != "hybrid" || a.EmploymentType != "full_time" {
		t.Errorf("facets: %+v", a)
	}
	if a.SalaryMin == nil || *a.SalaryMin != 4000 || a.SalaryMax == nil || *a.SalaryMax != 6000 || a.SalaryCurrency != "USD" || a.SalaryPeriod != "month" {
		t.Errorf("salary: %+v", a)
	}
	if a.PostedAt == nil || a.PostedAt.Format("2006-01-02") != "2026-12-22" {
		t.Errorf("posted at %v", a.PostedAt)
	}
	// An empty body would make the pipeline keep the stored full description.
	if b.Description != "<p>Read the full description on WantApply.</p>" {
		t.Errorf("description without a summary = %q", b.Description)
	}
	if b.PostedAt != nil || !b.Remote || b.WorkMode != "remote" || b.EmploymentType != "contract" || b.SalaryPeriod != "" {
		t.Errorf("second posting: %+v", b)
	}
}

func TestWantapplyRejectsAnIncompleteFeed(t *testing.T) {
	a, b := wantapplyTestJob("0a", "a", ""), wantapplyTestJob("0b", "b", "")
	cases := map[string]map[string]string{
		"later page fails":        {"": wantapplyTestPage("0a", a)},
		"unknown schema":          {"": `{"schemaVersion":2,"data":[],"nextCursor":null}`},
		"no collection":           {"": `{"schemaVersion":1,"nextCursor":null}`},
		"no cursor field":         {"": `{"schemaVersion":1,"data":[]}`},
		"cursor is not a string":  {"": `{"schemaVersion":1,"data":[` + a + `],"nextCursor":7}`},
		"ids do not rise":         {"": wantapplyTestPage("", b, a)},
		"page repeats":            {"": wantapplyTestPage("0a", a), "0a": wantapplyTestPage("0a", a)},
		"cursor is not last id":   {"": wantapplyTestPage("0a", a, b), "0a": wantapplyTestPage("")},
		"cursor on an empty page": {"": wantapplyTestPage("0a", a), "0a": wantapplyTestPage("0a")},
		"repeated posting":        {"": wantapplyTestPage("", a, wantapplyTestJob("0b", "a", ""))},
		"foreign apply link":      {"": wantapplyTestPage("", strings.Replace(a, "wantapply.com", "example.com", 1))},
	}
	for name, pages := range cases {
		t.Run(name, func(t *testing.T) {
			jobs, err := fetchWantapply(&wantapplyFake{pages: pages})
			if err == nil || jobs != nil {
				t.Fatalf("incomplete feed accepted: jobs=%d err=%v", len(jobs), err)
			}
			if strings.Contains(err.Error(), wantapplyTestKey) {
				t.Fatalf("error leaks the key: %v", err)
			}
		})
	}
}

func TestWantapplyEmptyFeedIsComplete(t *testing.T) {
	jobs, err := fetchWantapply(&wantapplyFake{pages: map[string]string{"": wantapplyTestPage("")}})
	if err != nil || len(jobs) != 0 {
		t.Fatalf("jobs=%d err=%v", len(jobs), err)
	}
}
