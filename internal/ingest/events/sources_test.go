package events

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/ingest/sources/kit"
	"github.com/strelov1/freehire/internal/platform/json"
)

// fakeClient serves testdata files by URL prefix and answers 404 for anything else, as a
// missing confs.tech topic file does.
type fakeClient struct {
	t      *testing.T
	routes map[string]string
	fail   map[string]error // URL prefix -> the error it answers with instead
	hits   []string
}

func (f *fakeClient) body(url string) (string, error) {
	f.hits = append(f.hits, url)
	for prefix, err := range f.fail {
		if strings.HasPrefix(url, prefix) {
			return "", err
		}
	}
	for prefix, file := range f.routes {
		if strings.HasPrefix(url, prefix) {
			b, err := os.ReadFile("testdata/" + file) //nolint:gosec // a fixture name from the test table
			if err != nil {
				f.t.Fatal(err)
			}
			return string(b), nil
		}
	}
	return "", &kit.StatusError{Method: "GET", Code: 404, URL: url}
}

func (f *fakeClient) GetJSON(_ context.Context, url string, v any) error {
	b, err := f.body(url)
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(b), v)
}

func (f *fakeClient) GetText(_ context.Context, url string) (string, error) { return f.body(url) }

func fetch(t *testing.T, src Source) []Event {
	t.Helper()
	evs, err := src.Fetch(context.Background())
	if err != nil {
		t.Fatalf("%s: %v", src.Provider(), err)
	}
	return evs
}

