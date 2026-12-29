package sources

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"golang.org/x/net/html"

	"github.com/strelov1/freehire/internal/dict/vocab"
	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

// curately adapts Curately (www.curately.ai), a recruiting platform whose customers run a
// career board on their own subdomain; the board is that label (agileoneqnity). The board's
// sitemap lists every open posting beside the board's own root, and each posting page renders a
// schema.org JobPosting and a work-mode badge. See providers/curately.md.
type curately struct {
	http sitemapBoardHTTP
}

const (
	curatelyMaxNewPerRun = 100
	curatelyWorkers      = 2
	// curatelyNoJobs is the home page's job tab on a board with no openings.
	curatelyNoJobs = "All jobs · 0"
)

var (
	curatelyBoard     = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
	curatelyJobPath   = regexp.MustCompile(`^/jobs/(\d+)-[^/]*/apply$`)
	curatelyWorkModes = map[string]string{"Remote": "remote", "Hybrid": "hybrid", "On-site": "onsite"}
)

// NewCurately builds the Curately adapter over the given HTTP client.
func NewCurately(c sitemapBoardHTTP) Source { return curately{http: c} }

func (curately) Provider() string { return "curately" }

// FullBoardListing: the sitemap is the board's whole inventory in one document.
func (curately) FullBoardListing() {}

// EmptyBoardListing: a board with no openings answers a sitemap naming only its root and a home
// page counting no jobs, and the adapter requires both (confirmEmpty).
func (curately) EmptyBoardListing() {}

type curatelyListing struct{ id, url string }

func (s curately) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	return s.FetchNew(ctx, e, func(string) bool { return false })
}

func (s curately) FetchNew(ctx context.Context, e CompanyEntry, seen func(externalID string) bool) ([]Job, error) {
	list, err := s.list(ctx, e.Board)
	if err != nil {
		return nil, err
	}
	return hydrateNew(ctx, hydration{
		Provider: "curately", Noun: "posting", Plural: "postings", Unit: "posting pages",
		MaxNewPerRun: curatelyMaxNewPerRun, Workers: curatelyWorkers, DeferIdentities: true,
	}, list, seen, DetailGate{}, nil,
		func(l curatelyListing) Job { return Job{ExternalID: l.id, URL: l.url, Company: e.Company} },
		func(l curatelyListing) any { return l.url },
		func(ctx context.Context, l curatelyListing) (Job, bool, error) { return s.detail(ctx, e, l) })
}

// list reads the board's postings off its sitemap. A listing read short would close the rest,
// so an address that is neither a posting nor the board's root fails the crawl.
func (s curately) list(ctx context.Context, board string) ([]curatelyListing, error) {
	if !curatelyBoard.MatchString(board) {
		return nil, fmt.Errorf("curately: board %q is not a subdomain label", board)
	}
	host := board + ".curately.ai"
	doc, err := getSitemap(ctx, s.http, "https://"+host+"/sitemap.xml")
	if isGone(err) {
		return nil, fmt.Errorf("curately: board %q: %w", board, ErrBoardGone)
	}
	if err != nil {
		return nil, fmt.Errorf("curately: board %s: sitemap: %w", board, err)
	}
	if doc.XMLName.Local != "urlset" {
		return nil, fmt.Errorf("curately: board %s: the sitemap answered <%s>", board, doc.XMLName.Local)
	}

	var list []curatelyListing
	var hasRoot bool
	listed := map[string]bool{}
	for _, u := range doc.URLs {
		loc, err := url.Parse(strings.TrimSpace(u.Loc))
		if err != nil || loc.Scheme != "https" || loc.Host != host {
			return nil, fmt.Errorf("curately: board %s: unknown address %q in the sitemap", board, u.Loc)
		}
		if loc.Path == "" || loc.Path == "/" {
			hasRoot = true
			continue
		}
		m := curatelyJobPath.FindStringSubmatch(loc.EscapedPath())
		if m == nil {
			return nil, fmt.Errorf("curately: board %s: unknown address %q in the sitemap", board, u.Loc)
		}
		if !listed[m[1]] {
			listed[m[1]] = true
			list = append(list, curatelyListing{id: m[1], url: loc.String()})
		}
	}
	if len(list) == 0 {
		if !hasRoot {
			return nil, fmt.Errorf("curately: board %s: the sitemap names nothing", board)
		}
		if err := s.confirmEmpty(ctx, "https://"+host+"/"); err != nil {
			return nil, fmt.Errorf("curately: board %s: the sitemap names no posting: %w", board, err)
		}
	}
	return list, nil
}

