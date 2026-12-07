package atsboard

import (
	"net/url"
	"path"
	"strings"

	"golang.org/x/net/publicsuffix"

	"github.com/strelov1/freehire/internal/platform/regexp"
)

// Recognize parses a pasted job link into the company board it belongs to: the source
// (ATS provider), the board slug, and the canonical URL to store. ok=false when the host is
// not a supported ATS or the URL carries no board segment/label.
func Recognize(rawURL string) (source, board, canonical string, ok bool) {
	source, board, canonical, ok = recognize(rawURL)
	// Braces are never part of a real board id (RFC 3986 does not allow them unescaped), but a
	// JS or mustache template a careers page carries verbatim (`/${ghSlug}`, `/{{slug}}`) has them.
	if ok && strings.ContainsAny(board, "{}") {
		return "", "", "", false
	}
	return source, board, canonical, ok
}

func recognize(rawURL string) (source, board, canonical string, ok bool) {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", "", "", false
	}
	host := hostname(u)
	if source, board, canonical, found := recognizeCustomCareerHost(u); found {
		return source, board, canonical, true
	}
	if noBoardHosts[host] {
		return "", "", "", false
	}
	if src, board, canonical, ok := recognizeAPI(u, host); ok {
		return src, board, canonical, true
	}
	src, mode, apex, known := matchHost(host)
	if !known {
		return "", "", "", false
	}

	if recognize := modeRecognizers[mode]; recognize != nil {
		return recognize(u, host, src, mode, apex)
	}
	// A mode with no entry in modeRecognizers is a mode nobody has decided how to read, so
	// there is nothing to read it as. modePath and modePathNumeric used to be served by an
	// implicit tail after the old switch on mode, which silently made the first-path-segment rule
	// the fallback for every mode ADDED LATER too: a new platform that keeps its board
	// anywhere but the first path segment would have had whatever its URL leads with
	// taken as the tenant — a board that does not exist, which the contribution flow
	// records and pays for (see the package doc). Declining is the fail-safe reading:
	// the link is simply not recognized, which is what an unsupported host already gets.
	return "", "", "", false
}

// modeRecognizers reads a URL by the extraction mode its host's entry names.
var modeRecognizers = map[string]func(u *url.URL, host, src, mode, apex string) (source, board, canonical string, ok bool){
	modeSubdomain:           recognizeSubdomainHost,
	modeSubdomainChain:      recognizeSubdomainHost,
	modeHost:                recognizeSubdomainHost,
	modeHostPath:            recognizeHostPath,
	modeHostTenantBoard:     recognizeHostTenantBoard,
	modeHostCareers:         recognizeHostCareers,
	modeQuery:               recognizeQuery,
	modePathPattern:         recognizePathPattern,
	modeQueryPair:           recognizeQueryPair,
	modeBrassring:           recognizeBrassring,
	modeBullhorn:            recognizeBullhorn,
	modeByteDance:           recognizeByteDance,
	modePathLocalePair:      recognizePathLocalePair,
	modePathPair:            recognizePathPair,
	modePathPortal:          recognizePathPortal,
	modeICIMS:               recognizeICIMS,
	modePathLocale:          recognizePathLocale,
	modeHostSite:            recognizeHostSite,
	modeAllowedFirstSegment: recognizeAllowedFirstSegment,
	modeTenantHost:          recognizeTenantHost,
	modeKeyedSegment:        recognizeKeyedSegment,
	modePathJob:             recognizePathJob,
	modeNjoyn:               recognizeNjoyn,
	modeEncodedCareers:      recognizeEncodedCareers,
	modePath:                recognizePath,
	modePathNumeric:         recognizePath,
}

// recognizeSubdomainHost reads a URL on a host whose entry uses modeSubdomain,
// modeSubdomainChain or modeHost.
func recognizeSubdomainHost(u *url.URL, host, src, mode, apex string) (source, board, canonical string, ok bool) {
	// The vendor's own product host must not be read as a tenant, regardless of which of
	// the three modes matched: all three derive the board from host's leftmost DNS label
	// (bare, chained, or as the whole host), and a platform label like "app" or "help" sits
	// in that exact position for a subdomain tenant just as much as for a bare-host one —
	// e.g. app.recruitee.com and help.bamboohr.com are the vendor's own login/support hosts,
	// not a company named "app" or "help".
	if platformHost(host, apex) {
		return "", "", "", false
	}
	switch mode {
	case modeSubdomain:
		board = subdomainLabel(host, apex)
	case modeSubdomainChain:
		board = subdomainChain(host, apex)
	default:
		board = host // the whole careers host is the tenant identity
	}
	if board == "" {
		return "", "", "", false // bare apex, no tenant label
	}
	// The board IS the host, so the canonical URL is the bare host — collapsing a vacancy
	// URL and the board listing to one board.
	u.RawQuery, u.Fragment, u.Path = "", "", ""
	return src, board, u.String(), true
}

