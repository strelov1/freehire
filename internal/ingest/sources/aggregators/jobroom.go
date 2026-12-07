package aggregators

import (
	"github.com/strelov1/freehire/internal/ingest/sources/kit"

	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/yuin/goldmark"
)

// jobroom adapts Job-Room (job-room.ch), Switzerland's public job portal run by SECO for the
// public employment service. It carries every posting employers must report under the Swiss
// reporting obligation plus the ones the portal collects from employer sites and boards, across
// every trade, so it is boardless (one national search) and an aggregator (the employer is read
// per posting). Its search API is keyless and returns each posting whole, Markdown body included,
// so one walk assembles every Job with no per-posting request.
//
// The search serves only the first jobroomWindow results of a query, and the catalogue (the
// last jobroomMaxDays days) is several times that, so the walk goes oldest day first, one page
// per request, and keeps only the days the page proves complete (see Fetch). It reads the whole
// catalogue or fails, so jobroom is swept by source (FullCatalog). See providers/jobroom.md.
type jobroom struct {
	http     kit.JSONPoster
	pageSize int
}

const (
	// jobroomSearchURL is the search endpoint; its query takes page, size and sort, its JSON body
	// the filters.
	jobroomSearchURL = "https://www.job-room.ch/jobadservice/api/jobAdvertisements/_search"
	// jobroomJobURL is a posting's public page, by id.
	jobroomJobURL = "https://www.job-room.ch/job-search/%s"
	// jobroomMaxDays is the widest onlineSince the API accepts (61 is refused): the catalogue.
	jobroomMaxDays = 60
	// jobroomWindow is how many results the search serves for one query: page*size past it
	// answers 412.
	jobroomWindow = 10000
	// jobroomPageSize is one request's page. It must hold the busiest publication day and a
	// first posting of the next (3,677 was the largest day on 2026-12-07); a posting is ~4.7 KB,
	// so a page is ~38 MB, under the client's 64 MiB body cap, and rides the long-timeout client.
	jobroomPageSize = 8000
)

// NewJobroom builds the Job-Room adapter over the given JSON client.
func NewJobroom(c kit.JSONPoster) kit.Source { return jobroom{http: c, pageSize: jobroomPageSize} }

func (jobroom) Provider() string { return "jobroom" }

// jobroom is a national portal with one search, so its config entry carries no board.
func (jobroom) Boardless() {}

// jobroom aggregates postings from many employers, so it stays in the source facet.
func (jobroom) Aggregator() {}

// FullCatalog: Fetch reads every publication day of the catalogue and fails on any request
// failing, on a day larger than a page, and on a walk that does not reach the newest day, so a
// finished crawl has listed every posting the portal serves publicly.
func (jobroom) FullCatalog() {}

// jobroomQuery is the search's filter body: every posting online in the last OnlineSince days,
// public ones only (DisplayRestricted false: a posting under the reporting obligation is shown
// to job seekers registered with the employment service first).
type jobroomQuery struct {
	WorkloadPercentageMin int      `json:"workloadPercentageMin"`
	WorkloadPercentageMax int      `json:"workloadPercentageMax"`
	OnlineSince           int      `json:"onlineSince"`
	DisplayRestricted     bool     `json:"displayRestricted"`
	ProfessionCodes       []string `json:"professionCodes"`
	Keywords              []string `json:"keywords"`
	CommunalCodes         []string `json:"communalCodes"`
	CantonCodes           []string `json:"cantonCodes"`
}

// jobroomHit is one search result. Only the fields the crawl maps are decoded.
type jobroomHit struct {
	JobAdvertisement jobroomAd `json:"jobAdvertisement"`
}

type jobroomAd struct {
	ID          string `json:"id"`
	Publication struct {
		// StartDate (yyyy-mm-dd) is what onlineSince filters on and date_asc sorts by.
		StartDate        string `json:"startDate"`
		CompanyAnonymous bool   `json:"companyAnonymous"`
	} `json:"publication"`
	JobContent struct {
		ExternalURL     string               `json:"externalUrl"`
		JobDescriptions []jobroomDescription `json:"jobDescriptions"`
		Company         *jobroomCompany      `json:"company"`
		Employment      *jobroomEmployment   `json:"employment"`
		Location        *struct {
			City           string `json:"city"`
			CantonCode     string `json:"cantonCode"`
			CountryIsoCode string `json:"countryIsoCode"`
		} `json:"location"`
		ApplyChannel *struct {
			FormURL string `json:"formUrl"`
		} `json:"applyChannel"`
	} `json:"jobContent"`
}

