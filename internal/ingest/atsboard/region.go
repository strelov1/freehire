package atsboard

import (
	"net/url"
	"strings"
)

// regionalHosts are the hosts of the data-residency regions an adapter reads as a separate API:
// Lever EU and MokaHR R1 tenants. Region reads a URL's region from it, and HasRegion says which
// provider has which region.
var regionalHosts = map[string]struct{ provider, region string }{
	"jobs.eu.lever.co":   {"lever", "eu"},
	"api.eu.lever.co":    {"lever", "eu"},
	"hire-r1.mokahr.com": {"mokahr", "r1"},
}

// Region returns a URL's explicit data residency where the adapter needs it in
// addition to the board id. Lever EU and MokaHR R1 tenants use separate APIs. A leading
// "www." is ignored, as Recognize ignores it.
func Region(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return regionalHosts[strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")].region
}

// HasRegion reports whether provider's adapter reads region's boards from that region's own
// API. Every other region is unknown to it: an adapter ignores the region it does not know.
func HasRegion(provider, region string) bool {
	for _, h := range regionalHosts {
		if h.provider == provider && h.region == region {
			return true
		}
	}
	return false
}

// SeedKey names the harvest seed file a board belongs in: "<provider>", or
// "<provider>-<region>" for a regional one. harvest-boards takes the region per run, not
// per seed row, so a regional board in the default file is probed on the wrong host and
// dropped as dead.
func SeedKey(provider, region string) string {
	if region == "" {
		return provider
	}
	return provider + "-" + region
}
