package aggregators

import (
	"context"
	"fmt"
	"html"
	"net/url"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/ingest/sources/kit"
	"github.com/strelov1/freehire/internal/platform/json"
)

// wantapply reads WantApply's partner job feed (https://docs.wantapply.com), which covers both of
// its sites, wantapply.com and wantapply.cy. KEYED: registered only when WANTAPPLY_API_KEY is set
// (see All). The feed's terms, and what freehire does about each, are in providers/wantapply.md.
type wantapply struct {
	http kit.HeaderJSONGetter
	key  string
}

const (
	wantapplyFeedURL       = "https://api.wantapply.com/api/v1/integrations/jobs"
	wantapplySchemaVersion = 1
	// wantapplyRefreshTimeout bounds one refresh, and with it how late a failed run's close can be
	// (see wantapplyMaxUnseen).
	wantapplyRefreshTimeout = 5 * time.Minute
	// wantapplySweepGrace closes a posting on the first complete refresh that lacks it: shorter
	// than the gap between two refreshes (at least 15 minutes), longer than one refresh's writes.
	wantapplySweepGrace = 10 * time.Minute
	// wantapplyMaxUnseen takes every posting down when the feed stops refreshing. The feed allows
	// an hour, but the close runs only after a crawl, so a posting can stay up for this window plus
	// one 20-minute cadence plus one refresh timeout: 55 minutes.
	wantapplyMaxUnseen = 30 * time.Minute
)

// NewWantapply builds the WantApply partner feed adapter over the given HTTP client and API key.
func NewWantapply(c kit.HeaderJSONGetter, key string) kit.Source {
	return wantapply{http: c, key: key}
}

func (wantapply) Provider() string { return "wantapply" }
func (wantapply) Boardless()       {}
func (wantapply) Aggregator()      {}

// FullCatalog holds because Fetch returns every page or an error, never a partial feed.
func (wantapply) FullCatalog() {}

func (wantapply) SweepGrace() time.Duration { return wantapplySweepGrace }
func (wantapply) MaxUnseen() time.Duration  { return wantapplyMaxUnseen }

type wantapplyPage struct {
	SchemaVersion int            `json:"schemaVersion"`
	Data          []wantapplyJob `json:"data"`
	// NextCursor is raw to tell a missing field (nil), which proves nothing, from the null that
	// ends the feed.
	NextCursor json.RawMessage `json:"nextCursor"`
}

type wantapplyJob struct {
	ID      string  `json:"id"`
	Title   string  `json:"title"`
	Summary *string `json:"summary"`
	Company struct {
		Name string `json:"name"`
	} `json:"company"`
	Locations []struct {
		ISO3 string `json:"iso3"`
		Name string `json:"name"`
	} `json:"locations"`
	Regions []struct {
		Name string `json:"name"`
	} `json:"regions"`
	EmploymentTypes []string `json:"employmentTypes"`
	WorkplaceTypes  []string `json:"workplaceTypes"`
	Remote          bool     `json:"remote"`
	Salary          string   `json:"salary"`
	SalaryCurrency  string   `json:"salaryCurrency"`
	SalaryMin       *float64 `json:"salaryMin"`
	SalaryMax       *float64 `json:"salaryMax"`
	SalaryUnit      string   `json:"salaryUnit"`
	PublishedAt     string   `json:"publishedAt"`
	WantapplyURL    string   `json:"wantapplyUrl"`
}

