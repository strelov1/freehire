package sources

import (
	"context"
	"fmt"
	"strings"

	"github.com/strelov1/freehire/internal/platform/regexp"
	"golang.org/x/net/html"
)

// icims adapts iCIMS career sites. The board is the iCIMS slug (e.g. "360care"), forming
// the host "careers-{board}.icims.com". The site's sitemap.xml enumerates the postings;
// each canonical job page is a SPA/wrapper, but its embedded "?in_iframe=1" fragment is
// server-rendered and carries a schema.org JobPosting ld+json block, so the description
// comes from a per-job detail fetch (bounded-concurrency), like the other detail adapters.

// icimsHTTP is the transport iCIMS needs: an XML sitemap plus HTML detail fragments.
type icimsHTTP interface {
	XMLGetter
	HTMLGetter
}

type icims struct {
	http icimsHTTP
}

// NewICIMS builds the iCIMS adapter over the given HTTP client.
func NewICIMS(c icimsHTTP) Source { return icims{http: c} }

func (icims) Provider() string { return "icims" }

// fullBoardListing: jobLocs fails the whole crawl when the root sitemap or any sub-sitemap
// fetch fails, rather than returning the other sub-sitemaps' postings as a complete board.
// See the fullBoardListing interface for the bar.
func (icims) FullBoardListing() {}

func (s icims) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	host := IcimsHost(e.Board)
	locs, err := icimsJobLocs(ctx, s.http, host, e.Board)
	if err != nil {
		return nil, err
	}

	// Each job's posting comes from its own iframe-fragment fetch, fanned out under a
	// bounded pool.
	return fetchDetails(locs, defaultDetailWorkers, func(loc string) (Job, bool) {
		return s.detail(ctx, e, host, loc)
	}), nil
}

// icimsVanity reports whether the board is a full host (contains a dot) rather than a bare
// iCIMS slug: an own domain (careers.docusign.com) or a full *.icims.com host. It decides
// only the host; which product the site runs is read from its sitemap locs (see detail).
func icimsVanity(board string) bool { return strings.Contains(board, ".") }

// IcimsHost resolves the board to the host the endpoints use: a vanity board is itself the
// host; a bare slug forms the classic "careers-<slug>.icims.com". Exported for
// cmd/harvest-boards, whose prober must address the same host the adapter crawls: rebuilding a
// vanity board as "careers-<board>" would resolve nowhere and report a live board dead.
func IcimsHost(board string) string {
	if icimsVanity(board) {
		return board
	}
	return "careers-" + board + ".icims.com"
}

// IcimsJobLocs lists the board's job-posting locs exactly as the crawl reads them. Exported for
// cmd/harvest-boards, whose prober must judge a board by the same listing (sitemap index,
// classic and careers-home loc forms) rather than restate it.
func IcimsJobLocs(ctx context.Context, c XMLGetter, board string) ([]string, error) {
	return icimsJobLocs(ctx, c, IcimsHost(board), board)
}

// icimsJobLocs collects the board's job-posting URLs from its sitemap, following a sitemap index
// one level deep (vanity/careers-home sites nest their <url> entries under sub-sitemaps) and
// keeping only locs with a parseable /jobs/<id> segment — dropping the /jobs/search and
// /jobs/intro entries, which carry no numeric id.
func icimsJobLocs(ctx context.Context, c XMLGetter, host, board string) ([]string, error) {
	root, err := getSitemap(ctx, c, fmt.Sprintf("https://%s/sitemap.xml", host))
	if err != nil {
		return nil, fmt.Errorf("icims: sitemap %s: %w", board, err)
	}
	entries := root.URLs
	for _, sm := range root.Sitemaps {
		sub, err := getSitemap(ctx, c, sm.Loc)
		if err != nil {
			// A sub-sitemap's postings are part of the board's full listing, so a failure here must fail
			// the whole crawl rather than return the other sub-sitemaps' postings as the complete board
			// (see the fullBoardListing marker's bar, source.go).
			return nil, fmt.Errorf("icims: sub-sitemap %s: %w", sm.Loc, err)
		}
		entries = append(entries, sub.URLs...)
	}
	var locs []string
	for _, u := range entries {
		if icimsJobID(u.Loc) != "" {
			locs = append(locs, u.Loc)
		}
	}
	return locs, nil
}

