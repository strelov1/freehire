package main

import (
	"context"
	"errors"

	"github.com/strelov1/freehire/internal/ingest/sources"
)

// pageupProber validates a PageUp board (a numeric institution id) by reading it as the crawl does:
// the search page answers only for tenants still on the default portal, about a third of them. It
// reads through the run's client, so -pace and the refusal guard cover it. PageUp exposes no employer
// name, so it returns an empty one and leans on the seed-supplied company.
type pageupProber struct{}

// probeClient replaces the run's default egress: the adapter needs a client that refuses redirects.
func (pageupProber) probeClient() *sources.Client { return sources.NewPageUpClient() }

func (pageupProber) probe(ctx context.Context, c httpClient, board string) (string, int, error) {
	jobs, err := sources.NewPageUp(c).Fetch(ctx, sources.CompanyEntry{Board: board})
	if errors.Is(err, sources.ErrBoardGone) {
		return "", 0, nil
	}
	return "", len(jobs), err
}
