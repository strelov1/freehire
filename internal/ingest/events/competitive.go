package events

import (
	"context"
	"fmt"
	"strconv"
	"time"
)

// ctftime adapts CTFtime, the calendar of capture-the-flag security competitions, through
// its public API. Its robots.txt asks for ten seconds between requests; one request per
// run reads the next ninety days.
type ctftime struct {
	http JSONGetter
	now  func() time.Time
}

// ctftimeHorizon is how far ahead a run reads.
const ctftimeHorizon = 90 * 24 * time.Hour

// NewCTFtime builds the CTFtime adapter.
func NewCTFtime(c JSONGetter) Source { return ctftime{http: c, now: time.Now} }

func (ctftime) Provider() string { return "ctftime" }

func (ctftime) Rank() int16 { return 10 }

type ctftimeEvent struct {
	ID           int64  `json:"id"`
	Title        string `json:"title"`
	Start        string `json:"start"`
	Finish       string `json:"finish"`
	URL          string `json:"url"`
	CTFtimeURL   string `json:"ctftime_url"`
	Onsite       bool   `json:"onsite"`
	Location     string `json:"location"`
	Logo         string `json:"logo"`
	Description  string `json:"description"`
	Participants int64  `json:"participants"`
	Organizers   []struct {
		Name string `json:"name"`
	} `json:"organizers"`
}

func (s ctftime) Fetch(ctx context.Context) ([]Event, error) {
	now := s.now()
	url := fmt.Sprintf("https://ctftime.org/api/v1/events/?limit=500&start=%d&finish=%d",
		now.Unix(), now.Add(ctftimeHorizon).Unix())
	var evs []ctftimeEvent
	if err := s.http.GetJSON(ctx, url, &evs); err != nil {
		return nil, fmt.Errorf("ctftime: %w", err)
	}
	out := make([]Event, 0, len(evs))
	for _, ev := range evs {
		if e, ok := ev.toEvent(); ok {
			out = append(out, e)
		}
	}
	return out, nil
}

func (ev ctftimeEvent) toEvent() (Event, bool) {
	start, err := time.Parse(time.RFC3339, ev.Start)
	if ev.ID == 0 || ev.Title == "" || err != nil {
		return Event{}, false
	}
	e := Event{
		ExternalID: strconv.FormatInt(ev.ID, 10),
		Kind:       KindCTF,
		Title:      ev.Title,
		URL:        ev.CTFtimeURL,
		Summary:    Summarize(ev.Description),
		ImageURL:   ev.Logo,
		StartsAt:   start,
		Format:     FormatOnline,
		Themes:     []string{"security"},
	}
	if e.URL == "" {
		e.URL = ev.URL
	}
	if len(ev.Organizers) > 0 {
		e.Organizer = ev.Organizers[0].Name
	}
	if end, err := time.Parse(time.RFC3339, ev.Finish); err == nil {
		e.EndsAt = &end
	}
	if ev.Onsite {
		e.Format = FormatInPerson
		e.Location = ev.Location
		e.City, e.Country = Place(ev.Location)
	}
	if ev.Participants > 0 {
		e.Participants = ptr(ev.Participants)
	}
	validSpan(&e)
	return e, true
}

// codeforces adapts Codeforces' official API: the rounds not yet started. Every round is
// online and a couple of hours long.
type codeforces struct{ http JSONGetter }

// NewCodeforces builds the Codeforces adapter.
func NewCodeforces(c JSONGetter) Source { return codeforces{http: c} }

func (codeforces) Provider() string { return "codeforces" }

func (codeforces) Rank() int16 { return 10 }

type codeforcesContest struct {
	ID               int64  `json:"id"`
	Name             string `json:"name"`
	Phase            string `json:"phase"`
	DurationSeconds  int64  `json:"durationSeconds"`
	StartTimeSeconds int64  `json:"startTimeSeconds"`
}

func (s codeforces) Fetch(ctx context.Context) ([]Event, error) {
	var resp struct {
		Status string              `json:"status"`
		Result []codeforcesContest `json:"result"`
	}
	if err := s.http.GetJSON(ctx, "https://codeforces.com/api/contest.list?gym=false", &resp); err != nil {
		return nil, fmt.Errorf("codeforces: %w", err)
	}
	if resp.Status != "OK" {
		return nil, fmt.Errorf("codeforces: status %q", resp.Status)
	}
	var out []Event
	for _, c := range resp.Result {
		if c.Phase != "BEFORE" || c.ID == 0 || c.StartTimeSeconds == 0 {
			continue
		}
		start := time.Unix(c.StartTimeSeconds, 0).UTC()
		out = append(out, Event{
			ExternalID: strconv.FormatInt(c.ID, 10),
			Kind:       KindContest,
			Title:      c.Name,
			URL:        "https://codeforces.com/contests/" + strconv.FormatInt(c.ID, 10),
			Organizer:  "Codeforces",
			StartsAt:   start,
			EndsAt:     ptr(start.Add(time.Duration(c.DurationSeconds) * time.Second)),
			Format:     FormatOnline,
			Themes:     []string{"algorithms"},
		})
	}
	return out, nil
}
