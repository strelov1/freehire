package sources

import "github.com/strelov1/freehire/internal/ingest/sources/aggregators"

// europeanSources are the European national and startup boards (see All).
func europeanSources(c HTTPClient) []Source {
	return []Source{
		// TheHub: Nordic startup jobs, read from the jobs sitemap's schema.org JobPosting pages.
		NewTheHub(c),
		// Landing.jobs: EU tech board, read from its public paged offset API.
		NewLandingJobs(c),
		// Teamlyzer: Portuguese IT board, listed page by page and hydrated from each posting's
		// schema.org JobPosting. See aggregators/teamlyzer.go.
		aggregators.NewTeamlyzer(c),
		// StartupMap: European startup roles from the site's public /api/jobs feed, hydrated
		// through each posting's canonical page. See aggregators/startupmap.go.
		aggregators.NewStartupmap(c),
	}
}