func day(s string) time.Time {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestDevpost(t *testing.T) {
	c := &fakeClient{t: t, routes: map[string]string{"https://devpost.com/api/hackathons": "devpost.json"}}
	evs := fetch(t, NewDevpost(c))
	if len(evs) != 3 || len(c.hits) != 1 {
		t.Fatalf("got %d events in %d requests, want 3 in 1", len(evs), len(c.hits))
	}
	e := evs[0]
	if e.ExternalID != "31572" || e.Kind != KindHackathon || e.Format != FormatOnline || e.Organizer != "Atlassian" {
		t.Errorf("identity: %+v", e)
	}
	if !e.StartsAt.Equal(day("2026-10-27")) || e.EndsAt == nil || e.EndsAt.Format(time.DateOnly) != "2026-12-22" {
		t.Errorf("dates: %v – %v", e.StartsAt, e.EndsAt)
	}
	if e.RegistrationEndsAt == nil || !e.RegistrationEndsAt.Equal(*e.EndsAt) {
		t.Errorf("deadline is the submission end: %v", e.RegistrationEndsAt)
	}
	if e.Prize != "$120,000" || e.PrizeUSD == nil || *e.PrizeUSD != 120000 {
		t.Errorf("prize: %q %v", e.Prize, e.PrizeUSD)
	}
	if !strings.HasPrefix(e.ImageURL, "https://") || len(e.Themes) != 3 {
		t.Errorf("image %q themes %v", e.ImageURL, e.Themes)
	}
	// "Nov 11, 2026 - Jan 11, 2027": a range across New Year.
	if !evs[1].StartsAt.Equal(day("2026-11-11")) || evs[1].EndsAt.Year() != 2027 {
		t.Errorf("cross-year: %v – %v", evs[1].StartsAt, evs[1].EndsAt)
	}
}

func TestParseDevpostPeriod(t *testing.T) {
	cases := []struct{ in, start, end string }{
		{"Oct 27 - Dec 22, 2026", "2026-10-27", "2026-12-22"},
		{"Nov 11, 2026 - Jan 11, 2027", "2026-11-11", "2027-01-11"},
		{"Dec 01 - 05, 2026", "2026-12-01", "2026-12-05"},
		{"Dec 28 - Jan 04, 2027", "2026-12-28", "2027-01-04"},
		{"Dec 31, 2026", "2026-12-31", "2026-12-31"},
	}
	for _, c := range cases {
		start, end, ok := parseDevpostPeriod(c.in)
		if !ok || start.Format(time.DateOnly) != c.start || end.Format(time.DateOnly) != c.end {
			t.Errorf("%q: got %v %v %v", c.in, start, end, ok)
		}
	}
	for _, bad := range []string{"", "Ongoing", "Dec 22 - Dec 01, 2026"} {
		if _, _, ok := parseDevpostPeriod(bad); ok {
			t.Errorf("%q parsed", bad)
		}
	}
}

func TestMLH(t *testing.T) {
	c := &fakeClient{t: t, routes: map[string]string{"https://www.mlh.com/seasons/2027/events": "mlh.html"}}
	src := mlh{http: c, now: func() time.Time { return day("2026-12-10") }}
	evs := fetch(t, src) // the 2026 season 404s; one season read is a success
	if len(evs) != 2 {
		t.Fatalf("got %d events, want 2", len(evs))
	}
	e := evs[0]
	if e.Title != "Hack Canada 2027" || e.Format != FormatInPerson || e.Country != "ca" || e.City != "Toronto" {
		t.Errorf("event: %+v", e)
	}
	if e.URL != "https://hackcanada.org" || e.EndsAt == nil || len(e.Themes) != 1 {
		t.Errorf("url %q end %v themes %v", e.URL, e.EndsAt, e.Themes)
	}
}

func TestMLHAllSeasonsFail(t *testing.T) {
	src := mlh{http: &fakeClient{t: t}, now: time.Now}
	if _, err := src.Fetch(context.Background()); err == nil {
		t.Fatal("a run that read no season must fail")
	}
}

// A season that errors other than 404 fails the run even when the other season read, so
// Run skips the unseen sweep instead of closing the events it could not see.
func TestMLHPartialSeasonOutageFails(t *testing.T) {
	c := &fakeClient{
		t:      t,
		routes: map[string]string{"https://www.mlh.com/seasons/2027/events": "mlh.html"},
		fail:   map[string]error{"https://www.mlh.com/seasons/2026/": &kit.StatusError{Method: "GET", Code: 500}},
	}
	src := mlh{http: c, now: func() time.Time { return day("2026-12-10") }}
	if _, err := src.Fetch(context.Background()); err == nil {
		t.Fatal("a season outage must fail the run")
	}
}

func TestMLHVenueCityGoesThroughTheDictionary(t *testing.T) {
	for _, c := range []struct{ in, want string }{{"München", "Munich"}, {"Nowhereville Zzz", ""}} {
		ev := mlhEvent{ID: "1", Name: "X", StartsAt: "2027-01-08T22:00:00Z", URL: "/x", FormatType: "physical"}
		ev.VenueAddress = &struct {
			City    string `json:"city"`
			Country string `json:"country"`
		}{City: c.in, Country: "DE"}
		e, ok := ev.toEvent()
		if !ok || e.City != c.want || e.Country != "de" {
			t.Errorf("%q: city %q country %q ok %v", c.in, e.City, e.Country, ok)
		}
	}
}

func TestConfsTechFoldsTopics(t *testing.T) {
	c := &fakeClient{t: t, routes: map[string]string{
		"https://raw.githubusercontent.com/tech-conferences/conference-data/main/conferences/2027/javascript.json": "confstech.json",
		"https://raw.githubusercontent.com/tech-conferences/conference-data/main/conferences/2027/typescript.json": "confstech.json",
	}}
	evs := fetch(t, confsTech{http: c, now: func() time.Time { return day("2026-12-10") }})
	if len(evs) != 2 {
		t.Fatalf("got %d events, want 2 (one per conference, not per topic)", len(evs))
	}
	if got := evs[0].Themes; len(got) != 2 || got[0] != "javascript" || got[1] != "typescript" {
		t.Errorf("themes: %v", got)
	}
	half, java := evs[0], evs[1]
	if half.Format != FormatInPerson || half.Country != "us" {
		t.Errorf("HalfStack: format %q country %q", half.Format, half.Country)
	}
	if java.Format != FormatHybrid || java.Country != "de" || java.EndsAt.Format(time.DateOnly) != "2027-03-03" {
		t.Errorf("JavaLand: %+v", java)
	}
}

func TestDevfolio(t *testing.T) {
	c := &fakeClient{t: t, routes: map[string]string{"https://api.devfolio.co/api/hackathons": "devfolio.json"}}
	evs := fetch(t, NewDevfolio(c))
	if len(evs) != 2 {
		t.Fatalf("got %d events, want 2", len(evs))
	}
	e := evs[0]
	if e.URL != "https://ctf-cicada26.devfolio.co/" || e.Format != FormatOnline || e.RegistrationEndsAt == nil {
		t.Errorf("event: %+v", e)
	}
	if len(e.Themes) != 0 {
		t.Errorf("the open track is not a theme: %v", e.Themes)
	}
}

func TestDevelopersEvents(t *testing.T) {
	c := &fakeClient{t: t, routes: map[string]string{developersEventsURL: "devevents.json"}}
	evs := fetch(t, NewDevelopersEvents(c))
	if len(evs) != 2 {
		t.Fatalf("got %d events, want 2 (the cancelled one dropped)", len(evs))
	}
	conf, online := evs[0], evs[1]
	if conf.Country != "ma" || conf.CFPEndsAt == nil || conf.CFPURL == "" || conf.EndsAt == nil {
		t.Errorf("conference: %+v", conf)
	}
	if online.Format != FormatOnline || online.Location != "" {
		t.Errorf("online: %+v", online)
	}
}

func TestCTFtime(t *testing.T) {
	c := &fakeClient{t: t, routes: map[string]string{"https://ctftime.org/api/v1/events/": "ctftime.json"}}
	evs := fetch(t, NewCTFtime(c))
	if len(evs) != 2 {
		t.Fatalf("got %d events, want 2", len(evs))
	}
	e := evs[0]
	if e.Kind != KindCTF || e.Title != "niteCTF 2026" || e.Organizer != "Cryptonite" || e.URL != "https://ctftime.org/event/3367/" {
		t.Errorf("event: %+v", e)
	}
	if strings.Contains(e.Summary, "<a ") || e.Summary == "" {
		t.Errorf("summary must be plain text: %q", e.Summary)
	}
}

func TestCodeforcesUpcomingOnly(t *testing.T) {
	c := &fakeClient{t: t, routes: map[string]string{"https://codeforces.com/api/contest.list": "codeforces.json"}}
	evs := fetch(t, NewCodeforces(c))
	if len(evs) != 2 {
		t.Fatalf("got %d events, want the 2 not started", len(evs))
	}
	if e := evs[0]; e.Kind != KindContest || e.EndsAt.Sub(e.StartsAt) != 2*time.Hour {
		t.Errorf("event: %+v", e)
	}
}
