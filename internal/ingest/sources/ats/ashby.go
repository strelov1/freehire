package ats

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/ingest/sources/kit"
)

// ashbyBaseURL is the Ashby public job-board API root.
const ashbyBaseURL = "https://api.ashbyhq.com/posting-api/job-board"

// ashbyLinkCheckTimeout bounds movedCareersPage's two requests together. They run on the
// crawl run's deadline, and a jobs.ashbyhq.com held after a 429 waits up to a minute per
// request, which every Ashby board would otherwise pay in full.
const ashbyLinkCheckTimeout = 10 * time.Second

// ashbyOrgOp asks the embed GraphQL (ashbyGQLURL) for the careers page an organisation set
// in Ashby to list its jobs on its own site.
const (
	ashbyOrgOp    = "ApiOrganizationFromHostedJobsPageName"
	ashbyOrgQuery = `query ApiOrganizationFromHostedJobsPageName($organizationHostedJobsPageName: String!) { ` +
		`organization: organizationFromHostedJobsPageName(organizationHostedJobsPageName: $organizationHostedJobsPageName) ` +
		`{ customJobsPageUrl } }`
)

// ashbyHTTP is what movedCareersPage needs on top of the listing's JSON GET.
type ashbyHTTP interface {
	kit.JSONGetter
	kit.JSONPoster
	kit.HTMLGetter
}

// ashby adapts the Ashby public job-board API. The list endpoint carries an HTML
// description and the posting's workplace type, so no per-posting detail request is needed.
type ashby struct {
	http kit.JSONGetter
}

// NewAshby builds the Ashby adapter over the given HTTP client.
func NewAshby(c kit.JSONGetter) kit.Source { return ashby{http: c} }

func (ashby) Provider() string { return "ashby" }

// fullBoardListing: the listing is a single unpaginated request returning the board's whole
// jobs array — no loop that could stop early. movedCareersPage after it only rewrites links.
// See the fullBoardListing interface for the bar.
func (ashby) FullBoardListing() {}

// emptyBoardListing: an unknown board answers 404, and an emptied one answers 200 with "jobs": [];
// an envelope without the array fails Fetch. See the emptyBoardListing interface for the bar.
func (ashby) EmptyBoardListing() {}

func (a ashby) Fetch(ctx context.Context, e kit.CompanyEntry) ([]kit.Job, error) {
	// includeCompensation=true is required: omitted, the API silently drops the compensation
	// object rather than erroring.
	listingURL := fmt.Sprintf("%s/%s?includeCompensation=true", ashbyBaseURL, e.Board)

	var resp struct {
		Jobs []AshbyPosting `json:"jobs"`
	}
	if err := a.http.GetJSON(ctx, listingURL, &resp); err != nil {
		return nil, fmt.Errorf("ashby: fetch board %s: %w", e.Board, err)
	}
	if resp.Jobs == nil {
		return nil, kit.ErrListingAbsent("ashby", e.Board, "jobs")
	}

	page := a.movedCareersPage(ctx, e.Board, resp.Jobs)
	jobs := make([]kit.Job, 0, len(resp.Jobs))
	for _, j := range resp.Jobs {
		job := MapAshbyPosting(j)
		job.ExternalID = j.ID
		job.Company = e.Company
		if page != nil {
			job.URL = ashbyPostingOnPage(*page, j.ID)
		}
		jobs = append(jobs, job)
	}
	return jobs, nil
}

// movedCareersPage returns the employer's own careers page when the board's Ashby-hosted site
// is off and Ashby names the page its jobs moved to. The posting API keeps listing jobs after
// an employer turns the hosted site off, and their jobs.ashbyhq.com links then all answer 404,
// though the jobs are live on the employer's site. Anything else, including every
// inconclusive answer, returns nil and keeps the API's links: the jobs stay listed either way,
// so the check never fails the fetch.
func (a ashby) movedCareersPage(ctx context.Context, rawBoard string, postings []AshbyPosting) *url.URL {
	// The registered client does all three; recorded listing replays can be JSON-only.
	client, ok := a.http.(ashbyHTTP)
	if !ok {
		return nil
	}
	board, err := url.PathUnescape(rawBoard)
	if err != nil {
		board = rawBoard
	}
	if !ashbyHostedOnly(board, postings) {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, ashbyLinkCheckTimeout)
	defer cancel()
	// The page lookup is one small JSON answer, while the hosted root is 100-400 KB of HTML,
	// so the root is fetched only for a board that has somewhere else to send candidates.
	page := ashbyCustomJobsPage(ctx, client, board)
	if page == nil {
		return nil
	}
	_, err = client.GetHTML(ctx, "https://jobs.ashbyhq.com/"+url.PathEscape(board))
	var status *kit.StatusError
	if !errors.As(err, &status) || status.Code != http.StatusNotFound || status.Challenge {
		return nil
	}
	return page
}

