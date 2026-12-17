package sources

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"
	"golang.org/x/time/rate"
)

// swissdevjobs adapts SwissDevJobs (swissdevjobs.ch), a Swiss IT-only job board, almost every
// posting with a yearly CHF salary. Boardless and an aggregator: the employer is read per posting.
// See the "SwissDevJobs traps" section of AGENTS.md.
//
// The same platform (DevITjobs) runs one site per market, every one with the same feed, the same
// posting pages and the same row shape, so one adapter serves them under different provider keys;
// swissdevjobsSite holds what differs: the host, the country and the salary currency. See
// providers/swissdevjobs.md.
//
// The listing is the site's own public feed, /api/jobsLight: the whole catalogue in one request,
// everything but the body. The body is bought from the posting page, whose server-rendered
// window.__detailedJob holds the posting, only for postings the catalogue lacks.
type swissdevjobs struct {
	site           swissdevjobsSite
	get            swissdevjobsHTTP
	limiter        waiter
	maxNewPerRun   int
	deadlineMargin time.Duration
}

type swissdevjobsHTTP interface {
	JSONGetter
	TextGetter
}

// swissdevjobsSite is what differs between the platform's sites.
type swissdevjobsSite struct {
	provider string
	base     string // public site, which the feed and the posting pages are read from
	// place names a row's fallback country and the currency of its yearly salary, both fixed per
	// site except on the North American one, which mixes two.
	place func(swissdevjobsJob) (country, currency string)
	// detailPaths are the posting page's addresses, tried in turn; the first is the canonical one.
	detailPaths []string
}

func fixedPlace(country, currency string) func(swissdevjobsJob) (string, string) {
	return func(swissdevjobsJob) (string, string) { return country, currency }
}

var (
	swissdevjobsSwissSite = swissdevjobsSite{
		provider: "swissdevjobs",
		base:     swissdevjobsBase,
		place:    fixedPlace("ch", "CHF"),
		// The site sometimes serves a page with its state left as the literal "JOB_PLACEHOLDER", and
		// which address does so varies from request to request, so a placeholder is retried under
		// the next address before the posting is deferred.
		detailPaths: []string{"/jobs/", "/de/jobs/", "/fr/jobs/"},
	}
	// germantechjobs.de: German IT jobs, salary in EUR, mostly German-language postings.
	germanTechJobsSite = swissdevjobsSite{
		provider:    "germantechjobs",
		base:        "https://germantechjobs.de",
		place:       fixedPlace("de", "EUR"),
		detailPaths: devitjobsDetailPaths,
	}
	// devitjobs.uk: UK IT jobs, salary in GBP.
	devitjobsUKSite = swissdevjobsSite{
		provider:    "devitjobsuk",
		base:        "https://devitjobs.uk",
		place:       fixedPlace("gb", "GBP"),
		detailPaths: devitjobsDetailPaths,
	}
	// devitjobs.nl: Dutch IT jobs, salary in EUR.
	devitjobsNLSite = swissdevjobsSite{
		provider:    "devitjobsnl",
		base:        "https://devitjobs.nl",
		place:       fixedPlace("nl", "EUR"),
		detailPaths: devitjobsDetailPaths,
	}
	// devitjobs.com: United States and Canada; a row's stateCategory is "Canada" or a US state.
	devitjobsComSite = swissdevjobsSite{
		provider: "devitjobscom",
		base:     "https://devitjobs.com",
		place: func(r swissdevjobsJob) (string, string) {
			if r.State == "Canada" {
				return "ca", "CAD"
			}
			return "us", "USD"
		},
		detailPaths: devitjobsDetailPaths,
	}
	// devitjobsDetailPaths: the placeholder page is served at the default-locale address and the
	// /en/ variant of it renders the posting (measured on devitjobs.nl, 2026-12-17); the other
	// locales only redirect to the default address.
	devitjobsDetailPaths = []string{"/jobs/", "/en/jobs/"}
)

func (st swissdevjobsSite) listURL() string { return st.base + "/api/jobsLight" }

func (st swissdevjobsSite) url(r swissdevjobsJob) string { return st.base + "/jobs/" + r.Slug }

const (
	swissdevjobsBase    = "https://swissdevjobs.ch"
	swissdevjobsListURL = swissdevjobsBase + "/api/jobsLight"
	// swissdevjobsRequestInterval paces every request at one a second — a courtesy ceiling, not a
	// measured limit.
	swissdevjobsRequestInterval = time.Second
	swissdevjobsDetailWorkers   = 2
	// swissdevjobsMaxNewPerRun bounds one run's posting pages; the board is small enough that a first
	// run reads it whole.
	swissdevjobsMaxNewPerRun   = 1000
	swissdevjobsDeadlineMargin = 5 * time.Minute
	swissdevjobsDetailMarker   = "window.__detailedJob ="
)

// NewSwissDevJobs builds the swissdevjobs.ch adapter over the given client.
func NewSwissDevJobs(c swissdevjobsHTTP) Source { return newSwissDevJobsSite(swissdevjobsSwissSite, c) }