// recognizeHostPath reads a URL on a host whose entry uses modeHostPath.
func recognizeHostPath(u *url.URL, host, src, mode, apex string) (source, board, canonical string, ok bool) {
	// Workday: board = "<host>/<site>" where site is the first path segment (case-preserved,
	// as the ingest stores it). Workday's public URL may prefix the site with an xx-XX locale
	// the CXS API omits (host/en-US/<site>), so skip a leading locale — a locale-prefixed URL
	// and a bare one resolve to the same board. A URL carrying ONLY a locale (host/en-US, itself
	// a 404 landing) has no derivable site and is left unrecognized rather than taken as a false
	// "en-US" board. Canonical strips to scheme://host/site.
	site := workdaySite(u)
	// A Workday per-job URL can reach us with no site at all (host/job/... or
	// host/details/...), and those segments are the POSTING, never a career site. Taking one
	// as the site yields "<host>/job" — a board that does not exist but looks new, so the
	// contribution flow records and pays for it.
	if site == "" || site == "job" || site == "details" {
		return "", "", "", false // bare host, locale-only, or a per-job path with no site
	}
	u.RawQuery, u.Fragment = "", ""
	u.Path = "/" + site
	return src, host + "/" + site, u.String(), true
}

// recognizeHostTenantBoard reads a URL on a host whose entry uses modeHostTenantBoard.
func recognizeHostTenantBoard(u *url.URL, host, src, mode, apex string) (source, board, canonical string, ok bool) {
	// UKG: <host>/<tenant>/JobBoard/<guid>/… → board "<host>/<tenant>/<guid>". The literal
	// "JobBoard" segment between the two is what proves the URL names a board at all; without
	// it the path is some other part of the tenant's site (a login, an OpportunityDetail
	// shortlink) and there is no guid to take. Declining is the only safe reading — the
	// tenant alone is a board id the adapter rejects, and a rejected board still costs a
	// contribution row and a crawl slot.
	tenant, guid, ok := ukgTenantBoard(u)
	if !ok {
		return "", "", "", false
	}
	// Lower-cased: UKG answers either spelling (verified live against a real tenant, upper and
	// lower, both 200) and every board in the catalogue is stored lower-case, so keeping a
	// link's own casing would file a board we already crawl as a new one. This is the opposite
	// of Workday above, whose site segment is a human-chosen name the ingest stores verbatim.
	board = strings.ToLower(host + "/" + tenant + "/" + guid)
	u.RawQuery, u.Fragment = "", ""
	u.Path = "/" + tenant + "/JobBoard/" + guid
	return src, board, u.String(), true
}

// recognizeHostCareers reads a URL on a host whose entry uses modeHostCareers.
func recognizeHostCareers(u *url.URL, host, src, mode, apex string) (source, board, canonical string, ok bool) {
	// UKG Ready: <host>/ta/<tenant>.careers[?ShowJob=…] → board "<host>/<tenant>". Lower-cased
	// because tenant ids are case-insensitive at the platform and ukgready.yml holds them
	// lower-case, so keeping a link's own spelling would file a board we already crawl as new.
	tenant, ok := ukgReadyTenant(u)
	if !ok {
		return "", "", "", false
	}
	u.RawQuery, u.Fragment = "", ""
	u.Path = "/ta/" + tenant + ".careers"
	return src, host + "/" + tenant, u.String(), true
}

