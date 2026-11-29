package sources

import "github.com/strelov1/freehire/internal/ingest/sources/aggregators"

// indeedSources registers Indeed: a keyword search per board, read as a signed-out visitor
// through the crawl host's Scrapling browser (scraplingProviders); see aggregators/indeed.go.
func indeedSources(c HTTPClient) []Source {
	return []Source{aggregators.NewIndeed(c)}
}

// IndeedJobKey re-exports the Indeed adapter's identity rule for the pipeline, which stores an
// Indeed posting under its global job key rather than a board-namespaced id.
var IndeedJobKey = aggregators.IndeedJobKey
