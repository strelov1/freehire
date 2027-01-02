package courses

import (
	"context"
	"fmt"
	"strconv"
	"time"
)

// coursera adapts Coursera's courses.v1 API. Its robots.txt disallows /api/; the owner
// accepted that (2027-01-01), so the adapter asks for large pages and waits between them:
// about thirty requests a run. It states no level and no price.
type coursera struct {
	http  JSONGetter
	pause time.Duration
}

func newCoursera(c JSONGetter, wait time.Duration) Source { return coursera{http: c, pause: wait} }

func (coursera) Provider() string { return "coursera" }

const (
	courseraPage = 1000
	// courseraMaxPages stops a run whose paging never ends (28 pages today).
	courseraMaxPages = 200
	courseraURL      = "https://api.coursera.org/api/courses.v1?includes=partnerIds" +
		"&fields=name,slug,description,primaryLanguages,workload,photoUrl,partnerIds,partners.v1(name)"
)

type courseraCourse struct {
	ID               string   `json:"id"`
	Slug             string   `json:"slug"`
	Name             string   `json:"name"`
	Description      string   `json:"description"`
	PrimaryLanguages []string `json:"primaryLanguages"`
	Workload         string   `json:"workload"`
	PhotoURL         string   `json:"photoUrl"`
	PartnerIDs       []string `json:"partnerIds"`
}

func (s coursera) Fetch(ctx context.Context) ([]Course, error) {
	var out []Course
	start := "0"
	seen := map[string]bool{}
	total := 0
	for page := 1; ; page++ {
		if page > courseraMaxPages {
			return nil, fmt.Errorf("coursera: more than %d pages", courseraMaxPages)
		}
		var resp struct {
			Elements []courseraCourse `json:"elements"`
			Linked   struct {
				Partners []struct {
					ID   string `json:"id"`
					Name string `json:"name"`
				} `json:"partners.v1"`
			} `json:"linked"`
			Paging struct {
				Next  string `json:"next"`
				Total int    `json:"total"`
			} `json:"paging"`
		}
		url := courseraURL + "&limit=" + strconv.Itoa(courseraPage) + "&start=" + start
		if err := s.http.GetJSON(ctx, url, &resp); err != nil {
			return nil, fmt.Errorf("coursera: start %s: %w", start, err)
		}
		partners := make(map[string]string, len(resp.Linked.Partners))
		for _, p := range resp.Linked.Partners {
			partners[p.ID] = p.Name
		}
		total = max(total, resp.Paging.Total)
		for _, e := range resp.Elements {
			seen[e.ID] = true
			if e.ID != "" && e.Slug != "" && e.Name != "" {
				out = append(out, e.toCourse(partners))
			}
		}
		if resp.Paging.Next == "" {
			if err := whole(len(seen), total); err != nil {
				return nil, fmt.Errorf("coursera: %w", err)
			}
			return out, nil
		}
		if _, err := strconv.Atoi(resp.Paging.Next); err != nil {
			return nil, fmt.Errorf("coursera: next start %q is not a number", resp.Paging.Next)
		}
		start = resp.Paging.Next
		if err := pause(ctx, s.pause); err != nil {
			return nil, err
		}
	}
}

func (e courseraCourse) toCourse(partners map[string]string) Course {
	c := Course{
		ExternalID:    e.ID,
		Title:         e.Name,
		URL:           "https://www.coursera.org/learn/" + e.Slug,
		DurationHours: workloadHours(e.Workload),
		ImageURL:      e.PhotoURL,
	}
	// A course taught by several partners is filed under the first.
	if len(e.PartnerIDs) > 0 {
		c.Organization = partners[e.PartnerIDs[0]]
	}
	if len(e.PrimaryLanguages) > 0 {
		c.Language = primaryLanguage(e.PrimaryLanguages[0])
	}
	c.describe(e.Description)
	return c
}
