package atsapply

import (
	"fmt"
	"net/url"
	"strings"
)

// addressing is how a platform names a control on its application form, and therefore
// which attribute selects it. One setting, not two: if the scan and the fill disagreed,
// every field would resolve and the plan would look complete, yet no control would be found
// at the last step, after model spend and candidate approval.
type addressing int

const (
	// byID identifies a control by its `id`. Greenhouse names every one of them.
	byID addressing = iota
	// byName identifies a control by its `name`. Lever's inputs carry no id.
	byName
)

// formLayout is what this package needs to know about one platform's application page,
// each value read off a real posting.
//
// A table rather than heuristics, deliberately: guessing the form ("most inputs") or the
// button ("text says Apply") already parked every Greenhouse posting once. A submit click
// cannot be withdrawn, so what drives one is measured.
type formLayout struct {
	// formSelector is the bare element id (no '#') the application form renders under;
	// renderedHTML waits on it as a chromedp.ID selector and the DOM scan finds it by id.
	formSelector string
	// submitSelector is the CSS selector for the button a PERSON clicks. On Lever that is
	// #btn-submit, whose own JS runs the invisible hCaptcha and then clicks the hidden
	// #hcaptchaSubmitBtn. Driving the hidden button directly would bypass the page's own
	// submission logic.
	submitSelector string
	// addressBy is how a control on this platform is named, and so how it is selected.
	addressBy addressing
	// host and euHost are the platform's own job-board hosts, and pagePath the form page's
	// path on them, a format taking the board then the posting id. formURL builds the page
	// from these and the posting's board-namespaced id, never from the stored posting URL.
	host, euHost, pagePath string
	// idsInQuery is set when pagePath carries the board and posting id as query values
	// rather than path segments, which decides how they are escaped.
	idsInQuery bool
}

// formURL is the page this platform's application form is on, built from the posting's
// board-namespaced id ("board:id", see externalid.Namespace) on the platform's own host.
//
// Never from the posting URL itself: for Greenhouse that is the board API's absolute_url,
// which an employer can point at any site of their own, and the worker's browser would follow
// it (and its redirects) into whatever network the worker runs in. Even the Greenhouse-hosted
// posting page is not safe to open, since it 302s to that same employer site; the embed page
// serves the identical form and does not redirect.
//
// The posting URL only picks between the platform's two regional hosts, both fixed here, as
// internal/ingest/applyform's fetchers do. The board and posting id are escaped for where
// pagePath puts them, so neither can leave its segment or query value.
func (l formLayout) formURL(externalID, postingURL string) (string, error) {
	board, posting, ok := strings.Cut(externalID, ":")
	if !ok {
		return "", fmt.Errorf("atsapply: external id %q is not a board:posting pair", externalID)
	}
	escape := url.PathEscape
	if l.idsInQuery {
		escape = url.QueryEscape
	}
	ids := make([]any, 0, 2)
	for _, id := range []string{board, posting} {
		id = unescapeID(id)
		if id == "" || id == "." || id == ".." {
			return "", fmt.Errorf("atsapply: external id %q is not a board:posting pair", externalID)
		}
		ids = append(ids, escape(id))
	}
	host := l.host
	if u, err := url.Parse(postingURL); err == nil && l.euHost != "" && u.Hostname() == l.euHost {
		host = l.euHost
	}
	return "https://" + host + fmt.Sprintf(l.pagePath, ids...), nil
}

// unescapeID undoes the percent-encoding a board name may be stored with: names from the
// board file are already encoded for a URL path ("stony%20creek%20homes"), while names taken
// from a job link's path are decoded ("1840&Company"). Escaping the decoded form serves both
// without encoding a name twice. A name that is not valid encoding is taken literally.
func unescapeID(id string) string {
	decoded, err := url.PathUnescape(id)
	if err != nil {
		return id
	}
	return decoded
}

// layouts is every platform this package can drive a browser against. Submit and the
// preview pass consult it to decide whether to launch a browser, and fillProviders must
// agree with it (a test asserts the containment). The form id is repeated per platform
// rather than shared because the next platform will not share it.
var layouts = map[string]formLayout{
	"greenhouse": {
		formSelector: "application-form", submitSelector: "#submit_app", addressBy: byID,
		host: "job-boards.greenhouse.io", euHost: "job-boards.eu.greenhouse.io", pagePath: "/embed/job_app?for=%s&token=%s",
		idsInQuery: true,
	},
	// Lever renders the posting and its form on two pages; the form is the posting plus /apply.
	"lever": {
		formSelector: "application-form", submitSelector: "#btn-submit", addressBy: byName,
		host: "jobs.lever.co", euHost: "jobs.eu.lever.co", pagePath: "/%s/%s/apply",
	},
}

// layoutFor returns the platform's page description, or false when it cannot be driven.
func layoutFor(provider string) (formLayout, bool) {
	l, ok := layouts[provider]
	return l, ok
}