// ashbyHostedOnly reports whether a nonempty listing links every job to this board's own pages on
// jobs.ashbyhq.com, the only links a hosted-site 404 makes dead.
func ashbyHostedOnly(board string, jobs []AshbyPosting) bool {
	for _, job := range jobs {
		u, err := url.Parse(job.JobURL)
		if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Host, "jobs.ashbyhq.com") {
			return false
		}
		segment, posting, ok := strings.Cut(strings.TrimPrefix(u.EscapedPath(), "/"), "/")
		if !ok || posting == "" || strings.Contains(posting, "/") {
			return false
		}
		slug, err := url.PathUnescape(segment)
		if err != nil || !strings.EqualFold(slug, board) {
			return false
		}
	}
	return len(jobs) > 0
}

// ashbyCustomJobsPage returns the careers page the organisation set in Ashby for listing its
// jobs on its own site, or nil when it set none, the lookup fails, or the value is not an
// absolute http(s) URL (it becomes a link on our site).
func ashbyCustomJobsPage(ctx context.Context, c kit.JSONPoster, board string) *url.URL {
	body := ashbyGQLRequest{
		OperationName: ashbyOrgOp,
		Variables:     map[string]any{"organizationHostedJobsPageName": board},
		Query:         ashbyOrgQuery,
	}
	var resp struct {
		Data struct {
			Organization *struct {
				CustomJobsPageURL string `json:"customJobsPageUrl"`
			} `json:"organization"`
		} `json:"data"`
	}
	if err := c.PostJSON(ctx, ashbyGQLURL+"?op="+ashbyOrgOp, body, &resp); err != nil || resp.Data.Organization == nil {
		return nil
	}
	u, err := url.Parse(strings.TrimSpace(resp.Data.Organization.CustomJobsPageURL))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil
	}
	return u
}

// ashbyPostingOnPage links one posting on the employer's careers page. Ashby's job-board embed
// opens the posting ashby_jid names; a careers page built without the embed ignores it. The
// page's own query is kept byte for byte: url.Values would drop a pair holding ";" and
// re-encode the rest. An ashby_jid already there goes, however it is spelled, since a reader
// takes the first one (internal/ingest/contribution's ashbyJobID does).
func ashbyPostingOnPage(page url.URL, id string) string {
	var pairs []string
	for pair := range strings.SplitSeq(page.RawQuery, "&") {
		key, _, _ := strings.Cut(pair, "=")
		if k, err := url.QueryUnescape(key); pair == "" || (err == nil && k == "ashby_jid") {
			continue
		}
		pairs = append(pairs, pair)
	}
	page.RawQuery = strings.Join(append(pairs, "ashby_jid="+url.QueryEscape(id)), "&")
	return page.String()
}

// AshbyPosting is one job from the Ashby public job-board API, exported so the
// link-following adapter (internal/ingest/linksource) decodes the same payload.
type AshbyPosting struct {
	ID              string `json:"id"`
	Title           string `json:"title"`
	Location        string `json:"location"`
	JobURL          string `json:"jobUrl"`
	PublishedAt     string `json:"publishedAt"`
	DescriptionHTML string `json:"descriptionHtml"`
	IsRemote        bool   `json:"isRemote"`
	WorkplaceType   string `json:"workplaceType"`
	EmploymentType  string `json:"employmentType"`
	Department      string `json:"department"`
	Team            string `json:"team"`
	Address         struct {
		PostalAddress struct {
			AddressCountry string `json:"addressCountry"`
		} `json:"postalAddress"`
	} `json:"address"`
	// Compensation is present only with includeCompensation=true on the request, and
	// only some employers configure it at all.
	Compensation *AshbyCompensation `json:"compensation"`
}

// AshbyCompensation is the compensation object includeCompensation=true unlocks.
type AshbyCompensation struct {
	CompensationTiers []AshbyCompensationTier `json:"compensationTiers"`
}

