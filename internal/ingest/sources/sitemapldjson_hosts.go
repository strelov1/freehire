package sources

import (
	"context"
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

// sitemapldjsonTierHosts are the hosts of sitemapldjson boards that serve no client but one with
// Chrome's TLS fingerprint. Their requests go through the Scrapling tier's impersonating fetcher
// (scraplingtier.go); every other board's requests stay on a plain client.
var sitemapldjsonTierHosts = map[string]bool{
	// TokyoDev: from the crawl host its posting pages answered 403 to every plain client,
	// whatever the User-Agent, and the impersonating fetcher was served all 134 of them with
	// their JobPosting (2026-12-18). The sitemap still answers a plain client, but it is on the
	// same host, so it takes the same route.
	"www.tokyodev.com": true,
}

// sitemapldjsonHostSplit sends a request for a host in sitemapldjsonTierHosts to tier and every
// other request to plain, so a site that blocks plain clients moves only its own board to the tier.
type sitemapldjsonHostSplit struct {
	plain, tier sitemapldjsonHTTP
}

func (s sitemapldjsonHostSplit) client(raw string) sitemapldjsonHTTP {
	if u, err := url.Parse(raw); err == nil && sitemapldjsonTierHosts[strings.ToLower(u.Hostname())] {
		return s.tier
	}
	return s.plain
}

func (s sitemapldjsonHostSplit) GetHTML(ctx context.Context, raw string) (*html.Node, error) {
	return s.client(raw).GetHTML(ctx, raw)
}

func (s sitemapldjsonHostSplit) GetLargeText(ctx context.Context, raw string) (string, error) {
	return s.client(raw).GetLargeText(ctx, raw)
}