// NewGermanTechJobs builds the germantechjobs.de adapter over the given client.
func NewGermanTechJobs(c swissdevjobsHTTP) Source { return newSwissDevJobsSite(germanTechJobsSite, c) }

// NewDevITJobsUK builds the devitjobs.uk adapter over the given client.
func NewDevITJobsUK(c swissdevjobsHTTP) Source { return newSwissDevJobsSite(devitjobsUKSite, c) }

// NewDevITJobsNL builds the devitjobs.nl adapter over the given client.
func NewDevITJobsNL(c swissdevjobsHTTP) Source { return newSwissDevJobsSite(devitjobsNLSite, c) }

// NewDevITJobsCom builds the devitjobs.com adapter over the given client.
func NewDevITJobsCom(c swissdevjobsHTTP) Source { return newSwissDevJobsSite(devitjobsComSite, c) }

func newSwissDevJobsSite(site swissdevjobsSite, c swissdevjobsHTTP) Source {
	return swissdevjobs{
		site:           site,
		get:            c,
		limiter:        rate.NewLimiter(rate.Every(swissdevjobsRequestInterval), 1),
		maxNewPerRun:   swissdevjobsMaxNewPerRun,
		deadlineMargin: swissdevjobsDeadlineMargin,
	}
}

func (s swissdevjobs) Provider() string { return s.site.provider }

// One national board, no per-tenant id.
func (swissdevjobs) Boardless() {}

// The employer is named per posting.
func (swissdevjobs) Aggregator() {}

// swissdevjobsJob is one feed row; the posting page's state adds the three text fields.
type swissdevjobsJob struct {
	ID           string   `json:"_id"`
	Slug         string   `json:"jobUrl"`
	Name         string   `json:"name"`
	Company      string   `json:"company"`
	City         string   `json:"actualCity"`
	ActiveFrom   string   `json:"activeFrom"`
	Workplace    string   `json:"workplace"`
	JobType      string   `json:"jobType"`
	ExpLevel     string   `json:"expLevel"`
	MetaCategory string   `json:"metaCategory"`
	SalaryFrom   *float64 `json:"annualSalaryFrom"`
	SalaryTo     *float64 `json:"annualSalaryTo"`
	Paused       bool     `json:"isPaused"`
	// State is a US state or "Canada", on devitjobs.com only.
	State string `json:"stateCategory"`
	// Only on the posting page.
	Description      string `json:"description"`
	Responsibilities string `json:"responsibilitiesTextArea"`
	Requirements     string `json:"requirementsMustTextArea"`
	Outdated         bool   `json:"isDisabledOrOutdated"`
}

// Fetch is the list-only fallback HydratingSource specifies: everything is unseen.
func (s swissdevjobs) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	return s.FetchNew(ctx, e, func(string) bool { return false })
}

func (s swissdevjobs) FetchNew(ctx context.Context, e CompanyEntry, seen func(externalID string) bool) ([]Job, error) {
	return s.FetchNewGated(ctx, e, seen, DetailGate{})
}

// FetchNewGated reads the feed, refreshes the postings already stored, yields body-less those the
// pipeline will discard anyway, and reads up to maxNewPerRun of the rest. A posting whose page
// cannot be read is not yielded; a later run tries again.
func (s swissdevjobs) FetchNewGated(ctx context.Context, _ CompanyEntry, seen func(externalID string) bool, gate DetailGate) ([]Job, error) {
	rows, err := s.list(ctx)
	if err != nil {
		return nil, err
	}
	return hydrateNew(ctx, hydration{Provider: s.site.provider, Noun: "posting", Plural: "postings", Unit: "posting pages",
		MaxNewPerRun: s.maxNewPerRun, Workers: swissdevjobsDetailWorkers, Deadline: s.deadlineMargin}, rows, seen, gate,
		nil,
		s.baseJob,
		func(r swissdevjobsJob) any { return r.Slug },
		s.detail)
}

// list reads the feed and keeps the live postings with an id, a page, a title and an employer.
func (s swissdevjobs) list(ctx context.Context) ([]swissdevjobsJob, error) {
	if err := s.limiter.Wait(ctx); err != nil {
		return nil, err
	}
	var rows []swissdevjobsJob
	if err := s.get.GetJSON(ctx, s.site.listURL(), &rows); err != nil {
		return nil, fmt.Errorf("%s: feed: %w", s.site.provider, err)
	}
	var out []swissdevjobsJob
	for _, r := range rows {
		if r.Paused || r.ID == "" || r.Slug == "" || collapseSpace(r.Name) == "" || collapseSpace(r.Company) == "" {
			continue
		}
		out = append(out, r)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s: feed carries no posting", s.site.provider)
	}
	return out, nil
}

