package aggregators

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	"github.com/yuin/goldmark"
	"golang.org/x/time/rate"

	"github.com/strelov1/freehire/internal/dict/skilltag"
	"github.com/strelov1/freehire/internal/ingest/sources/kit"
	"github.com/strelov1/freehire/internal/platform/json"
)

// startupmap adapts startupmap.one/jobs, a European startup job board aggregating roles from
// company career pages. Boardless and multi-company. The site's own public /api/jobs document
// lists every live role (15,896 on 2026-12-20); it omits company names and descriptions, so
// each unseen posting is hydrated in two steps: /api/jobs/<jobs_id> resolves the posting's
// url_code, then its /job/<url_code> page redirects to the canonical slug whose inlined
// __job__/__startup__ JSON carries the title, employer, location and Markdown body. Not every
// page emits a schema.org JobPosting block (posts with no description do not), so the JSON
// payloads are the primary read. Seen postings are refreshed by identity.
// See providers/startupmap.md.
type startupmapHTTP interface {
	GetStream(ctx context.Context, url, accept string, fn func(io.Reader) error) error
	kit.JSONGetter
	kit.HTMLGetter
}

type startupmap struct {
	http    startupmapHTTP
	limiter *rate.Limiter
}

const (
	startupmapBase            = "https://startupmap.one"
	startupmapListURL         = startupmapBase + "/api/jobs?b=mxv8e3dk"
	startupmapJobAPIURL       = startupmapBase + "/api/jobs/"
	startupmapJobPageURL      = startupmapBase + "/job/"
	startupmapMaxNew          = 600
	startupmapWorkers         = 6
	startupmapMarginMin       = 5 * time.Minute
	startupmapRequestInterval = 200 * time.Millisecond
)

var startupmapHydration = kit.Hydration{
	Provider:        "startupmap",
	Noun:            "posting",
	Plural:          "postings",
	Unit:            "posting pages",
	MaxNewPerRun:    startupmapMaxNew,
	Workers:         startupmapWorkers,
	Deadline:        startupmapMarginMin,
	DeferIdentities: true,
}

// NewStartupmap builds the StartupMap adapter over the given streaming JSON and HTML client,
// paced to five requests a second across the listing and detail paths.
func NewStartupmap(c startupmapHTTP) kit.Source {
	return startupmap{http: c, limiter: rate.NewLimiter(rate.Every(startupmapRequestInterval), 2)}
}

func (s startupmap) wait(ctx context.Context) error {
	if s.limiter == nil {
		return nil
	}
	return s.limiter.Wait(ctx)
}

func (startupmap) Provider() string { return "startupmap" }

func (startupmap) Boardless() {}

func (startupmap) Aggregator() {}

// FullCatalog: every run reads the whole /api/jobs document; a failed or empty listing fails the
// run. A listed posting left unread for the detail budget or a failed detail keeps its listing
// identity as a Deferred marker, so a stored posting the run did not see is genuinely gone, even
// when its employer has left the catalogue. See the fullCatalog interface (sources/markers.go)
// for the bar.
func (startupmap) FullCatalog() {}

type startupmapListingJob struct {
	JobsID          string `json:"jobs_id"`
	JobTitle        string `json:"job_title"`
	LocationDisplay string `json:"location_display"`
	IsRemote        bool   `json:"is_remote"`
	WorkplaceType   string `json:"workplace_type"`
	PostedAt        string `json:"posted_at"`
}

func (p startupmapListingJob) baseJob() kit.Job {
	workMode := kit.WorkplaceTypeMode(p.WorkplaceType)
	if workMode == "" && p.IsRemote {
		workMode = "remote"
	}
	return kit.Job{
		ExternalID: p.JobsID,
		Title:      strings.TrimSpace(p.JobTitle),
		Location:   strings.TrimSpace(p.LocationDisplay),
		Remote:     p.IsRemote || workMode == "remote",
		WorkMode:   workMode,
	}
}

// Fetch is the fallback HydratingSource specifies: every posting is unseen.
func (s startupmap) Fetch(ctx context.Context, e kit.CompanyEntry) ([]kit.Job, error) {
	return s.FetchNew(ctx, e, func(string) bool { return false })
}

func (s startupmap) FetchNew(ctx context.Context, _ kit.CompanyEntry, seen func(externalID string) bool) ([]kit.Job, error) {
	list, err := s.list(ctx)
	if err != nil {
		return nil, err
	}
	return kit.HydrateNew(ctx, startupmapHydration, list, seen, kit.DetailGate{},
		nil,
		startupmapListingJob.baseJob,
		func(p startupmapListingJob) any { return p.JobsID },
		s.detail,
	)
}

func (s startupmap) list(ctx context.Context) ([]startupmapListingJob, error) {
	if err := s.wait(ctx); err != nil {
		return nil, err
	}
	var raw []startupmapListingJob
	err := s.http.GetStream(ctx, startupmapListURL, "application/json", func(r io.Reader) error {
		return json.NewDecoder(r).Decode(&raw)
	})
	if err != nil {
		return nil, fmt.Errorf("startupmap: listing: %w", err)
	}
	seen := map[string]bool{}
	out := make([]startupmapListingJob, 0, len(raw))
	for _, p := range raw {
		if p.JobsID == "" || seen[p.JobsID] {
			continue
		}
		seen[p.JobsID] = true
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("startupmap: listing carries no jobs")
	}
	return out, nil
}

