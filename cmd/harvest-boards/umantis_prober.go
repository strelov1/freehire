package main

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/ingest/sources"
)

// A pending board needs evidence of a live listing, not a hydrated copy of every
// posting. Umantis otherwise spends hundreds of requests validating one board.
//
// It reads the FIRST listing page only, so it does not implement idProber: the listing is
// paginated, and a posting absent from page one is not absent from the board.
type umantisProber struct{}

func (umantisProber) probe(ctx context.Context, c httpClient, board string) (string, int, error) {
	if board == "" || strings.ContainsAny(board, "/\\?#@ \t\r\n") {
		return "", 0, fmt.Errorf("umantis: invalid careers host")
	}
	base, err := url.Parse("https://" + board + "/Jobs/All")
	if err != nil {
		return "", 0, err
	}
	root, err := c.GetHTML(ctx, base.String())
	if err != nil {
		return "", 0, err
	}
	ids := map[string]bool{}
	for _, link := range sources.UmantisPostingLinks(base, root) {
		u, err := url.Parse(link.URL)
		if err == nil && strings.EqualFold(u.Hostname(), base.Hostname()) {
			ids[link.ID] = true // a vacancy link on another host is another tenant's posting
		}
	}
	return "", len(ids), nil
}

// maxRequestsPerSecond holds the probe to the crawl's own pace for listing pages: the tenant hosts
// share an origin that meters a client across all of them (see sources.UmantisRequestInterval).
func (umantisProber) maxRequestsPerSecond() float64 {
	return float64(time.Second) / float64(sources.UmantisRequestInterval)
}
