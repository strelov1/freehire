package outboundurl

import "github.com/strelov1/freehire/internal/platform/regexp"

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

// CeruleanCreditURL links the board's public posting, even when the apply redirect
// has a verified employer destination. Only the adapter's native slug is accepted.
func CeruleanCreditURL(source, externalID string) string {
	if source != "cerulean" || externalID == "" {
		return ""
	}
	listing := "https://ceruleanjobs.com/jobs/" + externalID + "/"
	if CeruleanSlug(listing) != externalID {
		return ""
	}
	return listing
}