// Fetch walks the feed from its first page to the null cursor. Ids must rise across the whole walk
// and each cursor must be the id its page ended on, which also bounds the walk.
func (s wantapply) Fetch(ctx context.Context, _ kit.CompanyEntry) ([]kit.Job, error) {
	ctx, cancel := context.WithTimeout(ctx, wantapplyRefreshTimeout)
	defer cancel()
	headers := map[string]string{"x-api-key": s.key}
	var jobs []kit.Job
	seen := make(map[string]bool)
	last, endpoint := "", wantapplyFeedURL
	for page := 1; ; page++ {
		var p wantapplyPage
		if err := s.http.GetJSONWithHeaders(ctx, endpoint, headers, &p); err != nil {
			return nil, fmt.Errorf("wantapply: page %d: %w", page, err)
		}
		if p.SchemaVersion != wantapplySchemaVersion || p.Data == nil {
			return nil, fmt.Errorf("wantapply: page %d: not a version %d job page (schemaVersion %d)", page, wantapplySchemaVersion, p.SchemaVersion)
		}
		for _, posting := range p.Data {
			id := strings.ToLower(posting.ID)
			if id <= last {
				return nil, fmt.Errorf("wantapply: page %d: job id %q does not follow %q", page, id, last)
			}
			last = id
			j, ok := posting.toJob()
			if !ok {
				return nil, fmt.Errorf("wantapply: page %d: unusable job %q", page, id)
			}
			if seen[j.ExternalID] {
				return nil, fmt.Errorf("wantapply: page %d: repeated posting %q", page, j.ExternalID)
			}
			seen[j.ExternalID] = true
			jobs = append(jobs, j)
		}
		if string(p.NextCursor) == "null" {
			return jobs, nil
		}
		var cursor string
		if err := json.Unmarshal(p.NextCursor, &cursor); err != nil {
			return nil, fmt.Errorf("wantapply: page %d: no readable nextCursor: %w", page, err)
		}
		if len(p.Data) == 0 || strings.ToLower(cursor) != last {
			return nil, fmt.Errorf("wantapply: page %d: cursor %q is not the page's last job", page, cursor)
		}
		endpoint = wantapplyFeedURL + "?" + url.Values{"cursor": {cursor}}.Encode()
	}
}

// toJob keys the posting on its page slug, not the feed's id: the slug is the identity the postings
// crawled from the site before the feed were stored under.
func (p wantapplyJob) toJob() (kit.Job, bool) {
	u, err := url.Parse(p.WantapplyURL)
	if err != nil || u.Scheme != "https" || u.Host != "wantapply.com" {
		return kit.Job{}, false
	}
	slug := strings.Trim(u.Path, "/")
	title, company := strings.TrimSpace(p.Title), strings.TrimSpace(p.Company.Name)
	if slug == "" || strings.Contains(slug, "/") || title == "" || company == "" {
		return kit.Job{}, false
	}
	j := kit.Job{
		ExternalID:     slug,
		URL:            p.WantapplyURL,
		Title:          title,
		Company:        company,
		Description:    p.description(),
		PostedAt:       kit.ParseRFC3339(p.PublishedAt),
		Remote:         p.Remote,
		EmploymentType: p.employmentType(),
	}
	var codes, places []string
	for _, l := range p.Locations {
		codes = append(codes, l.ISO3)
		places = append(places, l.Name)
	}
	for _, r := range p.Regions {
		places = append(places, r.Name)
	}
	j.Countries = kit.CountriesFromCodes(codes)
	j.Location = kit.DistinctJoin(places, "; ", func(s string) string { return s })
	for _, t := range p.WorkplaceTypes {
		mode := kit.WorkplaceTypeMode(t)
		if mode == "remote" {
			j.Remote = true
		} else if j.WorkMode == "" {
			j.WorkMode = mode
		}
	}
	if j.Remote {
		j.WorkMode = "remote"
	}
	if period := strings.ToLower(p.SalaryUnit); kit.IsSalaryPeriod(period) && p.SalaryCurrency != "" {
		if p.SalaryMin != nil {
			j.SalaryMin = kit.RoundSalaryPart(*p.SalaryMin)
		}
		if p.SalaryMax != nil {
			j.SalaryMax = kit.RoundSalaryPart(*p.SalaryMax)
		}
		if j.SalaryMin != nil || j.SalaryMax != nil {
			j.SalaryCurrency, j.SalaryPeriod = strings.ToUpper(p.SalaryCurrency), period
		}
	}
	return j, true
}

// description is the feed's plain-text summary and salary line, escaped. It is never empty: the
// pipeline answers an empty body with the stored one, which would keep a full description the feed's
// terms no longer allow, and search hides a posting without a body.
func (p wantapplyJob) description() string {
	summary := ""
	if p.Summary != nil {
		summary = strings.TrimSpace(*p.Summary)
	}
	if summary == "" {
		summary = "Read the full description on WantApply."
	}
	body := "<p>" + html.EscapeString(summary) + "</p>"
	if salary := strings.TrimSpace(p.Salary); salary != "" {
		body += "<p>Salary: " + html.EscapeString(salary) + "</p>"
	}
	return body
}

// employmentType maps the first type freehire knows; the feed may add others.
func (p wantapplyJob) employmentType() string {
	for _, t := range p.EmploymentTypes {
		switch t {
		case "fulltime":
			return "full_time"
		case "parttime":
			return "part_time"
		case "contract", "freelance":
			return "contract"
		case "internship":
			return "internship"
		}
	}
	return ""
}
