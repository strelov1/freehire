package sources

import (
	"time"

	"github.com/strelov1/freehire/internal/platform/regexp"
)

// authenticjobs adapts Authentic Jobs (authenticjobs.com), a design, creative and developer job
// board. Boardless and an aggregator: the employer is each posting's own company name.
//
// The site left WordPress in December 2026 (an Astro site now); the WP Job Manager routes this
// adapter used to read (/jm-ajax/get_listings/, /wp-json/...) answer 403 or 404. The posting set is
// /job-sitemap.xml, and each /job/<id>/<slug>/ page carries a schema.org JobPosting with the body,
// the employer, the place, the employment type and often a stated salary. See
// providers/authenticjobs.md.
type authenticjobs struct{ sitemapBoard }

const (
	authenticjobsSitemapURL = "https://authenticjobs.com/job-sitemap.xml"
	// robots.txt states no crawl delay; one request every two seconds reads ~60 pages in two
	// minutes.
	authenticjobsRequestInterval = 2 * time.Second
	// The catalogue is ~60 postings, so the bound is never reached; it stays far above it so a
	// forced re-read of every stored posting is never cut down to a random slice.
	authenticjobsMaxNewPerRun = 1000
)

var authenticjobsPostingPath = regexp.MustCompile(`^https://authenticjobs\.com/job/(\d+)/[a-z0-9-]+/?$`)

// authenticjobsID returns the numeric posting id (the JobPosting identifier value, and the id the
// WordPress-era adapter stored), or "" for anything else the sitemap lists.
func authenticjobsID(loc string) string {
	if m := authenticjobsPostingPath.FindStringSubmatch(loc); m != nil {
		return m[1]
	}
	return ""
}

// NewAuthenticJobs builds the Authentic Jobs adapter over the given client.
func NewAuthenticJobs(c sitemapBoardHTTP) Source {
	return authenticjobs{newSitemapBoard(c, "authenticjobs", authenticjobsSitemapURL, "", authenticjobsID, authenticjobsRequestInterval, authenticjobsMaxNewPerRun)}
}

// One global feed, no per-tenant id.
func (authenticjobs) Boardless() {}

// Employers post here, each named per posting.
func (authenticjobs) Aggregator() {}
