package sources

import "github.com/strelov1/freehire/internal/ingest/sources/aggregators"

// familyAggregatorSources are the boardless aggregators moved into the aggregators family.
func familyAggregatorSources(c HTTPClient) []Source {
	return []Source{
		aggregators.NewTeamlyzer(c),
		aggregators.NewStartupmap(c),
	}
}
