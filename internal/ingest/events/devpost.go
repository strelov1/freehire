package events

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// devpost adapts Devpost's hackathon list. The JSON endpoint behind devpost.com/hackathons
// is undocumented but open (robots.txt allows it); it pages nine at a time, so a run reads
// the open and upcoming hackathons (about 150) in under twenty requests. Its dates are a
// display string ("Oct 27 - Dec 22, 2026"), the submission period, whose end is also the
// deadline to take part.
type devpost struct{ http JSONGetter }

// devpostMaxPages stops a run if the endpoint ever stops reporting its total.
const devpostMaxPages = 40

// NewDevpost builds the Devpost adapter.
func NewDevpost(c JSONGetter) Source { return devpost{http: c} }

func (devpost) Provider() string { return "devpost" }

// Rank: Devpost carries prizes and deadlines, the richest hackathon record.
func (devpost) Rank() int16 { return 10 }

type devpostPage struct {
	Hackathons []devpostHackathon `json:"hackathons"`
	Meta       struct {
		TotalCount int `json:"total_count"`
		PerPage    int `json:"per_page"`
	} `json:"meta"`
}

type devpostHackathon struct {
	ID                int64  `json:"id"`
	Title             string `json:"title"`
	URL               string `json:"url"`
	ThumbnailURL      string `json:"thumbnail_url"`
	SubmissionPeriod  string `json:"submission_period_dates"`
	PrizeAmount       string `json:"prize_amount"`
	RegistrationCount int64  `json:"registrations_count"`
	OrganizationName  string `json:"organization_name"`
	InviteOnly        bool   `json:"invite_only"`
	DisplayedLocation struct {
		Location string `json:"location"`
	} `json:"displayed_location"`
	Themes []struct {
		Name string `json:"name"`
	} `json:"themes"`
}

func (s devpost) Fetch(ctx context.Context) ([]Event, error) {
	var out []Event
	for page := 1; page <= devpostMaxPages; page++ {
		var resp devpostPage
		url := "https://devpost.com/api/hackathons?status[]=open&status[]=upcoming&page=" + strconv.Itoa(page)
		if err := s.http.GetJSON(ctx, url, &resp); err != nil {
			return nil, fmt.Errorf("devpost: page %d: %w", page, err)
		}
		for _, h := range resp.Hackathons {
			if e, ok := h.toEvent(); ok {
				out = append(out, e)
			}
		}
		if len(resp.Hackathons) == 0 || page*max(resp.Meta.PerPage, 1) >= resp.Meta.TotalCount {
			break
		}
	}
	return out, nil
}

// toEvent maps one hackathon, dropping an invite-only one (nobody reading the list can
// join it) and one whose dates do not parse.
func (h devpostHackathon) toEvent() (Event, bool) {
	if h.ID == 0 || h.Title == "" || h.InviteOnly {
		return Event{}, false
	}
	start, end, ok := parseDevpostPeriod(h.SubmissionPeriod)
	if !ok {
		return Event{}, false
	}
	e := Event{
		ExternalID:         strconv.FormatInt(h.ID, 10),
		Kind:               KindHackathon,
		Title:              h.Title,
		URL:                h.URL,
		Organizer:          h.OrganizationName,
		ImageURL:           absoluteURL(h.ThumbnailURL),
		StartsAt:           start,
		EndsAt:             &end,
		RegistrationEndsAt: &end,
		Format:             FormatOnline,
	}
	if loc := strings.TrimSpace(h.DisplayedLocation.Location); loc != "" && !strings.EqualFold(loc, "online") {
		e.Format = FormatInPerson
		e.Location = loc
		e.City, e.Country = Place(loc)
	}
	e.Prize, e.PrizeUSD = Prize(h.PrizeAmount)
	if h.RegistrationCount > 0 {
		e.Participants = ptr(h.RegistrationCount)
	}
	for _, t := range h.Themes {
		e.Themes = append(e.Themes, t.Name)
	}
	return e, true
}

// absoluteURL gives a protocol-relative URL ("//cdn…") a scheme.
func absoluteURL(u string) string {
	if strings.HasPrefix(u, "//") {
		return "https:" + u
	}
	return u
}

// parseDevpostPeriod reads Devpost's display range. Seen forms: "Oct 27 - Dec 22, 2026",
// "Nov 11, 2026 - Jan 11, 2027", "Dec 01 - 05, 2026" and, for a one-day event,
// "Dec 31, 2026". The left side borrows the year
// from the right (a year earlier when its month is later, a range across New Year), and a
// bare right day borrows the left month.
func parseDevpostPeriod(s string) (start, end time.Time, ok bool) {
	left, right, found := strings.Cut(s, " - ")
	if !found {
		day, err := time.Parse("Jan 02, 2006", strings.TrimSpace(s))
		return day, endOfDay(day), err == nil
	}
	left, right = strings.TrimSpace(left), strings.TrimSpace(right)
	end, err := time.Parse("Jan 02, 2006", right)
	if err != nil {
		lm, lerr := time.Parse("Jan 02", strings.SplitN(left, ",", 2)[0])
		dayYear, derr := time.Parse("02, 2006", right)
		if lerr != nil || derr != nil {
			return time.Time{}, time.Time{}, false
		}
		end = time.Date(dayYear.Year(), lm.Month(), dayYear.Day(), 0, 0, 0, 0, time.UTC)
	}
	start, err = time.Parse("Jan 02, 2006", left)
	if err != nil {
		md, merr := time.Parse("Jan 02", left)
		if merr != nil {
			return time.Time{}, time.Time{}, false
		}
		year := end.Year()
		if md.Month() > end.Month() {
			year--
		}
		start = time.Date(year, md.Month(), md.Day(), 0, 0, 0, 0, time.UTC)
	}
	return start, endOfDay(end), !end.Before(start)
}
