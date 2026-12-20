package aggregators

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	xhtml "golang.org/x/net/html"
	"golang.org/x/time/rate"

	"github.com/strelov1/freehire/internal/dict/skilltag"
	"github.com/strelov1/freehire/internal/ingest/sources/kit"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

// teamlyzer adapts pt.teamlyzer.com/companies/jobs, Teamlyzer's Portuguese IT job board.
// Boardless (one public catalogue, no per-tenant board) and multi-company, so its company
// comes from each posting. The listing is paged through /companies/jobs?page=N (43 cards per
// page, three promoted cards repeated on every page); each posting page carries a schema.org
// JobPosting with the full body. Only postings the catalogue lacks are hydrated; the rest are
// refreshed by identity. See providers/teamlyzer.md.
type teamlyzer struct {
	http    kit.HTMLGetter
	limiter *rate.Limiter
}

const (
	teamlyzerBase      = "https://pt.teamlyzer.com"
	teamlyzerListURL   = teamlyzerBase + "/companies/jobs?page=%d"
	teamlyzerMaxPages  = 200
	teamlyzerMaxNew    = 400
	teamlyzerWorkers   = 4
	teamlyzerMarginMin = 5 * time.Minute
	// One request a second: an unpaced walk of the 33 listing pages plus detail fan-out
	// drew a connection refusal from the site on 2026-12-20. No robots Crawl-delay is stated;
	// this is the courtesy ceiling until a live crawl measures a safe rate.
	teamlyzerRequestInterval = time.Second
)

var teamlyzerHydration = kit.Hydration{
	Provider:        "teamlyzer",
	Noun:            "posting",
	Plural:          "postings",
	Unit:            "posting pages",
	MaxNewPerRun:    teamlyzerMaxNew,
	Workers:         teamlyzerWorkers,
	Deadline:        teamlyzerMarginMin,
	DeferIdentities: true,
}

// NewTeamlyzer builds the Teamlyzer adapter over the given HTML client, paced to one request
// a second across the listing and detail paths.
func NewTeamlyzer(c kit.HTMLGetter) kit.Source {
	return teamlyzer{http: c, limiter: rate.NewLimiter(rate.Every(teamlyzerRequestInterval), 1)}
}

func (s teamlyzer) wait(ctx context.Context) error {
	if s.limiter == nil {
		return nil
	}
	return s.limiter.Wait(ctx)
}

func (teamlyzer) Provider() string { return "teamlyzer" }

// One site-wide catalogue, no per-tenant board id.
func (teamlyzer) Boardless() {}

// Every posting names its own employer.
func (teamlyzer) Aggregator() {}

// FullCatalog: every run walks the listing to its last page (deduplicating the promoted cards);
// a page request failing, the first page naming no posting, or the page cap reached before the
// end fails the run. The hydrating walk also yields a Deferred identity for every listed posting
// it left for a later run, so a stored posting outside those deferred identities that the run
// did not see is genuinely gone, even when its employer has left the catalogue. See the
// fullCatalog interface (sources/markers.go) for the bar.
func (teamlyzer) FullCatalog() {}

// teamlyzerPostingPath matches a posting URL, /companies/<company-slug>/job/<slug>-<id>.
var teamlyzerPostingPath = regexp.MustCompile(`^/companies/[^/]+/job/[^/]+-([0-9]+)$`)

type teamlyzerPosting struct {
	ID       string
	URL      string
	Title    string
	Company  string
	Location string
}

func (p teamlyzerPosting) baseJob() kit.Job {
	return kit.Job{
		ExternalID: p.ID,
		URL:        p.URL,
		Title:      p.Title,
		Company:    p.Company,
		Location:   p.Location,
	}
}

// Fetch is the list-only fallback HydratingSource specifies: everything is unseen and mapped
// from the cards, without descriptions.
func (s teamlyzer) Fetch(ctx context.Context, _ kit.CompanyEntry) ([]kit.Job, error) {
	postings, err := s.list(ctx)
	if err != nil {
		return nil, err
	}
	jobs := make([]kit.Job, 0, len(postings))
	for _, p := range postings {
		if p.Company == "" {
			continue
		}
		jobs = append(jobs, p.baseJob())
	}
	return jobs, nil
}

// FetchNew lists the whole catalogue and hydrates unseen posting pages within a per-run bound.
func (s teamlyzer) FetchNew(ctx context.Context, _ kit.CompanyEntry, seen func(externalID string) bool) ([]kit.Job, error) {
	postings, err := s.list(ctx)
	if err != nil {
		return nil, err
	}
	return kit.HydrateNew(ctx, teamlyzerHydration, postings, seen, kit.DetailGate{},
		nil,
		teamlyzerPosting.baseJob,
		func(p teamlyzerPosting) any { return p.ID },
		s.detail,
	)
}

