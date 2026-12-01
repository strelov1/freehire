package sources

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/strelov1/freehire/internal/platform/json"
	"golang.org/x/net/html"
)

// habrCareer adapts Habr Career (career.habr.com), a Russian-language IT job board. Its public,
// keyless listing API (/api/frontend/vacancies) returns a paginated list where every item
// carries its own employer, so one paged crawl assembles every Job — but the list omits the
// description, so each vacancy is enriched from its detail page's JobPosting ld+json (the same
// block the linksource adapter reads; see ParseHabrPosting). Unlike a single-company board the
// employer comes from the listing item, so its boardless config entry's company is only a
// validation placeholder.
//
// Coverage ceiling: the API paginates short of the vacancies it reports; the cap sits on the
// result-set itself (every sort ordering, the s[]/qid filters, and the RSS feed return the same
// ids), so the unreachable remainder needs an authenticated session and is out of scope.
type habrCareer struct {
	http habrCareerHTTP
}

// habrCareerHTTP is the transport habr_career needs: a JSON listing (with custom headers) plus
// HTML detail pages.
type habrCareerHTTP interface {
	HeaderJSONGetter
	HTMLGetter
}

const (
	habrListURL    = "https://career.habr.com/api/frontend/vacancies?type=all&sort=date&page=%d"
	habrVacancyURL = "https://career.habr.com/vacancies/%d"
	// habrMaxPages bounds pagination so a wrong or missing meta.totalPages cannot loop. It is a
	// ceiling that FAILS the crawl, never a place to stop: the listing grew to 63 pages
	// (2026-11-22) while this was 50, and the walk ended at page 50 as a success, so the
	// source-scoped sweep closed every live posting past it on every run.
	habrMaxPages = 200
)

// habrHeaders mirror what a browser sends to the JSON API; Habr serves the listing without
// them, but they reduce block risk.
var habrHeaders = map[string]string{
	"Accept":  "application/json",
	"Referer": "https://career.habr.com/vacancies",
}

// NewHabrCareer builds the Habr Career adapter over the given HTTP client.
func NewHabrCareer(c habrCareerHTTP) Source { return habrCareer{http: c} }

func (habrCareer) Provider() string { return "habr_career" }

// habr_career has one global listing, so its config entries carry no board.
func (habrCareer) Boardless() {}

// habr_career aggregates postings from many companies, so it stays in the source facet.
func (habrCareer) Aggregator() {}

// habr_career lists its whole catalogue every run (one global, date-sorted listing paged to the
// end), so the post-run sweep may close unseen jobs by source — retiring a company that dropped
// out of the feed entirely, which the crawled-company scope cannot reach. Sound only because a
// truncated crawl errors (see Fetch): a partial listing must not be mistaken for a shrunken one.
func (habrCareer) FullCatalog() {}

// habrListResponse is one /api/frontend/vacancies page: List is the page, Meta.TotalPages bounds
// pagination.
type habrListResponse struct {
	List []habrVacancy `json:"list"`
	Meta struct {
		CurrentPage int `json:"currentPage"`
		TotalPages  int `json:"totalPages"`
	} `json:"meta"`
}

// habrVacancy is one listing item. Company nests the employer's own title (the board lists many
// employers); the description is not here — it lives on the detail page (see description).
type habrVacancy struct {
	ID            int    `json:"id"`
	Title         string `json:"title"`
	RemoteWork    bool   `json:"remoteWork"`
	PublishedDate struct {
		Date string `json:"date"`
	} `json:"publishedDate"`
	Company struct {
		Title string `json:"title"`
	} `json:"company"`
	Locations []habrLocation `json:"locations"`
}

// habrLocation is one of a vacancy's listed locations.
type habrLocation struct {
	Title string `json:"title"`
}

func (h habrCareer) Fetch(ctx context.Context, _ CompanyEntry) ([]Job, error) {
	var vacancies []habrVacancy
	for page := 1; ; page++ {
		if page > habrMaxPages {
			// The budget ran out before the listing's end was proven — a truncation like a failed
			// page below, and failed for the same reason.
			return nil, fmt.Errorf("habr_career: listing exceeds %d pages without reaching its end", habrMaxPages)
		}
		var resp habrListResponse
		if err := h.http.GetJSONWithHeaders(ctx, fmt.Sprintf(habrListURL, page), habrHeaders, &resp); err != nil {
			// Any page failing is a board error, not a truncation to salvage: habr_career is a
			// fullCatalog source, so a partial crawl returned as success would look like a shrunken
			// catalogue and mass-close every posting past the failed page. Failed>0 makes the sweep fall
			// back to the safe company-scoped close.
			return nil, fmt.Errorf("habr_career: list page %d: %w", page, err)
		}
		if len(resp.List) == 0 {
			break
		}
		vacancies = append(vacancies, resp.List...)
		if resp.Meta.TotalPages > 0 && page >= resp.Meta.TotalPages {
			break
		}
	}

	// A vacancy is always yielded; only its description depends on the detail fetch, so the
	// detail closure never returns ok=false (a missing description must not drop the vacancy).
	return fetchDetails(vacancies, defaultDetailWorkers, func(v habrVacancy) (Job, bool) {
		return h.toJob(ctx, v), true
	}), nil
}