// jobroomDescription is a posting's text in one language; Description is Markdown.
type jobroomDescription struct {
	LanguageIsoCode string `json:"languageIsoCode"`
	Title           string `json:"title"`
	Description     string `json:"description"`
}

type jobroomCompany struct {
	Name    string `json:"name"`
	Website string `json:"website"`
}

// jobroomEmployment is the workload range in percent, as strings ("80", "100").
type jobroomEmployment struct {
	WorkloadPercentageMin string `json:"workloadPercentageMin"`
	WorkloadPercentageMax string `json:"workloadPercentageMax"`
}

// Fetch lists the whole catalogue. A query serves only jobroomWindow results, so the walk reads
// it by publication day, oldest first: each request asks for the postings online since the
// oldest day not yet read, sorted by publication date ascending, one page. Every day before the
// page's last is complete in it, since the sort puts a day's postings together and a later day
// follows them; the last day may be cut by the page and is read again by the next request. A
// page shorter than the page size is the catalogue's end, every day in it complete.
//
// onlineSince counts days back from the portal's today, which the walk bounds from above by each
// page's oldest day plus the onlineSince it asked for. A page that starts before the day the walk
// resumes at only repeats days already read, which the seen set skips. A page that starts after
// it skipped that day, which still had postings: the portal's day rolled over between requests,
// so the walk widens the window by a day and asks again.
//
// Anything that leaves the read unproven fails the crawl: a request failing, an empty page, a full
// page holding a single day (that day outgrew the page), and a page that neither moves the walk
// forward nor can be narrowed.
func (s jobroom) Fetch(ctx context.Context, _ kit.CompanyEntry) ([]kit.Job, error) {
	seen := map[string]bool{}
	var jobs []kit.Job
	since := jobroomMaxDays
	var today, resumed time.Time
	for {
		page, err := s.search(ctx, since)
		if err != nil {
			return nil, err
		}
		if len(page) == 0 {
			return nil, fmt.Errorf("jobroom: the search listed nothing online since %d days", since)
		}
		firstDay := page[0].JobAdvertisement.Publication.StartDate
		lastDay := page[len(page)-1].JobAdvertisement.Publication.StartDate
		first, errFirst := time.Parse(time.DateOnly, firstDay)
		last, errLast := time.Parse(time.DateOnly, lastDay)
		if errFirst != nil || errLast != nil {
			return nil, fmt.Errorf("jobroom: a posting has no publication date")
		}
		if !resumed.IsZero() && first.After(resumed) {
			today = today.AddDate(0, 0, 1)
			if since = jobroomOnlineSince(today, resumed); since > jobroomMaxDays {
				return nil, fmt.Errorf("jobroom: the postings of %s left the catalogue mid-walk", resumed.Format(time.DateOnly))
			}
			continue
		}
		// first is at least today-since, so first+since bounds the portal's today from above.
		if bound := first.AddDate(0, 0, since); today.IsZero() || bound.Before(today) {
			today = bound
		}
		end := len(page) < s.pageSize
		if !end && firstDay == lastDay {
			return nil, fmt.Errorf("jobroom: the postings of %s fill a whole %d-posting page", firstDay, s.pageSize)
		}
		for _, h := range page {
			a := h.JobAdvertisement
			if !end && a.Publication.StartDate == lastDay {
				break
			}
			if seen[a.ID] {
				continue
			}
			seen[a.ID] = true
			if j, ok := a.toJob(); ok {
				jobs = append(jobs, j)
			}
		}
		if end {
			return jobs, nil
		}
		// A page that ends no later than the walk's resume day made no progress; asking again
		// helps only if the tightened bound narrows the window.
		if last.After(resumed) {
			resumed = last
		} else if jobroomOnlineSince(today, resumed) >= since {
			return nil, fmt.Errorf("jobroom: the walk did not move past %s", resumed.Format(time.DateOnly))
		}
		since = jobroomOnlineSince(today, resumed)
	}
}

