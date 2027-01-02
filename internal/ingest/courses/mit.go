package courses

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/dict/lang"
)

// mit adapts MIT Learn, the institute's catalogue over OpenCourseWare, MITx, xPRO and the
// professional schools. It names no language, so that is read from the description, and
// its levels are academic ones (undergraduate, graduate), which say nothing of Level.
type mit struct {
	http  JSONGetter
	pause time.Duration
}

func newMIT(c JSONGetter, wait time.Duration) Source { return mit{http: c, pause: wait} }

func (mit) Provider() string { return "mit-learn" }

const (
	mitBase = "https://api.learn.mit.edu/"
	// mitMaxPages stops a run whose next link never ends (about thirty pages today).
	mitMaxPages = 200
)

type mitCourse struct {
	ID          int64  `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	URL         string `json:"url"`
	Free        *bool  `json:"free"`
	Published   bool   `json:"published"`
	TestMode    bool   `json:"test_mode"`
	OfferedBy   *struct {
		Name string `json:"name"`
	} `json:"offered_by"`
	Image *struct {
		URL string `json:"url"`
	} `json:"image"`
	MinWeeks       float64 `json:"min_weeks"`
	MaxWeeks       float64 `json:"max_weeks"`
	MinWeeklyHours float64 `json:"min_weekly_hours"`
	MaxWeeklyHours float64 `json:"max_weekly_hours"`
}

func (s mit) Fetch(ctx context.Context) ([]Course, error) {
	var out []Course
	// The default order is not stable between pages: on 2027-01-01 a full read repeated 692
	// courses and never returned as many others, which the sweep would then close.
	url := mitBase + "api/v1/courses/?limit=100&sortby=id"
	seen := map[int64]bool{}
	total := 0
	for page := 1; ; page++ {
		if page > mitMaxPages {
			return nil, fmt.Errorf("mit-learn: more than %d pages", mitMaxPages)
		}
		var resp struct {
			Count   int         `json:"count"`
			Next    string      `json:"next"`
			Results []mitCourse `json:"results"`
		}
		if err := s.http.GetJSON(ctx, url, &resp); err != nil {
			return nil, fmt.Errorf("mit-learn: page %d: %w", page, err)
		}
		total = max(total, resp.Count)
		for _, m := range resp.Results {
			seen[m.ID] = true
			if m.Published && !m.TestMode && m.Title != "" && m.URL != "" {
				out = append(out, m.toCourse())
			}
		}
		url = resp.Next
		if url == "" {
			if err := whole(len(seen), total); err != nil {
				return nil, fmt.Errorf("mit-learn: %w", err)
			}
			return out, nil
		}
		if !strings.HasPrefix(url, mitBase) {
			return nil, fmt.Errorf("mit-learn: next page off the API: %s", url)
		}
		if err := pause(ctx, s.pause); err != nil {
			return nil, err
		}
	}
}

func (m mitCourse) toCourse() Course {
	c := Course{
		ExternalID:   strconv.FormatInt(m.ID, 10),
		Title:        m.Title,
		Organization: "MIT",
		URL:          m.URL,
		IsFree:       m.Free,
	}
	if m.OfferedBy != nil && m.OfferedBy.Name != "" {
		c.Organization = m.OfferedBy.Name
	}
	if m.Image != nil {
		c.ImageURL = m.Image.URL
	}
	// A total only when both the weeks and the weekly hours are one figure, not a range.
	if m.MinWeeks == m.MaxWeeks && m.MinWeeklyHours == m.MaxWeeklyHours {
		c.DurationHours = hours(m.MinWeeks * m.MinWeeklyHours)
	}
	c.describe(m.Description)
	c.Language = lang.Detect(c.Summary)
	return c
}