// detail fetches one job's "?in_iframe=1" fragment and maps its JobPosting ld+json to a Job.
// A fragment the platform reports gone is dropped (ok=false); one this crawl merely could not
// read comes back as an unreadableDetail marker, since the fragment is this adapter's only
// source for the posting and a dropped one is indistinguishable from a posting taken down.
func (s icims) detail(ctx context.Context, e CompanyEntry, host, loc string) (Job, bool) {
	id := icimsJobID(loc)
	// The loc's form names the product, not the board: classic locs (/jobs/<id>/<slug>/job)
	// serve the fragment at <loc>?in_iframe=1 — also on boards stored as a full *.icims.com
	// host — while careers-home locs (/jobs/<id>?lang=…) serve it at a distinct path.
	frag := loc + "?in_iframe=1"
	if !strings.HasSuffix(loc, "/job") {
		frag = fmt.Sprintf("https://%s/careers-home/jobs/%s?in_iframe=1", host, id)
	}
	root, err := s.http.GetHTML(ctx, frag)
	if err != nil {
		if detailUnreadable(err) {
			return unreadableDetail(id, loc, e.Company), true
		}
		return Job{}, false
	}
	var p icimsPosting
	if !ldJobPosting(root, &p) {
		return unreadableDetail(id, loc, e.Company), true
	}

	location := ""
	if len(p.JobLocation) > 0 {
		a := p.JobLocation[0].Address
		location = joinNonEmpty(
			icimsAvailable(a.AddressLocality),
			icimsAvailable(a.AddressRegion),
			icimsAvailable(a.AddressCountry),
		)
	}

	// jobLocationType is the authoritative remote signal; isRemote(location) is only a
	// fallback. WorkMode carries the structured signal alone, so it is set only from
	// TELECOMMUTE, never the location heuristic.
	remote := IsTelecommute(p.JobLocationType)

	return Job{
		ExternalID:  id,
		URL:         loc,
		Title:       p.Title,
		Company:     firstNonEmpty(icimsAvailable(p.HiringOrganization.Name), e.Company),
		Location:    location,
		Description: sanitizeHTML(html.UnescapeString(p.Description)),
		Remote:      remote || isRemote(location),
		WorkMode:    workModeFromRemote(remote),
		PostedAt:    parseRFC3339(p.DatePosted),
	}, true
}

// icimsPosting is the schema.org JobPosting decoded from an iCIMS job fragment's
// application/ld+json block.
type icimsPosting struct {
	Title              string       `json:"title"`
	Description        string       `json:"description"`
	DatePosted         string       `json:"datePosted"`
	JobLocationType    string       `json:"jobLocationType"`
	JobLocation        schemaPlaces `json:"jobLocation"`
	HiringOrganization struct {
		Name string `json:"name"`
	} `json:"hiringOrganization"`
}

// icimsJobIDPattern captures the numeric posting id from a job URL's /jobs/<id> segment,
// terminated by a slash, query, fragment, or end of string. This matches both the classic
// host form (/jobs/<id>/<slug>/job) and the vanity/careers-home form (/jobs/<id>?lang=…),
// while the non-posting /jobs/search and /jobs/intro entries (no digits) yield no match.
var icimsJobIDPattern = regexp.MustCompile(`/jobs/(\d+)(?:[/?#]|$)`)

// icimsJobID extracts the native numeric posting id from a job page URL, or "" when the
// URL is not a job posting.
func icimsJobID(loc string) string {
	return firstSubmatch(icimsJobIDPattern, loc)
}

// icimsAvailable blanks the iCIMS "UNAVAILABLE" placeholder so it never leaks into a
// composed location, returning the value unchanged otherwise.
func icimsAvailable(s string) string {
	if s == "UNAVAILABLE" {
		return ""
	}
	return s
}
