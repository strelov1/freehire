package atsboard

import (
	"net/url"
	"strings"

	"github.com/strelov1/freehire/internal/platform/regexp"
)

var fordRecruitingSite = regexp.MustCompile(`^/(?i:[a-z_-]+/sites)/CX_1(?:/|$)`)

// btJobPath is BT Group's posting path on its careers host: "[/tenant]/job/<slug>/<id>",
// the numeric posting id last, optionally suffixed with a locale ("-en_GB"). The tenant
// segment is one of the group's brands (BT, BTGroup, EE, Openreach) or absent — the
// platform's tenant-less spelling its sitemap also lists. The slug may carry parentheses,
// commas and non-ASCII characters, so it is matched escaped.
var btJobPath = regexp.MustCompile(`^/(?:(?i:[a-z0-9-]+)/)?job/(?i:[a-z0-9._%~&'+-]+)/(?i:[0-9]{4,}(?:-[a-z]{2}_[a-z]{2})?)/?$`)

// telekomJobPath is Deutsche Telekom's posting path on its careers host:
// "/<lang>/jobs/<slug>-<id>" with the numeric posting id last. The locale segment is
// spelled en or de — anything else is not a link the site serves.
var telekomJobPath = regexp.MustCompile(`^/(?:en|de)/jobs/[a-z0-9-]+-[0-9]{10,}$`)

// matrixcareVanityJobPath is MatrixCare's posting path on its vanity candidate-connection
// portal: "/job/<slug>-<numeric posting id>". The slug may carry word characters; the
// numeric id last is what the path is matched on.
var matrixcareVanityJobPath = regexp.MustCompile(`^/job/[a-z0-9-]+-[0-9]{4,}$`)

// pharmaTempJobPath is the same posting path on the AgileOne | Merck storefront, whose slugs
// also keep a title's dots ("sr.-specialist-...").
var pharmaTempJobPath = regexp.MustCompile(`^/job/[a-z0-9.-]+-[0-9]{4,}$`)

// recognizeCustomCareerHost covers verified employer domains whose job pages
// may be unreachable even while the corresponding board's feed is available.
func recognizeCustomCareerHost(u *url.URL) (source, board, canonical string, ok bool) {
	if u.User != nil || (u.Port() != "" && u.Port() != "443") {
		return "", "", "", false
	}
	switch host := strings.ToLower(u.Hostname()); host {
	case "jobs.bt.com":
		// BT Group's careers site is a custom-domain SAP SuccessFactors recruiting-marketing
		// (RMK) hub for the group's brands (BT, BTGroup, EE, Openreach; asset id 44ea18da on
		// rmkcdn.successfactors.com). The successfactors ingest adapter already reads such
		// sites: its board is the careers host, its listing is the site's job_sitemap.xml and
		// its details are the pages' schema.org JobPosting microdata. Verified live
		// 2026-12-04: GET https://jobs.bt.com/job_sitemap.xml lists the whole board (~150
		// postings across the four tenants), and posting pages (both the /BT/job/<slug>/<id>
		// and the submitted /BT/job/<slug>/<id>-en_GB spelling) return 200 carrying the
		// JobPosting itemtype; sfJobID reads the numeric id from either spelling. Non-posting
		// pages on the host (the /search-jobs listing, the bare host) are declined, and the
		// mapping covers no other host.
		if !btJobPath.MatchString(u.Path) {
			return "", "", "", false
		}
		return "successfactors", host, "https://" + host, true
	case "careers.telekom.com":
		// Deutsche Telekom's careers site is a vanity Eightfold AI host: the page names its
		// platform (job_source "eightfold") and the tenant domain telekom-growthhub.com is
		// spelled in every apply URL. The careers host's edge proxy (which serves the pages
		// fine) 403s every /api path, and sources/eightfold.go paths every request at the
		// board's host, so the board cannot be spelled with the careers host. It is spelled
		// with the vendor host instead — the spelling the generic eightfold.ai recognizer
		// gives the same tenant, so both links collapse to ONE board and a second submission
		// cannot mint a duplicate. Verified live 2026-12-04: telekom-growthhub.eightfold.ai and
		// the tenant's own API host growthhub.telekom.com answer /api/pcsx/search
		// ?domain=telekom-growthhub.com with the same positions, and /api/pcsx/position_details
		// returns full postings on both.
		if !telekomJobPath.MatchString(u.Path) {
			return "", "", "", false
		}
		return "eightfold", "telekom-growthhub.eightfold.ai/telekom-growthhub.com",
			"https://telekom-growthhub.eightfold.ai/careers?domain=telekom-growthhub.com", true
	case "careers.arnoldclark.com":
		// Firefish reads this host's RSS even after a posting page returns 410.
		return "firefish", host, "https://" + host, true
	case "matrixcarejobs.agscandidateconnection.com":
		// MatrixCare's jobs site is a vanity candidate-connection storefront (ApostropheCMS
		// pages behind an AR/Prisma WAAS that refuses plain clients) replicating the tenant's
		// postings from WorkLLama: the pages' ids are the WorkLLama jobPostingIds and the
		// pages' LD+JSON names the tenant host matrixcare.workllama.com. The workllama ingest
		// adapter reads the tenant by its company code on the shared API host, so the board is
		// spelled with the SPA's own subdomain — the spelling the tenant's own portal links
		// carry, so a vanity link and the crawled board collapse to ONE row. Verified live
		// 2026-12-07: the anon API lists the tenant's 14 postings and the detail endpoint
		// answers, both on the shared hiring.workllama.com host; the canonical
		// /atsuser/jobdetails/<id> answers 200 (the trailing slug is decoration — a wrong one
		// answers 200 too). Non-posting pages (the bare host, /search-jobs) and the domain's
		// other tenant portals are declined: none is verified, and a wrong board is the
		// expensive direction.
		if !matrixcareVanityJobPath.MatchString(u.Path) {
			return "", "", "", false
		}
		id := u.Path[strings.LastIndexByte(u.Path, '-')+1:]
		return "workllama", "matrixcare",
			"https://matrixcare.workllama.com/atsuser/jobdetails/" + id, true
	case "pharmatempjobs.workllama.com":
		// AgileOne's storefront for its Merck contract roles. Each posting links to the portal
		// agileonepharma.workllama.com, which serves company code MERCK; ids are the same on
		// both. Verified live 2026-12-23. Non-posting pages are declined, as above.
		if !pharmaTempJobPath.MatchString(u.Path) {
			return "", "", "", false
		}
		id := u.Path[strings.LastIndexByte(u.Path, '-')+1:]
		return "workllama", "agileonepharma/merck",
			"https://agileonepharma.workllama.com/atsuser/jobdetails/" + id, true
	case "apply.ford.com":
		// Ford's branded entry point serves Oracle's CX_1 site from this pod.
		if fordRecruitingSite.MatchString(u.Path) {
			return "oracle", "efds.fa.em5.oraclecloud.com/CX_1",
				"https://efds.fa.em5.oraclecloud.com/hcmUI/CandidateExperience/en/sites/CX_1", true
		}
	}
	return "", "", "", false
}
