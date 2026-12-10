package events

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/ingest/sources/kit"
)

// confsTech adapts confs.tech, an MIT-licensed list of developer conferences kept as JSON
// files on GitHub, one per year and topic (conferences/2027/javascript.json). A run reads
// this year's and next year's file for each topic; a file that does not exist yet (404) is
// skipped. A conference listed under two topics is one event with both as themes.
type confsTech struct {
	http JSONGetter
	now  func() time.Time
}

// confsTechTopics are the topic files the repository keeps.
var confsTechTopics = []string{
	"accessibility", "android", "api", "data", "devops", "dotnet", "general", "golang",
	"ios", "iot", "java", "javascript", "kotlin", "leadership", "networking", "opensource",
	"php", "product", "python", "security", "sre", "tech-comm", "testing", "typescript", "ux",
}

// NewConfsTech builds the confs.tech adapter.
func NewConfsTech(c JSONGetter) Source { return confsTech{http: c, now: time.Now} }

func (confsTech) Provider() string { return "confstech" }

// Rank: confs.tech is curated and carries CFP deadlines, so it beats developers.events.
func (confsTech) Rank() int16 { return 10 }

type confsTechConf struct {
	Name       string `json:"name"`
	URL        string `json:"url"`
	StartDate  string `json:"startDate"`
	EndDate    string `json:"endDate"`
	City       string `json:"city"`
	Country    string `json:"country"`
	Online     bool   `json:"online"`
	CFPURL     string `json:"cfpUrl"`
	CFPEndDate string `json:"cfpEndDate"`
}

func (s confsTech) Fetch(ctx context.Context) ([]Event, error) {
	year := s.now().UTC().Year()
	byID := map[string]int{}
	var out []Event
	for _, y := range []int{year, year + 1} {
		for _, topic := range confsTechTopics {
			var confs []confsTechConf
			url := "https://raw.githubusercontent.com/tech-conferences/conference-data/main/conferences/" +
				strconv.Itoa(y) + "/" + topic + ".json"
			if err := s.http.GetJSON(ctx, url, &confs); err != nil {
				var status *kit.StatusError
				if errors.As(err, &status) && status.Code == 404 {
					continue
				}
				return nil, fmt.Errorf("confstech: %d/%s: %w", y, topic, err)
			}
			for _, c := range confs {
				e, ok := c.toEvent(topic)
				if !ok {
					continue
				}
				if i, seen := byID[e.ExternalID]; seen {
					out[i].Themes = append(out[i].Themes, topic)
					continue
				}
				byID[e.ExternalID] = len(out)
				out = append(out, e)
			}
		}
	}
	return out, nil
}

func (c confsTechConf) toEvent(topic string) (Event, bool) {
	start, err := time.Parse(time.DateOnly, c.StartDate)
	if c.Name == "" || c.URL == "" || err != nil {
		return Event{}, false
	}
	e := Event{
		// One conference keeps one URL across years, so the date makes the edition.
		ExternalID: c.URL + "|" + c.StartDate,
		Kind:       KindConference,
		Title:      c.Name,
		URL:        c.URL,
		StartsAt:   start,
		CFPURL:     c.CFPURL,
		Themes:     []string{topic},
	}
	if end, err := time.Parse(time.DateOnly, c.EndDate); err == nil {
		e.EndsAt = ptr(endOfDay(end))
	}
	if cfp, err := time.Parse(time.DateOnly, c.CFPEndDate); err == nil {
		e.CFPEndsAt = ptr(endOfDay(cfp))
	}
	place := strings.TrimSpace(c.City)
	switch {
	case place == "" || strings.EqualFold(place, "online"):
		e.Format = FormatOnline
	case c.Online:
		e.Format = FormatHybrid
	default:
		e.Format = FormatInPerson
	}
	if e.Format != FormatOnline {
		e.Location = strings.Trim(place+", "+c.Country, ", ")
		e.Country = Country(c.Country)
		e.City, _ = Place(e.Location)
	}
	validSpan(&e)
	return e, true
}
