package atsboard

import (
	"net/url"
	"strings"

	"github.com/strelov1/freehire/internal/platform/regexp"
)

var fordRecruitingSite = regexp.MustCompile(`^/(?i:[a-z_-]+/sites)/CX_1(?:/|$)`)

// telekomJobPath is Deutsche Telekom's posting path on its careers host:
// "/<lang>/jobs/<slug>-<id>" with the numeric posting id last. The locale segment is
// spelled en or de — anything else is not a link the site serves.
var telekomJobPath = regexp.MustCompile(`^/(?:en|de)/jobs/[a-z0-9-]+-[0-9]{10,}$`)

// recognizeCustomCareerHost covers verified employer domains whose job pages
// may be unreachable even while the corresponding board's feed is available.
func recognizeCustomCareerHost(u *url.URL) (source, board, canonical string, ok bool) {
	if u.User != nil || (u.Port() != "" && u.Port() != "443") {
		return "", "", "", false
	}
	switch host := strings.ToLower(u.Hostname()); host {
	case "careers.telekom.com":
		// Deutsche Telekom's careers site is a vanity Eightfold AI host: the page names its
		// platform (job_source "eightfold") and the tenant domain telekom-growthhub.com is
		// spelled in every apply URL. The tenant's API host is growthhub.telekom.com; the
		// careers host's edge proxy (which serves the pages fine) 403s every /api path, so
		// the board MUST be spelled with the API host — sources/eightfold.go paths every
		// request at the board's host, and a careers-host board would 403 its first crawl.
		// Verified live 2026-12-03: GET https://growthhub.telekom.com/api/pcsx/search
		// ?domain=telekom-growthhub.com lists the tenant's ~3,000 positions (pages 1 and 2
		// fetched twice) and /api/pcsx/position_details + the shared legacy detail endpoint
		// return full postings; every /api path on careers.telekom.com answers 403 to
		// plain and header-faked clients alike (all headers, ten probes).
		if !telekomJobPath.MatchString(u.Path) {
			return "", "", "", false
		}
		return "eightfold", "growthhub.telekom.com/telekom-growthhub.com",
			"https://growthhub.telekom.com/careers?domain=telekom-growthhub.com", true
	case "careers.arnoldclark.com":
		// Firefish reads this host's RSS even after a posting page returns 410.
		return "firefish", host, "https://" + host, true
	case "apply.ford.com":
		// Ford's branded entry point serves Oracle's CX_1 site from this pod.
		if fordRecruitingSite.MatchString(u.Path) {
			return "oracle", "efds.fa.em5.oraclecloud.com/CX_1",
				"https://efds.fa.em5.oraclecloud.com/hcmUI/CandidateExperience/en/sites/CX_1", true
		}
	}
	return "", "", "", false
}
