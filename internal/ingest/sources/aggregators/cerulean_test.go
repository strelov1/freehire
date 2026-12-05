package aggregators

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/ingest/sources/kit"
	"github.com/strelov1/freehire/internal/platform/json"
)

type ceruleanPages struct {
	pages []string
	urls  []string
}

func (f *ceruleanPages) GetJSON(_ context.Context, u string, v any) error {
	f.urls = append(f.urls, u)
	if len(f.urls) > len(f.pages) {
		return errors.New("unexpected extra request")
	}
	return json.Unmarshal([]byte(f.pages[len(f.urls)-1]), v)
}

func TestCeruleanSearchPagesAndMaps(t *testing.T) {
	const one = `{"slug":"watch_1","url":"https://ceruleanjobs.com/jobs/watch_1/","title":"Watchmaker","brand":{"name":"Audemars Piguet"},"city":"Geneva","region":"Geneva","country":"Switzerland","description":"Measure < 5 s & record.","datePosted":"2026-12-01T02:00:00Z"}`
	const two = `{"slug":"watch-2","url":"https://ceruleanjobs.com/jobs/watch-2/","title":"Polisher","brand":{"name":"Example House"},"summary":"Finish cases."}`
	f := &ceruleanPages{pages: []string{
		`{"results":[` + one + `,{"slug":"missing","brand":{}},` + strings.Replace(one, "ceruleanjobs.com/", "invalid.test/", 1) + `],"hasMore":true}`,
		`{"results":[` + one + `,` + two + `],"hasMore":false}`,
	}}
	entry := kit.CompanyEntry{Board: "R&D engineer", Region: "New York"}
	jobs, err := NewCerulean(f).Fetch(t.Context(), entry)
	if err != nil || len(jobs) != 2 {
		t.Fatalf("jobs=%v err=%v", jobs, err)
	}
	for i, offset := range []int{0, 3} {
		u, err := url.Parse(f.urls[i])
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		if u.Scheme != "https" || u.Host != "ceruleanjobs.com" || u.Path != "/api/search" || q.Get("query") != entry.Board ||
			q.Get("location") != entry.Region || q.Get("limit") != "48" || q.Get("offset") != strconv.Itoa(offset) {
			t.Fatalf("request %d: %s", i, u)
		}
	}
	j := jobs[0]
	if j.ExternalID != "watch_1" || j.Title != "Watchmaker" || j.Company != "Audemars Piguet" || j.URL != "https://ceruleanjobs.com/jobs/watch_1/" ||
		j.Location != "Geneva, Switzerland" || !slices.Equal(j.Countries, []string{"ch"}) || j.PostedAt == nil || j.PostedAt.Hour() != 2 ||
		j.Description != "Measure &lt; 5 s &amp; record." || j.Remote || j.WorkMode != "" {
		t.Fatalf("unexpected first job: %+v", j)
	}
	if jobs[1].Description != "Finish cases." || jobs[1].PostedAt != nil {
		t.Fatalf("unexpected second job: %+v", jobs[1])
	}
}

func TestCeruleanSearchBoundAndFailures(t *testing.T) {
	for _, tc := range []struct {
		name         string
		board        string
		pages        []string
		wantRequests int
		wantError    bool
	}{
		{"missing keyword", " ", nil, 0, true},
		{"empty", "dev", []string{`{"results":[],"hasMore":false}`}, 1, false},
		{"response changed", "dev", []string{`{"error":"unexpected"}`}, 1, true},
		{"zero rows with more pages", "dev", []string{`{"results":[],"hasMore":true}`}, 1, true},
		{"failed second request", "dev", []string{`{"results":[{}],"hasMore":true}`}, 2, true},
		{"failed second request keeps the first page", "dev", []string{`{"results":[{"slug":"a","url":"https://ceruleanjobs.com/jobs/a/","title":"Analyst","brand":{"name":"House"}}],"hasMore":true}`}, 2, false},
		{"incomplete second page keeps the first page", "dev", []string{`{"results":[{"slug":"a","url":"https://ceruleanjobs.com/jobs/a/","title":"Analyst","brand":{"name":"House"}}],"hasMore":true}`, `{"hasMore":false}`}, 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &ceruleanPages{pages: tc.pages}
			_, err := NewCerulean(f).Fetch(t.Context(), kit.CompanyEntry{Board: tc.board})
			if (err != nil) != tc.wantError || len(f.urls) != tc.wantRequests {
				t.Fatalf("err=%v requests=%d", err, len(f.urls))
			}
		})
	}
	f := &ceruleanPages{}
	for i := 0; i < ceruleanMaxPages; i++ {
		slug := fmt.Sprintf("job-%d", i)
		f.pages = append(f.pages, fmt.Sprintf(`{"results":[{"slug":"%[1]s","url":"https://ceruleanjobs.com/jobs/%[1]s/","title":"Analyst","brand":{"name":"House"}}],"hasMore":true}`, slug))
	}
	jobs, err := NewCerulean(f).Fetch(t.Context(), kit.CompanyEntry{Board: "analyst"})
	if err != nil || len(jobs) != ceruleanMaxPages || len(f.urls) != ceruleanMaxPages {
		t.Fatalf("jobs=%d requests=%d err=%v", len(jobs), len(f.urls), err)
	}
}