type startupmapJobScript struct {
	Closed  bool   `json:"closed"`
	URLCode string `json:"urlCode"`
	Job     struct {
		JobTitle        string   `json:"job_title"`
		JobLocation     string   `json:"job_location"`
		LocationDisplay string   `json:"location_display"`
		JobCountry      string   `json:"job_country"`
		WorkplaceType   string   `json:"workplace_type"`
		PostedAt        string   `json:"posted_at"`
		FirstSeenAt     string   `json:"first_seen_at"`
		Type            []string `json:"type"`
	} `json:"job"`
	Text struct {
		Description string `json:"description"`
		Facts       struct {
			Stack []string `json:"stack"`
		} `json:"facts"`
	} `json:"text"`
}

type startupmapStartupScript struct {
	Canonical string `json:"canonical"`
	Startup   struct {
		Name       string `json:"name"`
		Country    string `json:"country"`
		WebsiteURL string `json:"website_url"`
		OfficeCity string `json:"office_city"`
	} `json:"startup"`
}

func (s startupmap) detail(ctx context.Context, p startupmapListingJob) (kit.Job, bool, error) {
	if err := s.wait(ctx); err != nil {
		return kit.Job{}, false, err
	}
	var meta struct {
		URLCcode string `json:"url_code"`
	}
	if err := s.http.GetJSON(ctx, startupmapJobAPIURL+url.PathEscape(p.JobsID), &meta); err != nil {
		if kit.IsGone(err) {
			return kit.Job{}, false, nil
		}
		return kit.Job{}, false, err
	}
	code := strings.TrimSpace(meta.URLCcode)
	if code == "" {
		return kit.Job{}, false, fmt.Errorf("startupmap: posting %s has no url_code", p.JobsID)
	}
	if err := s.wait(ctx); err != nil {
		return kit.Job{}, false, err
	}
	root, err := s.http.GetHTML(ctx, startupmapJobPageURL+url.PathEscape(code))
	if err != nil {
		if kit.IsGone(err) {
			return kit.Job{}, false, nil
		}
		return kit.Job{}, false, err
	}
	var jobScript startupmapJobScript
	rawJob := kit.ScriptTextByID(root, "__job__")
	if rawJob == "" || json.Unmarshal([]byte(rawJob), &jobScript) != nil {
		return kit.Job{}, false, fmt.Errorf("startupmap: posting %s page carries no __job__ payload", p.JobsID)
	}
	if jobScript.Closed {
		return kit.Job{}, false, nil
	}
	var startupScript startupmapStartupScript
	rawStartup := kit.ScriptTextByID(root, "__startup__")
	if rawStartup == "" || json.Unmarshal([]byte(rawStartup), &startupScript) != nil {
		return kit.Job{}, false, fmt.Errorf("startupmap: posting %s page carries no __startup__ payload", p.JobsID)
	}
	title := strings.TrimSpace(jobScript.Job.JobTitle)
	if title == "" {
		title = strings.TrimSpace(p.JobTitle)
	}
	company := strings.TrimSpace(startupScript.Startup.Name)
	if title == "" || company == "" {
		return kit.Job{}, false, fmt.Errorf("startupmap: posting %s lacks a title or employer", p.JobsID)
	}
	jobURL := strings.TrimSpace(startupScript.Canonical)
	if jobURL == "" {
		jobURL = startupmapJobPageURL + url.PathEscape(code)
	}
	workMode := kit.WorkplaceTypeMode(jobScript.Job.WorkplaceType)
	if workMode == "" {
		workMode = kit.WorkplaceTypeMode(p.WorkplaceType)
	}
	remote := workMode == "remote" || p.IsRemote
	if workMode == "" && remote {
		workMode = "remote"
	}
	location := strings.TrimSpace(jobScript.Job.LocationDisplay)
	if location == "" {
		location = strings.TrimSpace(jobScript.Job.JobLocation)
	}
	if location == "" {
		location = strings.TrimSpace(p.LocationDisplay)
	}
	if location == "" {
		location = strings.TrimSpace(startupScript.Startup.OfficeCity)
	}
	var countries, fallbackCountries []string
	if jobCountry := strings.TrimSpace(jobScript.Job.JobCountry); jobCountry != "" {
		countries = kit.CountriesFromCodes([]string{jobCountry})
	}
	if employerCountry := strings.TrimSpace(startupScript.Startup.Country); employerCountry != "" {
		fallbackCountries = kit.CountriesFromCodes([]string{employerCountry})
	}
	postedAt := kit.ParseRFC3339(jobScript.Job.PostedAt)
	if postedAt == nil {
		postedAt = kit.ParseRFC3339(jobScript.Job.FirstSeenAt)
	}
	if postedAt == nil {
		postedAt = kit.ParseRFC3339(p.PostedAt)
	}
	job := kit.Job{
		ExternalID:        p.JobsID,
		URL:               jobURL,
		Title:             title,
		Company:           company,
		CompanyWebsite:    strings.TrimSpace(startupScript.Startup.WebsiteURL),
		Location:          location,
		Countries:         countries,
		FallbackCountries: fallbackCountries,
		Description:       startupmapDescription(jobScript.Text.Description),
		Remote:            remote,
		WorkMode:          workMode,
		PostedAt:          postedAt,
	}
	stack := jobScript.Text.Facts.Stack
	if len(stack) == 0 {
		stack = nil
	}
	if len(stack) > 0 {
		job.Skills = skilltag.Canonicalize(stack)
	}
	return job, true, nil
}

// startupmapDescription renders the posting's Markdown body to sanitized HTML.
func startupmapDescription(md string) string {
	if strings.TrimSpace(md) == "" {
		return ""
	}
	var b strings.Builder
	if err := goldmark.Convert([]byte(md), &b); err != nil {
		return ""
	}
	return kit.SanitizeHTML(b.String())
}
