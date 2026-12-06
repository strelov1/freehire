package atsboard

import (
	"net/url"
	"strings"
)

// Region returns a URL's explicit data residency where the adapter needs it in
// addition to the board id. Lever EU and MokaHR R1 tenants use separate APIs. A leading
// "www." is ignored, as Recognize ignores it.
func Region(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	switch strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") {
	case "jobs.eu.lever.co", "api.eu.lever.co":
		return "eu"
	case "hire-r1.mokahr.com":
		return "r1"
	default:
		return ""
	}
}
