package main

import (
	"slices"
	"time"

	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/platform/db"
)

// unsignalledSources carry no close signal at all: no re-crawl that could stop seeing
// them, no change feed, and a stored URL that is a container outliving the vacancy rather
// than its own page, so a probe can never reach a death verdict. Only telegram qualifies:
// its URL is usually the Telegram post, which stays live after the job is filled, and an
// apply link it names is mostly LinkedIn, which answers a bot with a login wall.
//
// This one list is both the probe exclusion and the age-close set, so a source can never
// be dropped from the probe without something else taking over its closes. Two paths reach
// a posting that relays another site's link anyway: unsignalledPass routes a LinkedIn or
// Workday posting URL to that host's paced pass, and a posting whose native twin row has
// been closed on evidence is closed with it (CloseRelayedPostingsOfClosedTwin). The age
// rule stays every one of them's backstop.
var unsignalledSources = []string{"telegram"}

// unsignalledPass names the paced pass that can judge an unsignalledSource posting by its
// stored URL, or "" when none can (a t.me post, an unknown host) and only age closes it.
// The plain GET probe is deliberately not used: Workday, Ashby and other SPA hosts answer
// it with a JS shell that Classify reads as expired.
func unsignalledPass(rawURL string) string {
	switch {
	case sources.LinkedInPostingID(rawURL) != "":
		return "linkedin"
	case workdayJobAPI(rawURL) != "":
		return "workday"
	}
	return ""
}

// routeUnsignalled returns the orphans the plain GET probe judges and adds every
// unsignalledSource posting unsignalledPass can judge to that pass's queue in paced, so it
// shares the host's pace and per-run budget. The rest are dropped: only age closes them.
func routeUnsignalled(rows []db.SelectOrphanLivenessCandidatesRow, paced map[string][]candidate) (orphans []db.SelectOrphanLivenessCandidatesRow, routed int) {
	for _, r := range rows {
		if !slices.Contains(unsignalledSources, r.Source) {
			orphans = append(orphans, r)
		} else if pass := unsignalledPass(r.URL); pass != "" {
			paced[pass] = append(paced[pass], orphanCandidate(r))
			routed++
		}
	}
	return orphans, routed
}

// expiryWindow is how old an unsignalledSource posting must be before it is presumed
// filled. Generous on purpose: this is the only close that rests on a guess, so it takes
// the same under-closing bias as the probe.
const expiryWindow = 45 * 24 * time.Hour
