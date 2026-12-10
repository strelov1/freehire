package events

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

// mlh adapts Major League Hacking's season pages. There is no public API: each season
// page (www.mlh.com/seasons/<year>/events) server-renders its whole list into one JSON
// blob (<script data-page="app" type="application/json">), so one request per season
// reads it. A season is named by the year it ends in and runs from summer to summer, so a
// run reads this year's season and next year's.
type mlh struct {
	http TextGetter
	now  func() time.Time
}

// NewMLH builds the MLH adapter.
func NewMLH(c TextGetter) Source { return mlh{http: c, now: time.Now} }

func (mlh) Provider() string { return "mlh" }

// Rank: MLH has formats and venues but no prizes, so Devpost's copy of a shared event wins.
func (mlh) Rank() int16 { return 20 }

var mlhAppBlob = regexp.MustCompile(`(?s)<script[^>]*data-page="app"[^>]*>(.*?)</script>`)

type mlhEvent struct {
	ID           string `json:"id"`
	Slug         string `json:"slug"`
	Name         string `json:"name"`
	StartsAt     string `json:"startsAt"`
	EndsAt       string `json:"endsAt"`
	URL          string `json:"url"`
	WebsiteURL   string `json:"websiteUrl"`
	Location     string `json:"location"`
	FormatType   string `json:"formatType"`
	LogoURL      string `json:"logoUrl"`
	Organization string `json:"organizationName"`
	CustomFields struct {
		HackathonFocus []string `json:"hackathon_focus"`
	} `json:"customFields"`
	VenueAddress *struct {
		City    string `json:"city"`
		Country string `json:"country"`
	} `json:"venueAddress"`
}

func (s mlh) Fetch(ctx context.Context) ([]Event, error) {
	year := s.now().UTC().Year()
	var out []Event
	var missing []error
	for _, season := range []int{year, year + 1} {
		page, err := s.http.GetText(ctx, "https://www.mlh.com/seasons/"+strconv.Itoa(season)+"/events")
		if notFound(err) {
			// A season MLH has not published (or has retired) is no outage.
			missing = append(missing, fmt.Errorf("mlh: season %d: %w", season, err))
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("mlh: season %d: %w", season, err)
		}
		evs, err := parseMLHPage(page)
		if err != nil {
			return nil, fmt.Errorf("mlh: season %d: %w", season, err)
		}
		out = append(out, evs...)
	}
	// Any other failure fails the run, so Run skips the unseen sweep rather than closing
	// a season it could not read. Both seasons missing means the pages moved.
	if len(out) == 0 && len(missing) > 0 {
		return nil, errors.Join(missing...)
	}
	return out, nil
}

// parseMLHPage reads the upcoming events out of a season page's app blob.
func parseMLHPage(page string) ([]Event, error) {
	m := mlhAppBlob.FindStringSubmatch(page)
	if m == nil {
		return nil, errors.New("no app data on the page")
	}
	var blob struct {
		Props struct {
			UpcomingEvents []mlhEvent `json:"upcomingEvents"`
		} `json:"props"`
	}
	if err := json.Unmarshal([]byte(m[1]), &blob); err != nil {
		return nil, fmt.Errorf("app data: %w", err)
	}
	out := make([]Event, 0, len(blob.Props.UpcomingEvents))
	for _, ev := range blob.Props.UpcomingEvents {
		if e, ok := ev.toEvent(); ok {
			out = append(out, e)
		}
	}
	return out, nil
}

func (ev mlhEvent) toEvent() (Event, bool) {
	start, err := time.Parse(time.RFC3339, ev.StartsAt)
	if ev.ID == "" || ev.Name == "" || err != nil {
		return Event{}, false
	}
	e := Event{
		ExternalID: ev.ID,
		Kind:       KindHackathon,
		Title:      ev.Name,
		URL:        ev.WebsiteURL,
		Organizer:  ev.Organization,
		ImageURL:   ev.LogoURL,
		StartsAt:   start,
		Location:   ev.Location,
		Themes:     ev.CustomFields.HackathonFocus,
	}
	if e.URL == "" {
		e.URL = "https://www.mlh.com" + ev.URL
	}
	if end, err := time.Parse(time.RFC3339, ev.EndsAt); err == nil {
		e.EndsAt = &end
	}
	switch ev.FormatType {
	case "digital":
		e.Format = FormatOnline
	case "hybrid":
		e.Format = FormatHybrid
	default:
		e.Format = FormatInPerson
	}
	if ev.VenueAddress != nil {
		// Through the dictionary like every place: "München" is stored as Munich, and an
		// unknown city is left blank.
		e.City, _ = Place(ev.VenueAddress.City)
		e.Country = Country(ev.VenueAddress.Country)
	}
	if e.Country == "" && e.Format != FormatOnline {
		e.City, e.Country = Place(ev.Location)
	}
	validSpan(&e)
	return e, true
}
