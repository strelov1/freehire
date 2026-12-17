package sources

import (
	"net/url"
	"strings"
	"time"
)

// themuse adapts themuse.com, a well-known-brands job aggregator (US-heavy). It is boardless and
// an aggregator: the employer is read per posting. See providers/themuse.md for what was measured.
//
// The public API (/api/public/jobs) answers 404 since 2026-11-08, so the posting set is the
// site's own sitemaps: robots.txt disallows only /apply/ and /jobs/*/*/apply and names
// sitemap.xml, an index whose jobs-0.xml..jobs-N.xml (5,000 URLs each, newest first) list every
// /jobs/<company>/<slug> page (~115k). Each page's schema.org JobPosting carries the facts.
// Cloudflare fronts the site, so the crawl goes through the Scrapling tier (http, no proxy).
type themuse struct{ sitemapBoard }

const (
	themuseSitemapURL = "https://www.themuse.com/sitemap.xml"
	// themuseRequestInterval is a courtesy ceiling, not a known limit.
	themuseRequestInterval = time.Second
	// themuseMaxNewPerRun bounds one run's posting pages (~17 minutes at the pace above, plus the
	// 25 sitemap files): the catalogue is two orders of magnitude larger, so the backlog drains
	// over many runs.
	themuseMaxNewPerRun = 1000
	// themuseFreshLane is the share of the budget spent on the newest unseen postings; the rest
	// is random so the old backlog moves too.
	themuseFreshLane = 700
)

// themuseJobSitemap matches the index's job sitemaps; the rest (companies, search, advice,
// coaching, authors) list no posting.
func themuseJobSitemap(loc string) bool {
	u, err := url.Parse(loc)
	return err == nil && u.Host == "www.themuse.com" && strings.HasPrefix(u.Path, "/sitemaps/jobs-")
}

// themuseID returns a posting's identity, its <company>/<slug> path, or "" for any other page.
// The slug is the identity because the sitemap shows no id (the page's own UUID is not in it); a
// retitled posting is a new one, the call every slug-keyed adapter makes.
func themuseID(loc string) string {
	u, err := url.Parse(loc)
	if err != nil || u.Host != "www.themuse.com" {
		return ""
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) != 3 || parts[0] != "jobs" || parts[1] == "" || parts[2] == "" || parts[2] == "apply" {
		return ""
	}
	return parts[1] + "/" + parts[2]
}

// NewTheMuse builds the The Muse adapter over the given client.
func NewTheMuse(c sitemapBoardHTTP) Source {
	b := newSitemapBoard(c, "themuse", themuseSitemapURL, "", themuseID, themuseRequestInterval, themuseMaxNewPerRun)
	b.subSitemap, b.freshLane = themuseJobSitemap, themuseFreshLane
	return themuse{b}
}

// One public site, no per-tenant board.
func (themuse) Boardless() {}

// Employers post here, each named per posting.
func (themuse) Aggregator() {}

// fullCatalog: the job sitemaps list the whole catalogue and a run reads every one of them (one
// that fails, or an index that names none, fails the run), refreshing each stored posting by
// identity. A posting the sitemaps drop, or a row stored under the old API's numeric id, is
// closed by source; an unreadable page withholds the close.
func (themuse) FullCatalog() {}
