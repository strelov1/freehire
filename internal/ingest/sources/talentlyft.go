package sources

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/strelov1/freehire/internal/platform/regexp"
	"golang.org/x/net/html"
)

// talentlyft adapts TalentLyft career sites. The board is the tenant subdomain (e.g.
// "inetec"), forming the host "<board>.talentlyft.com". The tenant's sitemap.xml enumerates
// every /jobs/<slug>-<code> posting, and each posting page server-renders a schema.org
// JobPosting ld+json — the dataart/SuccessFactors shape (sitemap to enumerate, per-posting
// detail fetch for the posting) over the shared ld+json helper. A subdomain TalentLyft does not
// serve answers its sitemap with 404: ErrBoardGone.
type talentlyft struct {
	http sitemapBoardHTTP
}

// NewTalentLyft builds the TalentLyft adapter over the given HTTP client.
func NewTalentLyft(c sitemapBoardHTTP) Source { return talentlyft{http: c} }

func (talentlyft) Provider() string { return "talentlyft" }

func (s talentlyft) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	sitemapURL := fmt.Sprintf("https://%s.talentlyft.com/sitemap.xml", e.Board)
	// Keep only posting URLs (the listing root and section pages carry no job code).
	urls, err := sitemapJobLocs(ctx, s.http, sitemapURL, talentlyftJobID)
	if err != nil {
		var se *StatusError
		if errors.As(err, &se) && se.Code == http.StatusNotFound {
			return nil, fmt.Errorf("talentlyft: sitemap %s answered 404: %w", e.Board, ErrBoardGone)
		}
		return nil, fmt.Errorf("talentlyft: sitemap %s: %w", e.Board, err)
	}

	return fetchDetails(urls, defaultDetailWorkers, func(u string) (Job, bool) {
		return s.detail(ctx, e, u)
	}), nil
}

// detail fetches one posting page and maps its JobPosting ld+json to a Job, returning ok=false
// when the URL has no code, the fetch fails, or the page carries no JobPosting, so the caller
// skips just that posting.
func (s talentlyft) detail(ctx context.Context, e CompanyEntry, jobURL string) (Job, bool) {
	id := talentlyftJobID(jobURL)
	if id == "" {
		return Job{}, false
	}
	root, err := s.http.GetHTML(ctx, jobURL)
	if err != nil {
		return Job{}, false
	}
	var p talentlyftPosting
	if !ldJobPosting(root, &p) {
		return Job{}, false
	}
	// The ld+json carries its text HTML-escaped as numeric references ("Skladi&#x161;tar
	// (m/&#x17E;)"), the description's way too. Stored raw, a title shows the entities and no title
	// dictionary can read it.
	location := joinNonEmpty(
		html.UnescapeString(p.JobLocation.Address.AddressLocality),
		html.UnescapeString(p.JobLocation.Address.AddressCountry),
	)
	return Job{
		ExternalID:     id,
		URL:            jobURL,
		Title:          html.UnescapeString(p.Title),
		Company:        e.Company,
		Location:       location,
		Description:    sanitizeHTML(html.UnescapeString(p.Description)),
		Remote:         isRemote(location),
		EmploymentType: schemaEmploymentType(p.EmploymentType),
		PostedAt:       parseDate(p.DatePosted),
	}, true
}

// talentlyftJobIDPattern captures the trailing code from a /jobs/<slug>-<code> URL (the
// human slug carries the TalentLyft posting code as its final hyphen segment). The greedy
// prefix backtracks to the LAST hyphen, so a multi-word slug still yields just the code.
var talentlyftJobIDPattern = regexp.MustCompile(`/jobs/.+-([A-Za-z0-9]{3,})$`)

// talentlyftJobID extracts the native posting code from a detail URL, or "" for the listing
// root and section pages that carry no code.
func talentlyftJobID(loc string) string {
	return firstSubmatch(talentlyftJobIDPattern, trimURLSuffix(loc))
}

// talentlyftPosting is the schema.org JobPosting decoded from a TalentLyft posting page's
// ld+json. jobLocation is a single Place.
type talentlyftPosting struct {
	Title          string `json:"title"`
	Description    string `json:"description"`
	DatePosted     string `json:"datePosted"`
	EmploymentType string `json:"employmentType"`
	JobLocation    struct {
		Address struct {
			AddressLocality string `json:"addressLocality"`
			AddressCountry  string `json:"addressCountry"`
		} `json:"address"`
	} `json:"jobLocation"`
}
