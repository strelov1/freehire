package sources

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/html"
)

// jobbankdkFake serves the real fixtures (fetched 2026-12-04 through the Scrapling tier): the
// jobs sitemap trimmed to four postings plus an off-host and a non-posting URL, and two posting
// pages trimmed to their JobPosting. A posting with no page fixture answers 410, as the site
// does for a gone posting.
type jobbankdkFake struct {
	listed  int // when set, the sitemap names the postings 1 to listed instead
	pageErr error
	noLD    bool

	mu    sync.Mutex
	pages []string
}

func (f *jobbankdkFake) GetXML(_ context.Context, u string, v any) error {
	if u != jobbankdkSitemapURL {
		return fmt.Errorf("jobbankdkFake: no sitemap %s", u)
	}
	if f.listed > 0 {
		locs := ""
		for i := range f.listed {
			locs += fmt.Sprintf("<url><loc>%s/job/%d/</loc></url>", jobbankdkBaseURL, i+1)
		}
		return xml.Unmarshal([]byte("<urlset>"+locs+"</urlset>"), v)
	}
	raw, err := os.ReadFile("testdata/jobbankdk/sitemap.xml")
	if err != nil {
		return err
	}
	return xml.Unmarshal(raw, v)
}

func (f *jobbankdkFake) GetHTML(_ context.Context, u string) (*html.Node, error) {
	f.mu.Lock()
	f.pages = append(f.pages, u)
	f.mu.Unlock()
	if f.pageErr != nil {
		return nil, f.pageErr
	}
	if f.noLD {
		return html.Parse(strings.NewReader("<html><head><title>Just a moment...</title></head></html>"))
	}
	var raw []byte
	var err error
	switch u {
	case "https://jobbank.dk/job/3163312/":
		raw, err = os.ReadFile("testdata/jobbankdk/posting.html")
	case "https://jobbank.dk/job/3154259/":
		raw, err = os.ReadFile("testdata/jobbankdk/posting-noaddress.html")
	default:
		return nil, &StatusError{Method: "GET", Code: 410, URL: u}
	}
	if err != nil {
		return nil, err
	}
	return html.Parse(strings.NewReader(string(raw)))
}

func newTestJobbankDK(f *jobbankdkFake) jobbankdk {
	s := NewJobbankDK(f, f).(jobbankdk)
	s.limiter = noWait{}
	return s
}

func TestJobbankDKHydratesNewPostingsAndRefreshesSeen(t *testing.T) {
	f := &jobbankdkFake{}
	jobs, err := newTestJobbankDK(f).FetchNew(context.Background(), CompanyEntry{}, func(id string) bool { return id == "3160585" })
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]Job{}
	for _, j := range jobs {
		byID[j.ExternalID] = j
	}
	// 3163311 answered 410 and is not yielded; the off-host and non-posting URLs are never read.
	if len(jobs) != 3 {
		t.Fatalf("jobs = %+v, want the refreshed and the two hydrated postings", jobs)
	}
	if r := byID["3160585"]; !r.SeenRefresh || r.URL != "https://jobbank.dk/job/3160585/" {
		t.Errorf("seen posting = %+v", r)
	}
	j := byID["3163312"]
	if j.Title != "Embedded Software Developer – R&D" || j.Company != "Scanvaegt Systems A/S" {
		t.Errorf("identity = %q / %q", j.Title, j.Company)
	}
	if j.URL != "https://jobbank.dk/job/3163312/" || j.Location != "Aarhus N" || len(j.Countries) != 1 || j.Countries[0] != "dk" {
		t.Errorf("url/place = %q %q %v", j.URL, j.Location, j.Countries)
	}
	if j.EmploymentType != "full_time" {
		t.Errorf("employment type = %q", j.EmploymentType)
	}
	if j.PostedAt == nil || j.PostedAt.Format("2006-01-02") != "2026-11-19" {
		t.Errorf("posted = %v", j.PostedAt)
	}
	// The JSON-LD body is entity-encoded HTML; the stored body is decoded.
	if !strings.Contains(j.Description, "Scanvaegt Systems") || !strings.Contains(j.Description, "fødevareindustrien") {
		t.Errorf("description = %q", j.Description)
	}
	n := byID["3154259"]
	if n.Company != "Copenhagen Offshore Partners" || n.Location != "" || len(n.Countries) != 0 {
		t.Errorf("address-less posting = %q %q %v", n.Company, n.Location, n.Countries)
	}
	// Newest id first; 3160585 is seen and never asked.
	want := []string{"https://jobbank.dk/job/3163312/", "https://jobbank.dk/job/3163311/", "https://jobbank.dk/job/3154259/"}
	if len(f.pages) != len(want) {
		t.Fatalf("pages = %v, want %v", f.pages, want)
	}
	for _, u := range want {
		if !slices.Contains(f.pages, u) {
			t.Errorf("page %s not read; read %v", u, f.pages)
		}
	}
}

func TestJobbankDKReadsOnlyItsOwnPostingURLs(t *testing.T) {
	for _, raw := range []string{
		"https://evil.example/job/1/",
		"http://jobbank.dk/job/1/",
		"https://jobbank.dk/virksomheder/",
		"https://jobbank.dk/job/0/",
	} {
		if _, ok := jobbankdkParsePosting(raw); ok {
			t.Errorf("read %q as a posting", raw)
		}
	}
	p, ok := jobbankdkParsePosting("https://jobbank.dk/job/3163312")
	if !ok || p.url != "https://jobbank.dk/job/3163312/" {
		t.Errorf("canonical = %+v %v", p, ok)
	}
}

func TestJobbankDKNoPageAnsweringFailsTheCrawl(t *testing.T) {
	for name, f := range map[string]*jobbankdkFake{
		"refused":   {pageErr: errors.New("held open")},
		"challenge": {noLD: true},
	} {
		if _, err := newTestJobbankDK(f).Fetch(context.Background(), CompanyEntry{}); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestJobbankDKBacklogWindowReachesOlderPostings(t *testing.T) {
	// Budget 4 of 10 postings: every run reads the three newest and one from the backlog window,
	// which starts at the hour's offset, so seven runs an hour apart read each older posting once.
	reads := map[string]int{}
	for hour := range int64(7) {
		f := &jobbankdkFake{listed: 10}
		s := newTestJobbankDK(f)
		s.maxNewPerRun = 4
		s.now = func() time.Time { return time.Unix(hour*3600, 0) }
		if _, err := s.Fetch(context.Background(), CompanyEntry{}); err != nil {
			t.Fatal(err)
		}
		for _, u := range f.pages {
			reads[u]++
		}
	}
	for id := 1; id <= 10; id++ {
		want := 1
		if id > 7 {
			want = 7
		}
		if got := reads[fmt.Sprintf("%s/job/%d/", jobbankdkBaseURL, id)]; got != want {
			t.Errorf("posting %d read %d times in seven runs, want %d", id, got, want)
		}
	}
}

func TestJobbankDKBoundsNewPostingsPerRun(t *testing.T) {
	f := &jobbankdkFake{}
	s := newTestJobbankDK(f)
	s.maxNewPerRun = 1
	jobs, err := s.Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.pages) != 1 || f.pages[0] != "https://jobbank.dk/job/3163312/" || len(jobs) != 1 {
		t.Errorf("pages = %v, jobs = %d; want only the newest posting read", f.pages, len(jobs))
	}
}