// recognizeQuery reads a URL on a host whose entry uses modeQuery.
func recognizeQuery(u *url.URL, host, src, mode, apex string) (source, board, canonical string, ok bool) {
	// Paycor: the board is a query parameter, and the canonical is the board's own listing —
	// so a posting and the career home collapse to one. Lower-cased by default for the same
	// reason as UKG Ready: the platform serves either spelling of the hex client id and
	// paycor.yml holds it lower-case.
	q, configured := queryBoards[apex]
	if !configured || q.boardPattern == nil {
		return "", "", "", false
	}
	if q.pathPrefix != "" && !strings.HasPrefix(strings.ToLower(path.Clean(u.Path)+"/"), q.pathPrefix) {
		return "", "", "", false // a page outside the career center (a login) names no board
	}
	value := u.Query().Get(q.param)
	if !q.keepCase {
		value = strings.ToLower(value)
	}
	// The pattern rejects an absent or empty parameter along with a malformed one, so a link
	// on the host that names no board is declined rather than turned into one.
	if !q.boardPattern.MatchString(value) {
		if q.altParam == "" || q.altPattern == nil {
			return "", "", "", false
		}
		m := q.altPattern.FindStringSubmatch(strings.ToLower(u.Query().Get(q.altParam)))
		if len(m) < 2 || !q.boardPattern.MatchString(m[1]) {
			return "", "", "", false
		}
		value = m[1]
	}
	board = value
	if q.tenantHost {
		if platformHost(host, apex) || subdomainLabel(host, apex) == "" {
			return "", "", "", false // vendor host, bare apex, or deeper than one tenant label
		}
		board = host + "/" + value
	}
	query := url.Values{q.param: {value}}
	for k, v := range q.listingQuery {
		query[k] = v
	}
	u.Fragment = ""
	u.Path, u.RawPath = q.listingPath, ""
	u.RawQuery = query.Encode()
	return src, board, u.String(), true
}

// recognizeAPI resolves a URL on an ATS's own API host, where the board is the segment right
// after the entry's fixed path prefix. The canonical collapses to that prefix + board, so every
// query-parametered variant of the same API call maps to one board.
func recognizeAPI(u *url.URL, host string) (source, board, canonical string, ok bool) {
	for _, a := range apiBoards {
		if host != a.host {
			continue
		}
		// The prefix matches in any case: an embed spells the path however its author typed it,
		// and these hosts route case-blind.
		path := strings.Trim(u.Path, "/")
		if len(path) <= len(a.prefix) || !strings.EqualFold(path[:len(a.prefix)+1], a.prefix+"/") {
			return "", "", "", false
		}
		rest := path[len(a.prefix)+1:]
		if board, _, _ = strings.Cut(rest, "/"); board == "" {
			return "", "", "", false
		}
		u.RawQuery, u.Fragment = "", ""
		u.Path = "/" + a.prefix + "/" + board
		return a.source, board, u.String(), true
	}
	return "", "", "", false
}

// matchHost returns the ATS entry for a host. path/subdomain entries match the host exactly or
// as a subdomain of the entry host (the returned apex). A host entry keys on a domain LABEL
// (e.g. "zohorecruit") and matches a host containing ".<label>." whose remainder is exactly an
// ICANN public suffix — a tenant subdomain on a real regional TLD (<tenant>.zohorecruit.eu/
// .com/.com.au); a look-alike on a foreign domain (acme.zohorecruit.attacker.example) or a
// private suffix (acme.zohorecruit.github.io) is declined. The check validates the suffix, not
// ownership of the vendor's domain under it. The bare apex ("zohorecruit.com") does not match,
// so it is never taken as a board.
func matchHost(host string) (source, mode, apex string, ok bool) {
	for _, a := range atsBoards {
		if a.mode == modeHost {
			// A bare vendor name matches under any TLD (<tenant>.factorial.<tld>); a dotted one is
			// a fixed apex (bizneo.cloud), so the vendor's other domains stay unmatched.
			if strings.Contains(a.host, ".") {
				if strings.HasSuffix(host, "."+a.host) {
					return a.source, a.mode, a.host, true
				}
				continue
			}
			if _, tld, found := strings.Cut(host, "."+a.host+"."); found && isICANNSuffix(tld) {
				return a.source, a.mode, a.host, true
			}
			continue
		}
		if host == a.host || strings.HasSuffix(host, "."+a.host) {
			return a.source, a.mode, a.host, true
		}
	}
	return "", "", "", false
}

// isICANNSuffix reports whether s is exactly an ICANN-managed public suffix (com, com.au),
// not a private one (github.io) and not a registrable domain beneath a suffix.
func isICANNSuffix(s string) bool {
	ps, icann := publicsuffix.PublicSuffix(s)
	return icann && ps == s
}

