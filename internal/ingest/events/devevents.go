package events

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// developersEvents adapts developers.events, a community-kept list of developer
// conferences (open source on GitHub) published as one JSON file. The file holds every
// edition since 2017 (about 4 MB); Run drops the ones already over. Dates
// are epoch milliseconds: one for a one-day event, start and end otherwise.
type developersEvents struct{ http JSONGetter }

const developersEventsURL = "https://developers.events/all-events.json"

// NewDevelopersEvents builds the developers.events adapter.
func NewDevelopersEvents(c JSONGetter) Source { return developersEvents{http: c} }

func (developersEvents) Provider() string { return "developers-events" }

func (developersEvents) Rank() int16 { return 20 }

type developersEvent struct {
	Name      string  `json:"name"`
	Date      []int64 `json:"date"`
	Hyperlink string  `json:"hyperlink"`
	Location  string  `json:"location"`
	City      string  `json:"city"`
	Country   string  `json:"country"`
	Status    string  `json:"status"`
	CFP       struct {
		Link      string `json:"link"`
		UntilDate *int64 `json:"untilDate"`
	} `json:"cfp"`
	Tags []struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	} `json:"tags"`
}

func (s developersEvents) Fetch(ctx context.Context) ([]Event, error) {
	var all []developersEvent
	if err := s.http.GetJSON(ctx, developersEventsURL, &all); err != nil {
		return nil, fmt.Errorf("developers-events: %w", err)
	}
	var out []Event
	for _, d := range all {
		if e, ok := d.toEvent(); ok {
			out = append(out, e)
		}
	}
	return out, nil
}

func (d developersEvent) toEvent() (Event, bool) {
	// Only "open" is going ahead as listed; the rest are free-text states such as
	// "Canceled" or "Postponed in Automn".
	if d.Name == "" || d.Hyperlink == "" || len(d.Date) == 0 || d.Status != "open" {
		return Event{}, false
	}
	start := time.UnixMilli(d.Date[0]).UTC()
	e := Event{
		ExternalID: d.Hyperlink + "|" + start.Format(time.DateOnly),
		Kind:       KindConference,
		Title:      d.Name,
		URL:        d.Hyperlink,
		StartsAt:   start,
		CFPURL:     d.CFP.Link,
		Format:     FormatInPerson,
		Location:   d.Location,
	}
	end := start
	if len(d.Date) > 1 {
		end = time.UnixMilli(d.Date[1]).UTC()
	}
	e.EndsAt = ptr(endOfDay(end))
	if d.CFP.UntilDate != nil {
		e.CFPEndsAt = ptr(endOfDay(time.UnixMilli(*d.CFP.UntilDate).UTC()))
	}
	if strings.EqualFold(strings.TrimSpace(d.Location), "online") {
		e.Format = FormatOnline
		e.Location = ""
	} else {
		e.Country = Country(d.Country)
		e.City, _ = Place(d.Location)
	}
	for _, t := range d.Tags {
		if t.Key == "tech" || t.Key == "topic" {
			e.Themes = append(e.Themes, t.Value)
		}
	}
	validSpan(&e)
	return e, true
}
