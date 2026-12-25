package sources

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/regexp"
	"golang.org/x/net/html"
)

// softgarden adapts softgarden career sites. The board is the tenant subdomain (e.g.
// "bundesdruckerei").
//
// The primary path is the tenant's machine feed, "<board>.career.softgarden.de/jobs.feed.json":
// a schema.org DataFeed of JobPosting items that carries every open posting WITH its full
// description in one request, so a tenant costs one fetch however many postings it holds.
//
// A tenant whose feed is not served (400/404 — the feed host does not always carry the same
// tenant name as "<board>.softgarden.io") falls back to the legacy HTML path: the root page
// of "<board>.softgarden.io" is a server-rendered (Apache Wicket) listing whose anchors link
// each posting at /job/<id>/<slug>?jobDbPVId=<n>, and each job page carries a schema.org
// JobPosting ld+json block, so the description comes from a per-job detail fetch
// (bounded-concurrency). That page holds the whole board and a script pages through it in the
// browser: vinci's carried 1,857 postings, 50 shown at a time, to its feed's 1,856 (2026-12-25).
//
// A tenant that left the feed host keeps a feed of years-old ads whose pages answer 404. Such a
// feed (abandoned) is dropped for the HTML path: the tenant either still lists its postings there
// (radiobremen) or is gone from the platform.
//
// Both paths yield the same native posting id, so a board moving between them updates its
// stored rows in place.
type softgarden struct {
	http softgardenHTTP
}

// softgardenHTTP is the transport roles the adapter needs: the JSON feed, and HTML for the
// legacy fallback.
type softgardenHTTP interface {
	HTMLGetter
	JSONGetter
}

// NewSoftgarden builds the softgarden adapter over the given HTTP client.
func NewSoftgarden(c softgardenHTTP) Source { return softgarden{http: c} }

func (softgarden) Provider() string { return "softgarden" }

func (s softgarden) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	jobs, err := s.fetchFeed(ctx, e)
	var se *StatusError
	if errors.As(err, &se) && (se.Code == http.StatusBadRequest || se.Code == http.StatusNotFound) {
		return s.fetchListing(ctx, e) // this tenant has no feed under that name
	}
	if err == nil && s.abandoned(ctx, jobs) {
		return s.fetchListing(ctx, e)
	}
	return jobs, err
}

// fetchListing is the legacy path: the HTML listing, then one detail page per posting. A tenant
// the platform does not know answers 404 here.
func (s softgarden) fetchListing(ctx context.Context, e CompanyEntry) ([]Job, error) {
	// base carries the scheme+host; the listing's relative job hrefs ("../job/…") resolve
	// against it into fetchable absolute URLs.
	base, err := url.Parse(fmt.Sprintf("https://%s.softgarden.io/", e.Board))
	if err != nil {
		return nil, fmt.Errorf("softgarden: board %q: %w", e.Board, err)
	}

	root, err := s.http.GetHTML(ctx, base.String())
	var se *StatusError
	if errors.As(err, &se) && se.Code == http.StatusNotFound {
		return nil, fmt.Errorf("softgarden: listing %s: %w", e.Board, ErrBoardGone)
	}
	if err != nil {
		return nil, fmt.Errorf("softgarden: listing %s: %w", e.Board, err)
	}
	urls := jobLinks(base, root, func(href string) bool { return sgJobID(href) != "" })

	// Each job's posting comes from its own page fetch, fanned out under a bounded pool.
	return fetchDetails(urls, defaultDetailWorkers, func(u string) (Job, bool) {
		return s.detail(ctx, e, u)
	}), nil
}

// detail fetches one job page and maps its JobPosting ld+json to a Job. A page answering 404 or
// 410, or a URL without an id, is dropped (ok=false); a page that could not be read, or carries no
// JobPosting, is yielded as unreadable, so the sweep does not take it for a gone posting.
func (s softgarden) detail(ctx context.Context, e CompanyEntry, jobURL string) (Job, bool) {
	id := sgJobID(jobURL)
	if id == "" {
		return Job{}, false // no native id → would collide on the dedup key; skip it
	}
	root, err := s.http.GetHTML(ctx, jobURL)
	if isGone(err) {
		return Job{}, false
	}
	var p sgPosting
	if err != nil || !ldJobPosting(root, &p) {
		return unreadableDetail(id, jobURL, e.Company), true
	}

	location := p.JobLocation.Address.Location()
	// softgarden's JobPosting carries no explicit remote flag, so remote is inferred from the
	// location only (never the title, which false-positives on "Remote …" role names).
	remote := isRemote(location)

	return Job{
		ExternalID:  id,
		URL:         jobURL,
		Title:       p.Title,
		Company:     e.Company,
		Location:    location,
		Description: sanitizeHTML(html.UnescapeString(p.Description)),
		Remote:      remote,
		WorkMode:    workModeFromRemote(remote),
		PostedAt:    parseRFC3339(p.DatePosted),
	}, true
}

