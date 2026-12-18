package sources

import (
	"context"
	"errors"
	"fmt"
	"net/http"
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
	if u, err := url.Parse(raw); err == nil && onSitemapldjsonTierHost(u) {
		return s.tier
	}
	return s.plain
}

func onSitemapldjsonTierHost(u *url.URL) bool {
	return sitemapldjsonTierHosts[strings.ToLower(u.Hostname())]
}

func (s sitemapldjsonHostSplit) GetHTML(ctx context.Context, raw string) (*html.Node, error) {
	return s.client(raw).GetHTML(ctx, raw)
}

func (s sitemapldjsonHostSplit) GetLargeText(ctx context.Context, raw string) (string, error) {
	return s.client(raw).GetLargeText(ctx, raw)
}

// sitemapldjsonTierRedirect keeps a tier request on the tier hosts. The split picks the route by
// the first URL's host, so a redirect to any other host is refused instead of fetched through the
// tier. Each hop the tier does follow is a new request to the fetch service, which refuses a host
// that resolves to an internal address.
func sitemapldjsonTierRedirect(req *http.Request, via []*http.Request) error {
	if !onSitemapldjsonTierHost(req.URL) {
		return fmt.Errorf("sitemapldjson: redirect to %s leaves the Scrapling route", req.URL.Host)
	}
	if len(via) >= 10 {
		return errors.New("sitemapldjson: stopped after 10 redirects")
	}
	return nil
}