// confirmEmpty asks the board's home page, whose job tab counts the openings, to say there are
// none. A sitemap that lost its postings to a failed read looks the same as an emptied board.
func (s curately) confirmEmpty(ctx context.Context, home string) error {
	root, err := s.http.GetHTML(ctx, home)
	if err != nil {
		return fmt.Errorf("home page: %w", err)
	}
	var none bool
	walk(root, func(n *html.Node) bool {
		if !none && n.Type == html.ElementNode && n.Data == "button" {
			none = textContent(n) == curatelyNoJobs
		}
		return !none
	})
	if !none {
		return errors.New("the home page does not count zero jobs")
	}
	return nil
}

// detail reads one posting page. 404 and 410 are the platform saying the posting is gone.
// validThrough is not read: it lies in the past on postings that still take applications.
func (s curately) detail(ctx context.Context, e CompanyEntry, l curatelyListing) (Job, bool, error) {
	root, err := s.http.GetHTML(ctx, l.url)
	if isGone(err) {
		return Job{}, false, nil
	}
	if err != nil {
		return Job{}, false, err
	}
	var p curatelyPosting
	if !ldJobPosting(root, &p) || strings.TrimSpace(p.Title) == "" {
		return Job{}, false, errNoPosting
	}
	mode := curatelyWorkMode(root)
	if mode == "" && IsTelecommute(p.JobLocationType) {
		mode = "remote"
	}
	location, countries := schemaPlacesLocation(p.JobLocation)
	if countries == nil {
		countries = countriesFromCodes(p.ApplicantLocationRequirements.Names())
	}
	job := Job{
		ExternalID:     l.id,
		URL:            l.url,
		Title:          strings.TrimSpace(p.Title),
		Company:        cmp.Or(strings.TrimSpace(p.HiringOrganization.Name), e.Company),
		Location:       location,
		Countries:      countries,
		Description:    sanitizeHTML(p.Description),
		WorkMode:       mode,
		Remote:         mode == "remote",
		EmploymentType: curatelyEmploymentType(p.EmploymentType),
		PostedAt:       parseRFC3339(p.DatePosted),
	}
	if salary := p.BaseSalary; salary != nil {
		if currency := strings.ToUpper(strings.TrimSpace(salary.Currency)); vocab.IsCurrencyCode(currency) {
			salary.apply(&job, currency)
		}
	}
	return job, true, nil
}

// curatelyPosting is the subset of the posting page's JobPosting the adapter maps.
type curatelyPosting struct {
	Title                         string                `json:"title"`
	Description                   string                `json:"description"`
	DatePosted                    string                `json:"datePosted"`
	EmploymentType                json.RawMessage       `json:"employmentType"`
	JobLocationType               string                `json:"jobLocationType"`
	JobLocation                   schemaPlaces          `json:"jobLocation"`
	ApplicantLocationRequirements schemaNamedAreas      `json:"applicantLocationRequirements"`
	BaseSalary                    *schemaMonetaryAmount `json:"baseSalary"`
	HiringOrganization            struct {
		Name string `json:"name"`
	} `json:"hiringOrganization"`
}

// curatelyEmploymentType puts the engagement before the hours: these are contingent
// assignments, many of which state FULL_TIME beside CONTRACTOR.
func curatelyEmploymentType(raw json.RawMessage) string {
	types, err := oneOrMany[string](raw)
	if err == nil && slices.ContainsFunc(types, func(t string) bool { return schemaEmploymentType(t) == "contract" }) {
		return "contract"
	}
	return schemaEmploymentRaw(raw)
}

// curatelyWorkMode reads the page's work-mode badge, the only place a hybrid or an on-site
// posting says so.
func curatelyWorkMode(root *html.Node) string {
	var mode string
	walk(root, func(n *html.Node) bool {
		if mode == "" && n.Type == html.ElementNode && n.Data == "div" && HasClass(n, "rounded-full") {
			mode = curatelyWorkModes[strings.TrimSpace(textContent(n))]
		}
		return mode == ""
	})
	return mode
}