// baseJob is the Job the feed row alone supports: everything but the body.
func (s swissdevjobs) baseJob(r swissdevjobsJob) Job {
	country, currency := s.site.place(r)
	job := Job{
		ExternalID:        r.ID,
		URL:               s.site.url(r),
		Title:             collapseSpace(r.Name),
		Company:           collapseSpace(r.Company),
		Location:          collapseSpace(r.City),
		PostedAt:          NotFuture(parseRFC3339(r.ActiveFrom)),
		WorkMode:          swissdevjobsWorkMode(r.Workplace),
		EmploymentType:    swissdevjobsEmploymentType(r.JobType),
		Seniority:         swissdevjobsSeniority(r.ExpLevel),
		FallbackCountries: []string{country},
		// An IT-only board; its "business" category is sales and business development.
		IsTechHint: r.MetaCategory != "business",
	}
	job.Remote = job.WorkMode == "remote"
	if r.SalaryFrom != nil && *r.SalaryFrom > 0 {
		lo := int(*r.SalaryFrom)
		hi := lo
		if r.SalaryTo != nil && int(*r.SalaryTo) >= lo {
			hi = int(*r.SalaryTo)
		}
		job.SalaryMin, job.SalaryMax, job.SalaryCurrency, job.SalaryPeriod = &lo, &hi, currency, "year"
	}
	return job
}

// errSwissdevjobsPlaceholder is a page served without its posting state.
var errSwissdevjobsPlaceholder = errors.New("page carries a placeholder instead of the posting state")

// detail fetches the posting page and reads its state. A posting the site no longer carries
// answers 404, or a page whose posting is flagged outdated, and is not yielded.
func (s swissdevjobs) detail(ctx context.Context, r swissdevjobsJob) (Job, bool, error) {
	d, err := s.state(ctx, s.site.url(r))
	if err != nil {
		if isGone(err) {
			return Job{}, false, nil
		}
		// Only the canonical address answers for the posting's existence; after a placeholder
		// any failure of another address leaves the posting deferred, never gone.
		for _, path := range s.site.detailPaths[1:] {
			if !errors.Is(err, errSwissdevjobsPlaceholder) {
				break
			}
			var alt swissdevjobsJob
			if alt, err = s.state(ctx, s.site.base+path+r.Slug); err == nil {
				d = alt
				break
			}
			err = errSwissdevjobsPlaceholder
		}
		if err != nil {
			return Job{}, false, err
		}
	}
	if d.ID != r.ID {
		return Job{}, false, fmt.Errorf("page state is posting %q", d.ID)
	}
	if d.Outdated || d.Paused {
		return Job{}, false, nil
	}
	body := swissdevjobsBody(d)
	if body == "" {
		return Job{}, false, nil
	}
	job := s.baseJob(r)
	job.Description = body
	return job, true, nil
}

// state fetches one posting page and decodes its window.__detailedJob.
func (s swissdevjobs) state(ctx context.Context, url string) (swissdevjobsJob, error) {
	if err := s.limiter.Wait(ctx); err != nil {
		return swissdevjobsJob{}, err
	}
	page, err := s.get.GetText(ctx, url)
	if err != nil {
		return swissdevjobsJob{}, err
	}
	i := strings.Index(page, swissdevjobsDetailMarker)
	if i < 0 {
		return swissdevjobsJob{}, errors.New("page carries no posting state")
	}
	raw := json.RawMessage{}
	if err := json.NewDecoder(strings.NewReader(page[i+len(swissdevjobsDetailMarker):])).Decode(&raw); err != nil {
		return swissdevjobsJob{}, fmt.Errorf("posting state: %w", err)
	}
	if len(raw) > 0 && raw[0] == '"' {
		return swissdevjobsJob{}, errSwissdevjobsPlaceholder
	}
	var d swissdevjobsJob
	if err := json.Unmarshal(raw, &d); err != nil {
		return swissdevjobsJob{}, fmt.Errorf("posting state: %w", err)
	}
	return d, nil
}

// swissdevjobsBody joins the posting's three plain-text fields, each section under the heading
// the page shows it with.
func swissdevjobsBody(d swissdevjobsJob) string {
	var b strings.Builder
	for _, sec := range [][2]string{
		{"", d.Description},
		{"Responsibilities", d.Responsibilities},
		{"Requirements", d.Requirements},
	} {
		text := strings.TrimSpace(sec[1])
		if text == "" {
			continue
		}
		if sec[0] != "" {
			b.WriteString("<h3>" + html.EscapeString(sec[0]) + "</h3>")
		}
		b.WriteString(plainTextToHTML(text))
	}
	return sanitizeHTML(b.String())
}

func swissdevjobsWorkMode(w string) string {
	switch w {
	case "remote":
		return "remote"
	case "hybrid":
		return "hybrid"
	case "office":
		return "onsite"
	}
	return ""
}

func swissdevjobsEmploymentType(t string) string {
	switch t {
	case "Full-Time":
		return "full_time"
	case "Part-Time":
		return "part_time"
	case "Internship":
		return "internship"
	case "Contract", "Freelance":
		return "contract"
	}
	return ""
}

// swissdevjobsSeniority maps the board's four levels; "Regular" is its middle one.
func swissdevjobsSeniority(l string) string {
	switch l {
	case "Junior":
		return "junior"
	case "Regular":
		return "middle"
	case "Senior":
		return "senior"
	case "Lead":
		return "lead"
	}
	return ""
}