// list walks the public listing pages, deduplicating ids. It stops at the first page that adds
// no new posting (the promoted cards make the trailing pages repeat ids); any page request
// failing fails the listing, and a cap reached without reaching the end is an error rather than
// a silently truncated catalogue.
func (s teamlyzer) list(ctx context.Context) ([]teamlyzerPosting, error) {
	seen := map[string]bool{}
	var out []teamlyzerPosting
	for page := 1; page <= teamlyzerMaxPages; page++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := s.wait(ctx); err != nil {
			return nil, err
		}
		root, err := s.http.GetHTML(ctx, fmt.Sprintf(teamlyzerListURL, page))
		if err != nil {
			return nil, fmt.Errorf("teamlyzer: listing page %d: %w", page, err)
		}
		added := 0
		for _, p := range parseTeamlyzerList(root) {
			if p.ID == "" || seen[p.ID] {
				continue
			}
			seen[p.ID] = true
			out = append(out, p)
			added++
		}
		if page == 1 && len(out) == 0 {
			return nil, fmt.Errorf("teamlyzer: listing page carries no postings")
		}
		if added == 0 {
			return out, nil
		}
	}
	return nil, fmt.Errorf("teamlyzer: listing did not end within %d pages", teamlyzerMaxPages)
}

func parseTeamlyzerList(root *xhtml.Node) []teamlyzerPosting {
	var out []teamlyzerPosting
	walkNode(root, func(n *xhtml.Node) bool {
		if n.Type != xhtml.ElementNode || n.Data != "a" || !nodeClass(n, "jobcard__title-link") {
			return true
		}
		href := nodeAttr(n, "href")
		u, err := url.Parse(href)
		if err != nil || (u.Host != "" && u.Host != "pt.teamlyzer.com") {
			return true
		}
		m := teamlyzerPostingPath.FindStringSubmatch(u.Path)
		if m == nil {
			return true
		}
		p := teamlyzerPosting{
			ID:    m[1],
			URL:   teamlyzerBase + u.Path,
			Title: strings.TrimSpace(nodeText(n)),
		}
		if card := enclosingClass(n, "jobcard"); card != nil {
			if c := findClassNode(card, "jobcard__company"); c != nil {
				p.Company = strings.TrimSpace(nodeText(c))
			}
			if l := findClassNode(card, "jobcard__location"); l != nil {
				p.Location = strings.TrimSpace(nodeText(l))
			}
		}
		if p.Title != "" {
			out = append(out, p)
		}
		return true
	})
	return out
}

func enclosingClass(n *xhtml.Node, class string) *xhtml.Node {
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Type == xhtml.ElementNode && nodeClass(p, class) {
			return p
		}
	}
	return nil
}

// detail reads one posting page and maps its schema.org JobPosting.
func (s teamlyzer) detail(ctx context.Context, p teamlyzerPosting) (kit.Job, bool, error) {
	if err := s.wait(ctx); err != nil {
		return kit.Job{}, false, err
	}
	root, err := s.http.GetHTML(ctx, p.URL)
	if err != nil {
		if kit.IsGone(err) {
			return kit.Job{}, false, nil
		}
		return kit.Job{}, false, err
	}
	var ld ldPosting
	if !ldJobPosting(root, &ld) {
		return kit.Job{}, false, fmt.Errorf("teamlyzer: posting %s carries no JobPosting", p.ID)
	}
	title := strings.TrimSpace(ld.Title)
	company := strings.TrimSpace(ld.HiringOrganization.Name)
	if title == "" || company == "" {
		return kit.Job{}, false, fmt.Errorf("teamlyzer: posting %s lacks a title or employer", p.ID)
	}
	remote := ldRemote(ld.JobLocationType)
	location, countries := ldLocation(ld.JobLocation, ld.ApplicantLocationRequirements, remote)
	jobURL := strings.TrimSpace(ld.URL)
	if jobURL == "" {
		jobURL = p.URL
	}
	job := kit.Job{
		ExternalID:          p.ID,
		URL:                 jobURL,
		Title:               title,
		Company:             company,
		Location:            location,
		Countries:           countries,
		Description:         ldDescription(ld.Description),
		Remote:              remote,
		WorkMode:            kit.WorkModeFromRemote(remote),
		EmploymentType:      ldEmploymentType(ld.EmploymentType),
		PostedAt:            ldPostedAt(ld.DatePosted),
		ApplicationDeadline: ldDeadline(ld.ValidThrough),
	}
	if len(ld.Skills) > 0 {
		job.Skills = skilltag.Canonicalize(ld.Skills)
	}
	applyLDSalary(&job, ld.BaseSalary)
	return job, true, nil
}
