package events

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// devfolio adapts Devfolio's hackathon list (api.devfolio.co, undocumented but open), whose
// hackathons skew Indian and student-run. It pages the ones open for applications. A
// record carries the participants' public profiles too; the adapter reads none of them.
type devfolio struct{ http JSONGetter }

// devfolioMaxPages stops a run if the endpoint ever stops reporting its page count.
const devfolioMaxPages = 20

// NewDevfolio builds the Devfolio adapter.
func NewDevfolio(c JSONGetter) Source { return devfolio{http: c} }

func (devfolio) Provider() string { return "devfolio" }

func (devfolio) Rank() int16 { return 30 }

type devfolioHackathon struct {
	UUID              string `json:"uuid"`
	Name              string `json:"name"`
	Slug              string `json:"slug"`
	Tagline           string `json:"tagline"`
	CoverImg          string `json:"cover_img"`
	StartsAt          string `json:"starts_at"`
	EndsAt            string `json:"ends_at"`
	IsOnline          bool   `json:"is_online"`
	City              string `json:"city"`
	Country           string `json:"country"`
	ParticipantsCount int64  `json:"participants_count"`
	Private           bool   `json:"private"`
	Setting           struct {
		RegEndsAt string `json:"reg_ends_at"`
		IsHybrid  bool   `json:"is_hybrid"`
	} `json:"hackathon_setting"`
	Themes []struct {
		Name string `json:"name"`
	} `json:"themes"`
}

func (s devfolio) Fetch(ctx context.Context) ([]Event, error) {
	var out []Event
	for page := 1; page <= devfolioMaxPages; page++ {
		var resp struct {
			Result []devfolioHackathon `json:"result"`
			Pages  int                 `json:"pages"`
		}
		url := "https://api.devfolio.co/api/hackathons?filter=application_open&page=" + strconv.Itoa(page)
		if err := s.http.GetJSON(ctx, url, &resp); err != nil {
			return nil, fmt.Errorf("devfolio: page %d: %w", page, err)
		}
		for _, h := range resp.Result {
			if e, ok := h.toEvent(); ok {
				out = append(out, e)
			}
		}
		if len(resp.Result) == 0 || page >= resp.Pages {
			break
		}
	}
	return out, nil
}

func (h devfolioHackathon) toEvent() (Event, bool) {
	start, err := time.Parse(time.RFC3339, h.StartsAt)
	if h.UUID == "" || h.Name == "" || h.Slug == "" || h.Private || err != nil {
		return Event{}, false
	}
	e := Event{
		ExternalID: h.UUID,
		Kind:       KindHackathon,
		Title:      h.Name,
		URL:        "https://" + h.Slug + ".devfolio.co/",
		Summary:    Summarize(h.Tagline),
		ImageURL:   h.CoverImg,
		StartsAt:   start,
		Format:     FormatInPerson,
	}
	if end, err := time.Parse(time.RFC3339, h.EndsAt); err == nil {
		e.EndsAt = &end
	}
	if reg, err := time.Parse(time.RFC3339, h.Setting.RegEndsAt); err == nil {
		e.RegistrationEndsAt = &reg
	}
	switch {
	case h.Setting.IsHybrid:
		e.Format = FormatHybrid
	case h.IsOnline:
		e.Format = FormatOnline
	}
	if e.Format != FormatOnline {
		e.Location = strings.Trim(strings.Join([]string{h.City, h.Country}, ", "), ", ")
		e.City, e.Country = Place(e.Location)
	}
	if h.ParticipantsCount > 0 {
		e.Participants = ptr(h.ParticipantsCount)
	}
	for _, t := range h.Themes {
		// "No Restrictions" is Devfolio's open track, not a theme.
		if t.Name != "" && t.Name != "No Restrictions" {
			e.Themes = append(e.Themes, t.Name)
		}
	}
	validSpan(&e)
	return e, true
}
