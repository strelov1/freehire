package sources

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/dict/location"
)

// devglobaljobs adapts devglobaljobs.com, a global jobs aggregator. Boardless (one public
// REST API, no per-tenant board) and multi-company, so it stays in the source facet and takes each
// posting's company from the feed.
//
// The /api/v1/jobs endpoint returns recent postings across all categories. Full descriptions are
// fetched via /api/v1/jobs/<id> only for unseen postings that are not ATS-covered (CoverageGated),
// newest first and up to a budget. A posting left unread is deferred to a later run by its
// identity, never stored with the listing's excerpt.
type devglobaljobs struct {
	http           JSONGetter
	maxNewPerRun   int
	deadlineMargin time.Duration
}

const (
	devglobaljobsListURL   = "https://devglobaljobs.com/api/v1/jobs"
	devglobaljobsPageSize  = 100
	devglobaljobsMaxPages  = 100 // bounds pagination against runaway loops; offset is clamped at 10,000
	devglobaljobsDetailURL = "https://devglobaljobs.com/api/v1/jobs/%s"
	// devglobaljobsSweepGrace is wide because the API clamps offset pagination at 10,000, which
	// reaches only the newest day or two of the feed; older postings cannot be re-seen, and a
	// short grace would let the sweep close them while still active. The site drops a posting
	// at 30 days: on 2027-01-02 all 64 sampled postings unseen for longer answered 404, and 24 of
	// 25 unseen for three to 29 days were still served.
	devglobaljobsSweepGrace = 30 * 24 * time.Hour
	// devglobaljobsMaxNewPerRun bounds one run's detail requests. The listing names up to 10,000
	// postings the catalogue may lack, 100 minutes of details at the pacer's rate against a run
	// budget of 40, and a hydrating crawl stores nothing until it returns. 3,000 take half an
	// hour, and a dozen runs a day read several times what the feed adds.
	devglobaljobsMaxNewPerRun   = 3000
	devglobaljobsDeadlineMargin = 5 * time.Minute
)

// NewDevGlobalJobs builds the Dev Global Jobs adapter over the given HTTP client.
func NewDevGlobalJobs(c JSONGetter) Source {
	return devglobaljobs{http: c, maxNewPerRun: devglobaljobsMaxNewPerRun, deadlineMargin: devglobaljobsDeadlineMargin}
}

func (devglobaljobs) Provider() string { return "devglobaljobs" }

func (devglobaljobs) Boardless() {}

func (devglobaljobs) Aggregator() {}

func (devglobaljobs) SweepGrace() time.Duration { return devglobaljobsSweepGrace }

// A run reads only the newest slice of the feed, so an employer that left it never returns to
// the company-scoped close: 56,562 of 58,206 open postings were past the grace window on
// 2027-01-02. What is unseen for longer than the site keeps a posting closes by source.
func (devglobaljobs) SliceBoardListing() {}

type devglobaljobsPosting struct {
	ID                 int64  `json:"id"`
	Title              string `json:"title"`
	Organization       string `json:"organization"`
	Location           string `json:"location"`
	Country            string `json:"country"`
	Category           string `json:"category"`
	SkillCategory      string `json:"skillCategory"`
	JobType            string `json:"jobType"`
	DescriptionExcerpt string `json:"descriptionExcerpt"`
	PostedAt           string `json:"postedAt"`
	URL                string `json:"url"`
}

type devglobaljobsDetail struct {
	Description string `json:"description"`
}

func (s devglobaljobs) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	return s.FetchNew(ctx, e, func(string) bool { return false })
}

func (s devglobaljobs) FetchNew(ctx context.Context, e CompanyEntry, seen func(externalID string) bool) ([]Job, error) {
	return s.FetchNewGated(ctx, e, seen, DetailGate{})
}

