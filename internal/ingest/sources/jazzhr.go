package sources

import (
	"context"
	"fmt"
	"net/url"

	"github.com/strelov1/freehire/internal/platform/regexp"
	"golang.org/x/net/html"
)

// jazzhr adapts JazzHR career sites. The board is the JazzHR slug (e.g. "proautomated"),
// forming the host "{board}.applytojob.com". The /apply listing HTML enumerates the
// postings; job pages carry schema.org JobPosting JSON-LD or the platform's own
// server-rendered DOM, so bodies come from per-job detail fetches (bounded-concurrency), like
// the other HTML detail adapters (teamtailor, radancy).
type jazzhr struct {
	http HTMLGetter
}

// NewJazzHR builds the JazzHR adapter over the given HTTP client.
func NewJazzHR(c HTMLGetter) Source { return jazzhr{http: c} }

func (jazzhr) Provider() string { return "jazzhr" }

// fullBoardListing: the /apply listing is a single page linking every open posting (no
// pagination). See the fullBoardListing interface for the bar.
func (jazzhr) FullBoardListing() {}

func (s jazzhr) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	host := fmt.Sprintf("%s.applytojob.com", e.Board)
	base, err := url.Parse(fmt.Sprintf("https://%s/", host))
	if err != nil {
		return nil, fmt.Errorf("jazzhr: board %q: %w", e.Board, err)
	}

	// The /apply listing is a single page that links every open posting (no pagination).
	root, err := s.http.GetHTML(ctx, fmt.Sprintf("https://%s/apply", host))
	if err != nil {
		return nil, fmt.Errorf("jazzhr: listing %s: %w", e.Board, err)
	}

	// Each job's posting comes from its own page fetch, fanned out under a bounded pool.
	return fetchDetails(jazzhrJobLinks(base, root), defaultDetailWorkers, func(u string) (Job, bool) {
		return s.detail(ctx, e, u)
	}), nil
}

// detail fetches one job page and maps its JobPosting ld+json to a Job. A page the platform
// reports gone is dropped (ok=false); a page this crawl merely could not read comes back as an
// unreadableDetail marker, since the detail request is this adapter's only source for the
// posting and a dropped one is indistinguishable from a posting taken down.
func (s jazzhr) detail(ctx context.Context, e CompanyEntry, jobURL string) (Job, bool) {
	id := jazzhrJobID(jobURL)
	if id == "" {
		return Job{}, false // no native id → would collide on the dedup key; skip it
	}
	root, err := s.http.GetHTML(ctx, jobURL)
	if err != nil {
		if detailUnreadable(err) {
			return unreadableDetail(id, jobURL, e.Company), true
		}
		return Job{}, false
	}
	var p jazzhrPosting
	var location string
	if ldJobPosting(root, &p) {
		location = p.JobLocation.Address.Location()
		p.Description = sanitizeHTML(html.UnescapeString(p.Description))
	} else {
		title, place, description, ok := jazzhrDOMPosting(root, id)
		if !ok {
			return unreadableDetail(id, jobURL, e.Company), true
		}
		p.Title, p.Description, location = title, description, place
	}

	return Job{
		ExternalID:  id,
		URL:         jobURL,
		Title:       p.Title,
		Company:     firstNonEmpty(p.HiringOrganization.Name, e.Company),
		Location:    location,
		Description: p.Description,
		// JazzHR exposes no structured remote flag, so isRemote(location) is the only
		// signal (never the title, which false-positives on "Remote …" role names).
		Remote:   isRemote(location),
		PostedAt: parseDate(p.DatePosted),
	}, true
}

// jazzhrPosting is the schema.org JobPosting decoded from a JazzHR job page's
// application/ld+json block. jobLocation is a single Place (not an array, unlike iCIMS).
type jazzhrPosting struct {
	Title              string      `json:"title"`
	Description        string      `json:"description"`
	DatePosted         string      `json:"datePosted"`
	JobLocation        schemaPlace `json:"jobLocation"`
	HiringOrganization struct {
		Name string `json:"name"`
	} `json:"hiringOrganization"`
}

// jazzhrJobIDPattern captures the JazzHR posting token from an /apply/<token>/ URL (the
// stable public permalink id, e.g. ".../apply/bhCE7nHkv6/Some-Role" → "bhCE7nHkv6").
var jazzhrJobIDPattern = regexp.MustCompile(`/apply/([A-Za-z0-9]+)/`)

// jazzhrJobID extracts the native posting token from a job page URL.
func jazzhrJobID(u string) string {
	return firstSubmatch(jazzhrJobIDPattern, u)
}

// jazzhrJobLinks returns the absolute hrefs of all anchors linking an /apply/<token>/ job
// page, resolved against base, de-duplicated in first-seen order. A link is a job exactly
// when it carries a parseable token, so enumeration keys off the public permalink shape
// rather than CSS classes.
func jazzhrJobLinks(base *url.URL, root *html.Node) []string {
	return jobLinks(base, root, func(href string) bool { return jazzhrJobID(href) != "" })
}
