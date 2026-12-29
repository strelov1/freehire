// Package atsdetect detects a supported ATS board (provider + slug) from a page's
// HTML. It is the discovery core of the domain-following harvest: a company's
// careers-page HTML is scanned for the known ATS URL shapes, and the resolved
// board feeds the existing harvest-boards validator. It performs no I/O.
package atsdetect

import (
	"net/url"
	"strings"

	"github.com/strelov1/freehire/internal/ingest/atsboard"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

// casedSlug is a Lever or Ashby slug as the link spells it. Capitals, dots and accented letters
// are part of it (Lever answers "Smile.io" and not "smile.io"), and so are the escapes a name is
// written with: a space ("The%20Browser%20Company"), a dot ("Smile%2Eio") or an accented letter
// ("Caf%C3%A9"). Anything else ends it — another escape, text of another script, or a dot or
// space that closes the link.
const (
	casedSlug = `(?:` + slugLetter + `)(?:(?:\.|%20|%2[Ee]|` + slugChar + `)*(?:` + slugChar + `))?`
	slugChar  = slugLetter + `|[_-]`
	// The escape is a two-byte UTF-8 letter.
	slugLetter = `[\p{Latin}\p{Mn}0-9]|%(?:[Cc][2-9A-Fa-f]|[Dd][0-9A-Fa-f])%[89ABab][0-9A-Fa-f]`
)

// matchers are tried in order, so the first provider listed wins when a page links
// several ATSes. Each regex captures the board's host and path (group 1) and the board
// slug (group 2). Greenhouse has two shapes — the embed script (slug in the `for=` query
// param) and the direct board URL — and the embed is listed first so a `/embed/...` URL
// never falls through to the direct matcher (which would capture the path word "embed").
//
// Every pattern opens with a `(?:^|[^A-Za-z0-9])` boundary: without it, a host is
// matched wherever it appears as a substring, so a look-alike label like
// "evil-boards.greenhouse.io" or "notjobs.lever.co" would satisfy the same regex as
// the real vendor host. The boundary is non-capturing, so it does not shift the capture
// groups' indexes.
var matchers = []struct {
	provider string
	re       *regexp.Regexp
}{
	{"greenhouse", regexp.MustCompile(`(?:^|[^A-Za-z0-9])((?:boards|job-boards)\.greenhouse\.io/embed/job_board(?:/js)?\?for=([a-z0-9][a-z0-9-]*))`)},
	{"greenhouse", regexp.MustCompile(`(?:^|[^A-Za-z0-9])((?:boards|job-boards)\.greenhouse\.io/([a-z0-9][a-z0-9-]*))`)},
	// Lever's EU data residency is a host of its own.
	{"lever", regexp.MustCompile(`(?:^|[^A-Za-z0-9])(jobs\.(?:eu\.)?lever\.co/(` + casedSlug + `))`)},
	{"ashby", regexp.MustCompile(`(?:^|[^A-Za-z0-9])(jobs\.ashbyhq\.com/(` + casedSlug + `))`)},
}

// reserved are path words a direct-URL matcher can capture that are not real board
// slugs (e.g. `boards.greenhouse.io/embed/...` with no `for=` param).
var reserved = map[string]bool{"embed": true}

// selfHosted fingerprints the ATS platforms whose tenants serve from the EMPLOYER's own domain,
// where the board IS that host (jobs.intuit.com, careers.arrive.com) exactly as the ingest
// adapters and their board files store it. Nothing in such a URL names the platform, and the
// page need not link to any ATS host either — so neither atsboard.Recognize nor a scan of the
// page's links can resolve one. The vendor's own bundle in the markup is the only tell.
//
// Each marker is the vendor's product name as it appears in asset paths and inline config, and
// they do not overlap: sampled across the boards already in radancy.yml / phenom.yml / jibe.yml
// / teamtailor.yml, every page carried its own marker and none carried another's. Greenhouse,
// Lever, Ashby, Workable and plain non-ATS careers pages carry none.
var selfHosted = []struct {
	provider string
	marker   *regexp.Regexp
}{
	{"radancy", regexp.MustCompile(`(?i)talentbrew`)},
	{"phenom", regexp.MustCompile(`(?i)phenompeople`)},
	{"jibe", regexp.MustCompile(`(?i)jibeapply`)},
	{"teamtailor", regexp.MustCompile(`(?i)teamtailor`)},
	// Bizneo's career-site bundle, assets.bizneo.com/vite/assets/custom-companies-<hash>.js; a
	// customer's own domain serves the same pages as its bizneo.cloud host (emprego.imancorp.pt).
	// The vendor's other pages load other bundles. Matched by its path, which names the product.
	{"bizneo", regexp.MustCompile(`/vite/assets/custom-companies-[A-Za-z0-9_-]+\.js`)},
}

// vendorDomains are ATS vendors' own domains, which a self-hosted board never sits on. For the
// four fingerprinted vendors that covers both their marketing sites (which naturally carry
// their own marker) and their hosted tenants (URL-derivable without fetching anything).
// eightfold.ai is here for a different reason: an Eightfold tenant is NOT URL-derivable (the
// board is "<host>/<domain>" and the domain key is configured per board, see sources/eightfold.yml),
// so such a host reaches this last resort — and a site that moved to Eightfold off another ATS
// keeps the old vendor's tags for a while. johndeere.eightfold.ai still says "talentbrew" six
// times, which is enough to have it recorded as a radancy board.
var vendorDomains = []string{
	"radancy.com", "talentbrew.com",
	"phenom.com", "phenompeople.com",
	"jibe.com", "jibeapply.com",
	"teamtailor.com",
	// Recruitee's own site names Teamtailor, and a dead tenant on a custom domain is sent there.
	"recruitee.com",
	"bizneo.com", "bizneo.cloud",
	"eightfold.ai",
}

// DetectSelfHosted reports the board for a career site served from the employer's own domain:
// the provider comes from the platform's fingerprint in html, the board is the host the site
// answers on. It is the last resort, after both the URL rules and the page's links have come up
// empty, and it performs no I/O.
func DetectSelfHosted(html, host string) (provider, board string, ok bool) {
	host = strings.TrimPrefix(strings.ToLower(host), "www.")
	if host == "" {
		return "", "", false
	}
	for _, d := range vendorDomains {
		if host == d || strings.HasSuffix(host, "."+d) {
			return "", "", false
		}
	}
	for _, s := range selfHosted {
		if s.marker.MatchString(html) {
			return s.provider, boardHost(html, host), true
		}
	}
	return "", "", false
}

// ogURLRe and ogURLReversedRe capture the page's og:url, which a career site renders as its own
// home. Two patterns because the meta tag's attribute order is a template's choice, and a rule
// that reads only one order silently stops working on the sites that write the other.
var (
	ogURLRe         = regexp.MustCompile(`(?i)<meta[^>]+property=["']og:url["'][^>]+content=["']([^"']+)["']`)
	ogURLReversedRe = regexp.MustCompile(`(?i)<meta[^>]+content=["']([^"']+)["'][^>]+property=["']og:url["']`)
)

// boardHost narrows the board to the host the career site names as its own home, which is not
// always the host it was fetched on: the same site is routinely served under the corporate
// domain as well (www.medius.com/about/careers and career.medius.com are one Teamtailor site),
// and only the dedicated host answers the adapter's /jobs — the corporate one 404s, so a board
// keyed on it is recorded dead while a live one carrying postings is lost.
//
// og:url may narrow DOWNWARD only, to a sub-domain of the fetched host. An og:url off-domain
// belongs to an embedded widget rather than to this employer, and attributing a board to a
// company that does not own it is worse than missing one; an og:url climbing to the apex names
// a host that need not serve the board at all. Whatever the tag says, the host that actually
// answered stays the fallback.
func boardHost(html, host string) string {
	og := ogHost(html)
	if og == "" || !strings.HasSuffix(og, "."+host) {
		return host
	}
	return og
}

// ogHost returns the bare host of the page's og:url, or "" when it names none.
func ogHost(html string) string {
	m := ogURLRe.FindStringSubmatch(html)
	if m == nil {
		m = ogURLReversedRe.FindStringSubmatch(html)
	}
	if m == nil {
		return ""
	}
	u, err := url.Parse(strings.TrimSpace(m[1]))
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}

// AbsURLRe extracts absolute http(s) URLs from arbitrary markup (href/src attributes
// or bare URLs in inline scripts), stopping at the first quote, angle bracket, or
// whitespace. It is Detect's second-tier feed, and is exported so callers that
// scan the same markup for other purposes (e.g. internal/ingest/boardresolve, running the
// full atsboard.Recognize over every URL) share one definition rather than a byte-for-byte
// duplicate.
var AbsURLRe = regexp.MustCompile(`https?://[^\s"'<>)\\]+`)

// Detect returns the first supported ATS board found in html. It first tries the
// ordered slug matchers (whose order encodes provider precedence and covers the
// greenhouse embed shape atsboard.Recognize can't parse), then falls back to scanning every
// absolute URL through atsboard.Recognize — so any board shape it knows is detected on a
// careers page without duplicating its host parsing here. boardURL is the
// link the board was read from: a regional board's region is atsboard.Region(boardURL),
// which the slug alone does not say. ok is false when nothing resolves.
func Detect(html string) (provider, slug, boardURL string, ok bool) {
	for _, m := range matchers {
		for _, sub := range m.re.FindAllStringSubmatch(html, -1) {
			if s, err := url.PathUnescape(sub[2]); err == nil && !reserved[s] {
				return m.provider, s, "https://" + sub[1], true
			}
		}
	}
	for _, u := range AbsURLRe.FindAllString(html, -1) {
		if p, b, canonical, ok := atsboard.Recognize(u); ok {
			return p, b, canonical, true
		}
	}
	return "", "", "", false
}
