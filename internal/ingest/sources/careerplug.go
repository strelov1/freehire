package sources

import (
	"context"
	"fmt"
	"net/url"
	"slices"

	"github.com/strelov1/freehire/internal/platform/regexp"
	"golang.org/x/net/html"
)

// careerplug adapts CareerPlug career sites (<board>.careerplug.com): a server-rendered ATS
// whose /jobs listing paginates with ?page=N and links each posting as /jobs/<id>, and whose
// job pages carry a schema.org JobPosting ld+json. The board is the account subdomain. Like
// the other ld+json detail adapters it fetches a new posting's page for the description; the
// employer comes per-posting from the JSON-LD (CareerPlug accounts are often franchises whose
// postings name the individual location), falling back to the configured company. It exposes
// no jobLocationType, so the remote flag falls back to the location text.
type careerplug struct {
	http HTMLGetter
}

// NewCareerPlug builds the CareerPlug adapter over the given HTTP client.
func NewCareerPlug(c HTMLGetter) Source { return careerplug{http: c} }

func (careerplug) Provider() string { return "careerplug" }

// fullBoardListing: Fetch's crawlAllPagedLinks fails the whole crawl on a mid-listing error or
// a cap-truncated walk. See the fullBoardListing interface for the bar.
func (careerplug) FullBoardListing() {}

// careerplugMaxPages bounds listing pagination so a board that clamps ?page=N to its last
// page (serving the same links forever) cannot loop; the no-new-links check ends it sooner.
const careerplugMaxPages = 100

func (s careerplug) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	return s.FetchNew(ctx, e, func(string) bool { return false })
}

// FetchNew uses the complete listing to refresh known posting IDs and reads details for the
// postings the caller still needs. The detail still owns the franchise name on a full write.
func (s careerplug) FetchNew(ctx context.Context, e CompanyEntry, seen func(string) bool) ([]Job, error) {
	host := fmt.Sprintf("%s.careerplug.com", e.Board)
	// base carries scheme+host so the listing's relative /jobs/<id> hrefs resolve to
	// fetchable URLs; parsed once rather than per page.
	base, err := url.Parse(fmt.Sprintf("https://%s/", host))
	if err != nil {
		return nil, fmt.Errorf("careerplug: board %q: %w", e.Board, err)
	}

	// Page through the listing until a page adds no new links (an empty page, or a board that
	// clamps ?page=N past its last page — de-dup turns the repeat into zero new). Uses
	// crawlAllPagedLinks, not crawlPagedLinks: a mid-listing failure or a cap-truncated walk
	// must fail the whole Fetch rather than return a partial listing as a success, which is
	// what earns careerplug the fullBoardListing marker.
	urls, err := crawlAllPagedLinks(ctx, s.http, careerplugMaxPages,
		func(page int) string {
			if page > 1 {
				return fmt.Sprintf("https://%s/jobs?page=%d", host, page)
			}
			return fmt.Sprintf("https://%s/jobs", host)
		},
		func(root *html.Node) []string { return careerplugJobLinks(base, root) })
	if err != nil {
		return nil, fmt.Errorf("careerplug: listing %s: %w", e.Board, err)
	}

	return fetchDetails(urls, defaultDetailWorkers, func(u string) (Job, bool) {
		id := careerplugJobID(u)
		if id == "" {
			return Job{}, false
		}
		if seen(id) {
			return Job{ExternalID: id, URL: u, Company: e.Company, SeenRefresh: true}, true
		}
		return s.detail(ctx, e, u, id)
	}), nil
}

// detail fetches one job page and maps its JobPosting ld+json to a Job. A page the platform
// reports gone is dropped (ok=false); a page this crawl merely could not read comes back as an
// unreadableDetail marker, since the detail request is this adapter's only source for the
// posting and a dropped one is indistinguishable from a posting taken down.
func (s careerplug) detail(ctx context.Context, e CompanyEntry, jobURL, id string) (Job, bool) {
	root, err := s.http.GetHTML(ctx, jobURL)
	if err != nil {
		if detailUnreadable(err) {
			return unreadableDetail(id, jobURL, e.Company), true
		}
		return Job{}, false
	}
	var p careerplugPosting
	if !ldJobPosting(root, &p) {
		return unreadableDetail(id, jobURL, e.Company), true
	}

	location := p.location()
	return Job{
		ExternalID:  id,
		URL:         jobURL,
		Title:       p.Title,
		Company:     firstNonEmpty(p.HiringOrganization.Name, e.Company),
		Location:    location,
		Description: sanitizeHTML(html.UnescapeString(p.Description)),
		// No jobLocationType is emitted, so the location text is the only remote signal
		// (never the title, which false-positives on "Remote …" role names).
		Remote:   isRemote(location),
		PostedAt: parseRFC3339(p.DatePosted),
	}, true
}

// careerplugJobIDPattern captures the numeric posting id from a /jobs/<id> URL. The digit
// requirement keeps the bare /jobs listing and its ?page=N variants from being mistaken for
// a job.
var careerplugJobIDPattern = regexp.MustCompile(`/jobs/(\d+)`)

// careerplugJobID extracts the native posting id from a job URL, or "" when absent.
func careerplugJobID(u string) string {
	return firstSubmatch(careerplugJobIDPattern, u)
}

// careerplugJobLinks returns the posting page https://<host>/jobs/<id> of every job anchor, once
// per id. The href itself is not the posting's address: GET /jobs of an account with one opening
// redirects into its application form, whose anchors are the form's other-language variants
// (?loc=es, with a translated title) and its app.careerplug.com twin.
func careerplugJobLinks(base *url.URL, root *html.Node) []string {
	var out []string
	for _, href := range jobLinks(base, root, func(href string) bool { return careerplugJobID(href) != "" }) {
		page := base.JoinPath("jobs", careerplugJobID(href)).String()
		if !slices.Contains(out, page) {
			out = append(out, page)
		}
	}
	return out
}

// careerplugPosting is the schema.org JobPosting decoded from a CareerPlug job page's
// ld+json. jobLocation is a single Place (not an array).
type careerplugPosting struct {
	Title              string `json:"title"`
	Description        string `json:"description"`
	DatePosted         string `json:"datePosted"`
	HiringOrganization struct {
		Name string `json:"name"`
	} `json:"hiringOrganization"`
	JobLocation schemaPlace `json:"jobLocation"`
}

// location builds the display location from the posting's address (city, region, country).
func (p careerplugPosting) location() string {
	return p.JobLocation.Address.Location()
}
