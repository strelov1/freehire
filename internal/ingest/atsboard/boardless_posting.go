package atsboard

import (
	"net/url"
	"strings"
)

// BoardlessPostingID resolves a posting URL of a single-company, boardless source (one
// employer's own careers site, crawled by its own adapter) to that source's provider key and
// the posting id its adapter stores, or ("", "") when the URL names none. Recognize does not
// cover these: they have no board, so the stored key is the id under an empty namespace.
//
// Same rule as PostingID: the id is read only from the position the adapter reads it, never
// from a slug.
func BoardlessPostingID(rawURL string) (source, id string) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", ""
	}
	path := strings.Trim(u.Path, "/")
	switch strings.ToLower(u.Hostname()) {
	case "www.google.com", "google.com":
		// Google Careers: /about/careers/applications/jobs/results/<id>-<slug>, the form the
		// google adapter writes (googleJobURL). The slug after the first hyphen is optional.
		rest, ok := strings.CutPrefix(path, "about/careers/applications/jobs/results/")
		if !ok || strings.Contains(rest, "/") {
			return "", ""
		}
		if n, _, _ := strings.Cut(rest, "-"); postingNumber.MatchString(n) {
			return "google", n
		}
	}
	return "", ""
}