// sgJobIDPattern captures the native posting id from a job URL's /job/<id> segment. The
// permalink is /job/<id>/<slug>?jobDbPVId=<n>; the id is the numeric segment right after
// /job/, and the trailing boundary keeps non-job paths from matching.
var sgJobIDPattern = regexp.MustCompile(`/job/(\d+)(?:[/?#]|$)`)

// sgJobID extracts the native posting id from a job page URL, or "" when the URL is not a
// job permalink.
func sgJobID(u string) string { return firstSubmatch(sgJobIDPattern, u) }

// sgPosting is the schema.org JobPosting decoded from a softgarden job page's
// application/ld+json block. jobLocation is a single Place object.
type sgPosting struct {
	Title       string      `json:"title"`
	Description string      `json:"description"`
	DatePosted  string      `json:"datePosted"`
	JobLocation schemaPlace `json:"jobLocation"`
}

// sgFeed is the part of a softgarden jobs.feed.json the adapter reads: a schema.org DataFeed
// whose items are JobPostings.
type sgFeed struct {
	Items []struct {
		Item sgFeedPosting `json:"item"`
	} `json:"dataFeedElement"`
}

type sgFeedPosting struct {
	// PageID is the posting's page with a "#jobposting" fragment.
	PageID      string `json:"@id"`
	Title       string `json:"title"`
	URL         string `json:"url"`
	Description string `json:"description"`
	DatePosted  string `json:"datePosted"`
	Identifier  struct {
		Value json.Number `json:"value"`
	} `json:"identifier"`
	// jobLocation is one Place or an array of them.
	JobLocation schemaPlaces `json:"jobLocation"`
}

// fetchFeed reads the tenant's whole board from its jobs.feed.json. A posting without a
// native id fails the read: it cannot be stored, and returning the rest as a successful crawl
// would let the unseen-sweep close the posting it stands for.
func (s softgarden) fetchFeed(ctx context.Context, e CompanyEntry) ([]Job, error) {
	board := strings.ToLower(e.Board) // DNS labels are case-insensitive
	if !sgTenant.MatchString(board) {
		return nil, fmt.Errorf("softgarden: invalid board %q", e.Board)
	}
	var feed sgFeed
	if err := s.http.GetJSON(ctx, fmt.Sprintf("https://%s.career.softgarden.de/jobs.feed.json", board), &feed); err != nil {
		return nil, fmt.Errorf("softgarden: feed %s: %w", e.Board, err)
	}

	jobs := make([]Job, 0, len(feed.Items))
	for _, it := range feed.Items {
		p := it.Item
		id := p.Identifier.Value.String()
		if id == "" {
			return nil, fmt.Errorf("softgarden: feed %s: posting %q has no native id", e.Board, p.Title)
		}
		// Some feeds leave url out of their postings, a few or all (319 of 3,796 boards, 2026-12-25).
		pageURL := p.URL
		if pageURL == "" {
			pageURL, _, _ = strings.Cut(p.PageID, "#")
		}
		var locations []string
		for _, pl := range p.JobLocation {
			if loc := pl.Address.Location(); loc != "" && !slices.Contains(locations, loc) {
				locations = append(locations, loc)
			}
		}
		location := strings.Join(locations, "; ")
		// As on the listing path: remote is inferred from the location only, never the title.
		remote := isRemote(location)
		jobs = append(jobs, Job{
			ExternalID:  id,
			URL:         pageURL,
			Title:       p.Title,
			Company:     e.Company,
			Location:    location,
			Description: sanitizeHTML(p.Description),
			Remote:      remote,
			WorkMode:    workModeFromRemote(remote),
			PostedAt:    parseRFC3339(p.DatePosted),
		})
	}
	return jobs, nil
}

// sgStaleFeedAge is how old a feed's newest posting must be before its pages are checked: a live
// tenant may keep an evergreen ad far longer, so age alone says nothing.
const sgStaleFeedAge = 365 * 24 * time.Hour

// abandoned reports whether the feed is a leftover: every posting in it is older than
// sgStaleFeedAge, and both the newest and the oldest one's page answer 404. An undated posting, or
// any other answer, a failed request included, is no evidence and keeps the feed.
func (s softgarden) abandoned(ctx context.Context, jobs []Job) bool {
	if len(jobs) == 0 {
		return false
	}
	newest, oldest := &jobs[0], &jobs[0]
	for i := range jobs {
		j := &jobs[i]
		if j.PostedAt == nil || time.Since(*j.PostedAt) <= sgStaleFeedAge {
			return false
		}
		if j.PostedAt.After(*newest.PostedAt) {
			newest = j
		}
		// A tie moves oldest, never newest, so postings dated alike still have two pages checked.
		if !j.PostedAt.After(*oldest.PostedAt) {
			oldest = j
		}
	}
	gone := func(j *Job) bool {
		_, err := s.http.GetHTML(ctx, j.URL)
		var se *StatusError
		return errors.As(err, &se) && se.Code == http.StatusNotFound
	}
	return gone(newest) && (oldest == newest || gone(oldest))
}

// sgTenant bounds a board to a DNS label, since it is spliced into a hostname.
var sgTenant = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