func (s devglobaljobs) FetchNewGated(ctx context.Context, _ CompanyEntry, seen func(externalID string) bool, gate DetailGate) ([]Job, error) {
	var postings []devglobaljobsPosting
	for page := 0; page < devglobaljobsMaxPages; page++ {
		offset := page * devglobaljobsPageSize
		listURL := fmt.Sprintf("%s?limit=%d&offset=%d",
			devglobaljobsListURL, devglobaljobsPageSize, offset)
		var resp struct {
			Meta struct {
				HasMore bool `json:"hasMore"`
			} `json:"meta"`
			Jobs []devglobaljobsPosting `json:"jobs"`
		}
		if err := s.http.GetJSON(ctx, listURL, &resp); err != nil {
			if page == 0 {
				return nil, fmt.Errorf("devglobaljobs: list: %w", err)
			}
			log.Printf("devglobaljobs: page %d (offset %d): %v; keeping %d postings", page, offset, err, len(postings))
			break
		}
		postings = append(postings, resp.Jobs...)
		if len(resp.Jobs) < devglobaljobsPageSize || !resp.Meta.HasMore {
			break
		}
	}

	// The feed moves while it is paged, so two pages can name the same posting.
	listed := make(map[int64]bool, len(postings))
	usable := postings[:0]
	for _, p := range postings {
		if p.ID == 0 || p.Organization == "" || p.Title == "" || listed[p.ID] {
			continue
		}
		listed[p.ID] = true
		usable = append(usable, p)
	}
	return hydrateNew(ctx, hydration{Provider: "devglobaljobs", Noun: "posting", Plural: "postings", Unit: "posting details",
		MaxNewPerRun: s.maxNewPerRun, Workers: defaultDetailWorkers, Deadline: s.deadlineMargin, DeferIdentities: true},
		usable, seen, gate,
		nil, // the feed lists its newest postings first
		func(p devglobaljobsPosting) Job { return p.toJob(p.DescriptionExcerpt) },
		func(p devglobaljobsPosting) any { return p.ID },
		s.detail)
}

// detail reads a posting's full text, which the listing only excerpts. A posting the site no
// longer carries answers 404 and is dropped.
func (s devglobaljobs) detail(ctx context.Context, p devglobaljobsPosting) (Job, bool, error) {
	var d devglobaljobsDetail
	if err := s.http.GetJSON(ctx, fmt.Sprintf(devglobaljobsDetailURL, strconv.FormatInt(p.ID, 10)), &d); err != nil {
		if isGone(err) {
			return Job{}, false, nil
		}
		return Job{}, false, err
	}
	if strings.TrimSpace(d.Description) == "" {
		return Job{}, false, errors.New("the detail carries no description")
	}
	return p.toJob(d.Description), true, nil
}

func (p devglobaljobsPosting) toJob(desc string) Job {
	idStr := strconv.FormatInt(p.ID, 10)
	url := p.URL
	if url == "" {
		url = fmt.Sprintf("https://devglobaljobs.com/jobs/detail/%s", idStr)
	}
	job := Job{
		ExternalID:  idStr,
		URL:         url,
		Title:       p.Title,
		Company:     p.Organization,
		Location:    strings.TrimSpace(p.Location),
		Description: sanitizeHTML(html.UnescapeString(desc)),
		PostedAt:    parseRFC3339(p.PostedAt),
	}

	if p.Country != "" {
		if c := location.NormalizeCountry(p.Country); c != "" {
			job.Countries = []string{c}
		}
	}

	locLower := strings.ToLower(p.Location)
	if strings.Contains(locLower, "remote") {
		job.Remote = true
		job.WorkMode = "remote"
	} else if strings.Contains(locLower, "hybrid") {
		job.WorkMode = "hybrid"
	}

	switch strings.ToLower(p.JobType) {
	case "full-time", "full_time":
		job.EmploymentType = "full_time"
	case "part-time", "part_time":
		job.EmploymentType = "part_time"
	case "contract":
		job.EmploymentType = "contract"
	case "internship":
		job.EmploymentType = "internship"
	}

	return job
}
