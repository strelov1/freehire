package sources

import (
	"time"

	"github.com/strelov1/freehire/internal/platform/regexp"
)

// freelancermap adapts freelancermap.com, the DACH/UK/EU freelance IT-project marketplace: about
// 1.2k open projects, posted mostly by recruitment agencies and IT staffing firms for their
// clients. It is boardless and an aggregator — the poster (agency or company) is read per
// posting. See providers/freelancermap.md for what was measured.
//
// robots.txt allows everything for a generic agent. The sitemap names every /project/<slug> page
// and each live page carries a schema.org JobPosting with the body, the poster, the place (a city
// or TELECOMMUTE plus the countries the work may be done from), a datePosted and a validThrough.
type freelancermap struct{ sitemapBoard }

const (
	freelancermapSitemapURL = "https://www.freelancermap.com/sitemaps/projects-0.xml"
	// A courtesy ceiling, not a known limit: 70 pages at one request a second drew no refusal.
	freelancermapRequestInterval = time.Second
	// The sitemap names ~1.2k pages and ~110-140 are new a day; the bound only matters for a
	// cold start, which then drains in a few runs.
	freelancermapMaxNewPerRun = 1500
	// freelancermapGoneText is the site's answer for a project taken down: HTTP 200, no JobPosting.
	freelancermapGoneText = "no longer available"
)

// A slug is lower-case words and the numeric project id; a few carry a PHP uniqid suffix with a
// dot, so the dot is allowed.
var freelancermapProjectPath = regexp.MustCompile(`^https://www\.freelancermap\.com/project/([a-z0-9][a-z0-9.-]*)/?$`)

// freelancermapID returns the project slug, or "" for any other sitemap entry. The slug is the
// identity because not every one carries the numeric project id.
func freelancermapID(loc string) string {
	if m := freelancermapProjectPath.FindStringSubmatch(loc); m != nil {
		return m[1]
	}
	return ""
}

// NewFreelancermap builds the adapter over the given client.
func NewFreelancermap(c sitemapBoardHTTP) Source {
	b := newSitemapBoard(c, "freelancermap", freelancermapSitemapURL, "", freelancermapID, freelancermapRequestInterval, freelancermapMaxNewPerRun)
	b.applicantCountries = true
	// The site is a freelance marketplace: it marks some projects FULL_TIME, but every one is an
	// assignment a freelancer bids on.
	b.employmentType = "contract"
	b.goneText = freelancermapGoneText
	// validThrough is the project's expiry; the sitemap keeps listing a project for months after.
	b.parseDeadline = ictjobsDeadline
	return freelancermap{b}
}

// One global feed, no per-tenant id.
func (freelancermap) Boardless() {}

// Agencies and companies post here, each named per posting.
func (freelancermap) Aggregator() {}

// fullCatalog: the one sitemap lists the live projects (every sampled page, from the oldest
// entry to today's, carried a JobPosting), and a run reads every page of it. A project the
// sitemap drops, or whose page says it is gone, is closed by source; a sitemap that fails or
// names nothing fails the run, and an unreadable page withholds the close.
func (freelancermap) FullCatalog() {}