// AshbyCompensationTier groups the components of one pay tier (a posting can offer
// more than one, e.g. a level range) — each component is a distinct kind of pay.
type AshbyCompensationTier struct {
	Components []AshbyCompensationComponent `json:"components"`
}

// AshbyCompensationComponent is one line of a tier: CompensationType distinguishes a
// wage (Salary) from Bonus/Commission/EquityCashValue/EquityPercentage, none of which
// are a wage — only "Salary" is read.
type AshbyCompensationComponent struct {
	CompensationType string   `json:"compensationType"`
	Interval         string   `json:"interval"`
	CurrencyCode     string   `json:"currencyCode"`
	MinValue         *float64 `json:"minValue"`
	MaxValue         *float64 `json:"maxValue"`
}

// MapAshbyPosting maps an Ashby API posting into a Job, so the board adapter and the
// link-following adapter produce identical facets for the same posting. workplaceType —
// what the board renders as "Location Type" — decides the work mode; isRemote only says
// "not strictly onsite" (a hybrid posting sets it too), so it is the fallback for boards
// that omit workplaceType. Remote unions the resolved mode with the location heuristic,
// keeping the greenhouse convention that a "Remote" location alone marks a job remote.
// ExternalID and Company are left to the caller: the board adapter sets the raw id (the
// pipeline namespaces it by board) and the configured company; the link resolver
// namespaces the id itself and derives the company from the board slug (the per-board API
// carries no company name).
func MapAshbyPosting(j AshbyPosting) kit.Job {
	mode := kit.FirstNonEmpty(kit.WorkplaceTypeMode(j.WorkplaceType), kit.WorkModeFromRemote(j.IsRemote))
	job := kit.Job{
		URL:            j.JobURL,
		Title:          j.Title,
		Location:       j.Location,
		Description:    kit.SanitizeHTML(j.DescriptionHTML),
		Remote:         mode == "remote" || kit.IsRemote(j.Location),
		WorkMode:       mode,
		Countries:      kit.CountryFromCode(j.Address.PostalAddress.AddressCountry),
		PostedAt:       kit.ParseRFC3339(j.PublishedAt),
		EmploymentType: ashbyEmploymentType(j.EmploymentType),
		// team is the narrower label, nested under department on Ashby.
		Team: kit.FirstNonEmpty(strings.TrimSpace(j.Team), strings.TrimSpace(j.Department)),
	}
	if c, ok := ashbySalaryComponent(j.Compensation); ok {
		if period := ashbySalaryPeriod(c.Interval); period != "" {
			var min, max *int
			if c.MinValue != nil {
				min = kit.RoundSalaryPart(*c.MinValue)
			}
			if c.MaxValue != nil {
				max = kit.RoundSalaryPart(*c.MaxValue)
			}
			if min != nil || max != nil {
				job.SalaryMin, job.SalaryMax = min, max
				job.SalaryCurrency = c.CurrencyCode
				job.SalaryPeriod = period
			}
		}
	}
	return job
}

// ashbySalaryComponent finds the first Salary-typed compensation component, if any.
func ashbySalaryComponent(comp *AshbyCompensation) (AshbyCompensationComponent, bool) {
	if comp == nil {
		return AshbyCompensationComponent{}, false
	}
	for _, tier := range comp.CompensationTiers {
		for _, c := range tier.Components {
			if c.CompensationType == "Salary" {
				return c, true
			}
		}
	}
	return AshbyCompensationComponent{}, false
}

// ashbySalaryPeriod maps Ashby's compensation interval ("1 YEAR", "1 HOUR", "1 MONTH", "1 DAY";
// "NONE" for non-recurring equity/bonus components) onto freehire's salary_period vocabulary.
// Unrecognized maps to "" so the caller drops the whole component rather than mislabelling its
// period.
func ashbySalaryPeriod(interval string) string {
	switch interval {
	case "1 YEAR":
		return "year"
	case "1 MONTH":
		return "month"
	case "1 DAY":
		return "day"
	case "1 HOUR":
		return "hour"
	default:
		return ""
	}
}

// ashbyEmploymentType maps Ashby's employmentType enum onto the freehire vocabulary,
// returning "" for an unknown/absent value so the description parser decides.
func ashbyEmploymentType(t string) string {
	switch t {
	case "FullTime":
		return "full_time"
	case "PartTime":
		return "part_time"
	case "Contract", "Temporary":
		return "contract"
	case "Intern", "Internship":
		return "internship"
	default:
		return ""
	}
}