// jobroomOnlineSince is the onlineSince that reaches back from today to day. The API refuses 0,
// so a walk resuming at today asks for yesterday too.
func jobroomOnlineSince(today, day time.Time) int {
	return max(1, int(today.Sub(day).Hours()/24))
}

// search requests the first page of postings online in the last since days, oldest first.
func (s jobroom) search(ctx context.Context, since int) ([]jobroomHit, error) {
	q := jobroomQuery{
		WorkloadPercentageMax: 100,
		OnlineSince:           since,
		ProfessionCodes:       []string{},
		Keywords:              []string{},
		CommunalCodes:         []string{},
		CantonCodes:           []string{},
	}
	u := jobroomSearchURL + "?page=0&size=" + strconv.Itoa(s.pageSize) + "&sort=date_asc"
	var page []jobroomHit
	if err := s.http.PostJSON(ctx, u, q, &page); err != nil {
		return nil, fmt.Errorf("jobroom: search online since %d days: %w", since, err)
	}
	return page, nil
}

// toJob maps a posting to a Job, returning ok=false for one with no id, no title or no named
// employer. An anonymous posting names the employment service's own desk ("Arbeitgeberservice")
// in place of the employer, which would file it under a company that is not hiring.
func (a jobroomAd) toJob() (kit.Job, bool) {
	c := a.JobContent
	if a.ID == "" || len(c.JobDescriptions) == 0 || a.Publication.CompanyAnonymous || c.Company == nil || c.Company.Name == "" {
		return kit.Job{}, false
	}
	d := c.JobDescriptions[0]
	for _, alt := range c.JobDescriptions {
		if alt.LanguageIsoCode == "en" {
			d = alt
			break
		}
	}
	if strings.TrimSpace(d.Title) == "" {
		return kit.Job{}, false
	}
	j := kit.Job{
		ExternalID:     a.ID,
		URL:            fmt.Sprintf(jobroomJobURL, a.ID),
		Title:          d.Title,
		Company:        c.Company.Name,
		CompanyWebsite: c.Company.Website,
		Description:    kit.SanitizeHTML(jobroomMarkdownHTML(d.Description)),
		PostedAt:       kit.ParseDate(a.Publication.StartDate),
		EmploymentType: a.employmentType(),
	}
	if l := c.Location; l != nil {
		j.Location = kit.JoinNonEmpty(l.City, l.CantonCode, l.CountryIsoCode)
		j.Countries = kit.CountryFromCode(l.CountryIsoCode)
	}
	// The apply form when the posting names one, else the employer's own posting.
	if c.ApplyChannel != nil && c.ApplyChannel.FormURL != "" {
		j.ApplyMethod, j.ExternalApplyURL = kit.ApplyExternal, c.ApplyChannel.FormURL
	} else if c.ExternalURL != "" {
		j.ApplyMethod, j.ExternalApplyURL = kit.ApplyExternal, c.ExternalURL
	}
	return j, true
}

// employmentType reads the structured workload range: a posting at 100% only is full time, one
// whose range tops out below 100% is part time; a range spanning both (80-100%) states neither.
func (a jobroomAd) employmentType() string {
	e := a.JobContent.Employment
	if e == nil {
		return ""
	}
	lo, errLo := strconv.Atoi(e.WorkloadPercentageMin)
	hi, errHi := strconv.Atoi(e.WorkloadPercentageMax)
	switch {
	case errHi == nil && hi > 0 && hi < 100:
		return "part_time"
	case errLo == nil && errHi == nil && lo == 100 && hi == 100:
		return "full_time"
	}
	return ""
}

// jobroomMarkdownHTML renders a posting's Markdown body. Raw HTML in it (the "<br />" spacers)
// is dropped by goldmark's default renderer, and the result is sanitized by the caller anyway.
func jobroomMarkdownHTML(md string) string {
	if strings.TrimSpace(md) == "" {
		return ""
	}
	var b strings.Builder
	if err := goldmark.Convert([]byte(md), &b); err != nil {
		return ""
	}
	return b.String()
}