// toJob maps a listing item to a Job. ExternalID/URL match the linksource adapter exactly so the
// same vacancy crawled here and followed from a Telegram link dedups into one row. The posted
// date comes from the listing's publishedDate.date (an RFC 3339 timestamp), not the detail
// page's basic-date element (which is the page render time).
func (h habrCareer) toJob(ctx context.Context, v habrVacancy) Job {
	mode := ""
	if v.RemoteWork {
		mode = "remote"
	}
	return Job{
		ExternalID:  strconv.Itoa(v.ID),
		URL:         fmt.Sprintf(habrVacancyURL, v.ID),
		Title:       v.Title,
		Company:     v.Company.Title,
		Location:    distinctJoin(v.Locations, ", ", func(l habrLocation) string { return l.Title }),
		Description: h.description(ctx, v.ID),
		Remote:      v.RemoteWork,
		WorkMode:    mode,
		PostedAt:    parseRFC3339(v.PublishedDate.Date),
	}
}

// description fetches the vacancy detail page and returns its JobPosting description, sanitized.
// A failed fetch or a page without a JobPosting yields an empty description (the vacancy is still
// kept) rather than dropping the vacancy.
func (h habrCareer) description(ctx context.Context, id int) string {
	node, err := h.http.GetHTML(ctx, fmt.Sprintf(habrVacancyURL, id))
	if err != nil {
		return ""
	}
	p, ok := ParseHabrPosting(node)
	if !ok {
		return ""
	}
	return sanitizeHTML(p.Description)
}

// HabrPosting is the schema.org JobPosting a Habr Career vacancy page carries, flattened into the
// fields both the board adapter (internal/ingest/sources) and the link-following adapter
// (internal/ingest/linksource) need, so the two parse a Habr detail page identically. Description is raw
// HTML; callers sanitize it.
type HabrPosting struct {
	Title       string
	Description string
	Company     string
	Location    string
	Identifier  string
}

// ParseHabrPosting reads the JobPosting ld+json from a Habr vacancy page into a HabrPosting,
// returning ok=false when the page carries no JobPosting block.
func ParseHabrPosting(root *html.Node) (HabrPosting, bool) {
	var raw habrRawPosting
	if !ldJobPosting(root, &raw) {
		return HabrPosting{}, false
	}
	p := HabrPosting{
		Title:       raw.Title,
		Description: raw.Description,
		Company:     raw.HiringOrganization.Name,
		Identifier:  raw.Identifier.Value,
	}
	if len(raw.JobLocation) > 0 {
		p.Location = raw.JobLocation[0].Address.Text
	}
	return p, true
}

// habrRawPosting selects the JobPosting fields Habr publishes on a vacancy page. datePosted is
// deliberately absent: it is unreliable (it runs ahead of the real publish date), so callers
// read the posting date from elsewhere (the board adapter from the listing, the linksource
// adapter from the page's <time> element).
type habrRawPosting struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Identifier  struct {
		Value string `json:"value"`
	} `json:"identifier"`
	HiringOrganization struct {
		Name string `json:"name"`
	} `json:"hiringOrganization"`
	JobLocation habrJobLocations `json:"jobLocation"`
}

// habrJobLocation is one jobLocation entry; only its address is read.
type habrJobLocation struct {
	Address habrAddress `json:"address"`
}

// habrJobLocations reads jobLocation, which schema.org allows as either a single Place object
// or an array of them — Habr emits both shapes across vacancies. Best-effort like habrAddress:
// an unrecognized shape leaves the location empty rather than failing the whole JobPosting
// decode, which would drop the description (the field that matters) along with it.
type habrJobLocations []habrJobLocation

func (l *habrJobLocations) UnmarshalJSON(b []byte) error {
	var arr []habrJobLocation
	if json.Unmarshal(b, &arr) == nil {
		*l = arr
		return nil
	}
	var one habrJobLocation
	if json.Unmarshal(b, &one) == nil {
		*l = habrJobLocations{one}
	}
	return nil
}

// habrAddress reads jobLocation.address, which Habr emits as a bare string but schema.org types
// as a PostalAddress object — so it accepts either shape.
type habrAddress struct{ Text string }

func (a *habrAddress) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		a.Text = s
		return nil
	}
	var o struct {
		AddressLocality string `json:"addressLocality"`
		AddressCountry  string `json:"addressCountry"`
	}
	if json.Unmarshal(b, &o) == nil {
		a.Text = strings.TrimSpace(o.AddressLocality + ", " + o.AddressCountry)
		a.Text = strings.TrimPrefix(a.Text, ", ")
		a.Text = strings.TrimSuffix(a.Text, ", ")
	}
	return nil
}