// icimsBoardFromHost derives an iCIMS board from a *.icims.com host, mirroring the ingest
// adapter's own icimsVanity/icimsHost split: the classic two-label "careers-<slug>.icims.com"
// shape (the platform's own default hostname) folds to the bare slug, matching how icims.yml
// already stores most boards; any other *.icims.com host — including one that merely LOOKS like
// the classic shape but doesn't carry the "careers-" prefix (e.g. uscareers-lennox.icims.com,
// a client's own vanity choice) — is itself the board, kept whole. Returns "" for the bare apex
// or a host outside icims.com entirely.
func icimsBoardFromHost(host string) string {
	if !strings.HasSuffix(host, ".icims.com") {
		return ""
	}
	label := strings.TrimSuffix(host, ".icims.com")
	if slug, ok := strings.CutPrefix(label, "careers-"); ok && slug != "" && !strings.Contains(label, ".") {
		return slug
	}
	return host
}

// subdomainChain returns every DNS label of host under apex:
// "thefjx.global.huntflow.io","huntflow.io" → "thefjx.global"; "huntflow.io",… → "" (no tenant).
func subdomainChain(host, apex string) string {
	sub := strings.TrimSuffix(host, "."+apex)
	if sub == host {
		return ""
	}
	return sub
}

// subdomainLabel returns the leftmost DNS label of host under apex:
// "acme.recruitee.com","recruitee.com" → "acme"; "recruitee.com",… → "" (no tenant).
//
// A remainder with more than one label yields NO board, deliberately. These adapters crawl
// "<board>.<apex>", so a regional or nested host like "uk-ext.eu.csod.com" has no such form —
// taking "uk-ext" names a host that does not exist. That is the expensive direction: the
// contribution flow pays for a board it believes is new. Where a platform genuinely nests a
// tenant under an instance, the entry uses subdomainchain and keeps every label.
func subdomainLabel(host, apex string) string {
	sub := subdomainChain(host, apex)
	if strings.Contains(sub, ".") {
		return ""
	}
	return sub
}

var (
	postingUUID   = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	postingNumber = regexp.MustCompile(`^[0-9]+$`)
	// smartrecruitersBareID is a SmartRecruiters posting segment carrying the numeric id alone,
	// as long as smartrecruitersPosting's numeric form. A one-click /publication/<uuid> segment
	// is a different identifier and stays unread.
	smartrecruitersBareID = regexp.MustCompile(`^[0-9]{6,}$`)
)

// PostingID returns the posting id a job URL carries in the platform's own id space — the
// value the ingest adapter stores as external_id — or "" when the URL names none. source is the
// provider key Recognize returned for rawURL; a provider outside this table yields "".
//
// Only the platforms whose URL states the id where the adapter reads it are listed. A harvest
// uses it as evidence that a board carries a given posting (a seed's expect_id), so an id read
// from anywhere but the adapter's own position would vouch for the wrong thing.
func PostingID(source, rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	switch source {
	case "ashby", "lever":
		if len(parts) >= 2 && postingUUID.MatchString(parts[1]) {
			return parts[1]
		}
	case "greenhouse":
		if len(parts) >= 3 && parts[1] == "jobs" && postingNumber.MatchString(parts[2]) {
			return parts[2]
		}
		if id := u.Query().Get("token"); postingNumber.MatchString(id) {
			return id
		}
	case "smartrecruiters":
		// The posting segment leads with the id the adapter stores (a number or a UUID), the
		// title slug after the hyphen. The slug is never read: a slug that merely ends in a
		// sibling's id (boardcoverage's segmentEndsWithID case) would vouch for the wrong row.
		if n := len(parts); n >= 2 {
			// The UUID spelling carries hyphens of its own, so the id is matched, not Cut.
			if seg := parts[n-1]; smartrecruitersPosting.MatchString(seg) {
				return strings.TrimSuffix(seg[:smartrecruitersPosting.FindStringIndex(seg)[1]], "-")
			} else if smartrecruitersBareID.MatchString(seg) {
				// A link may name the posting by its numeric id alone, with no slug.
				return seg
			}
		}
	case "teamtailor":
		// <board>/jobs/<numeric id>[-<title slug>], the id the adapter reads with ttJobID.
		if n := len(parts); n >= 2 && parts[n-2] == "jobs" {
			if id, _, _ := strings.Cut(parts[n-1], "-"); postingNumber.MatchString(id) {
				return id
			}
		}
	}
	return ""
}
