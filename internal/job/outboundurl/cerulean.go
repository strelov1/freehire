package outboundurl

import (
	"net/url"

	"github.com/strelov1/freehire/internal/platform/regexp"
)

// CeruleanSlug returns the native posting ID only for an exact, public Cerulean listing
// URL. The source credit and the liveness probe use the same canonical link as ingestion.
func CeruleanSlug(rawURL string) string {
	match := ceruleanListing.FindStringSubmatch(rawURL)
	if match == nil {
		return ""
	}
	return match[1]
}

var ceruleanListing = regexp.MustCompile(`^https://ceruleanjobs\.com/jobs/([a-z0-9][a-z0-9_-]{0,199})/$`)

// CeruleanReferralURL returns the candidate-facing link only for an original Cerulean
// posting. Ingestion and liveness use the untagged URL and the stricter CeruleanSlug.
func CeruleanReferralURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || !isCeruleanListing(*u) {
		return ""
	}
	return tagURL(u, true)
}

func isCeruleanListing(u url.URL) bool {
	// Check the canonical address without any query or fragment on a previously shared link.
	u.RawQuery, u.Fragment, u.RawFragment, u.ForceQuery = "", "", "", false
	return CeruleanSlug(u.String()) != ""
}
