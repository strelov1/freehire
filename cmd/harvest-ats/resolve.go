package main

import (
	"net/url"
	"strings"

	"github.com/strelov1/freehire/internal/ingest/atsboard"
	"github.com/strelov1/freehire/internal/ingest/atsdetect"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

// careerPaths are the common careers/jobs locations probed on a company site, in
// addition to the homepage and a careers link discovered on it.
var careerPaths = []string{"/careers", "/jobs", "/career", "/vacancies", "/employment", "/about/careers", "/join-us"}

// careerHostPrefixes are separate careers-host guesses tried once the site's own
// pages reveal no board — universities and large orgs commonly run recruitment on
// a dedicated host (jobs.<domain>, careers.<domain>) not linked from the homepage.
var careerHostPrefixes = []string{"careers", "jobs", "hr"}

// anchorRe extracts (href, inner-text) from each <a> tag (case-insensitive, dotall
// so the text may span lines). Both quote styles are accepted — some sites write
// href='...'.
var anchorRe = regexp.MustCompile(`(?is)<a\b[^>]*\bhref=["']([^"']*)["'][^>]*>(.*?)</a>`)

// careersLink returns the first anchor on a homepage that points at a careers/jobs
// page — matched on either the href or the link text containing "career"/"job" —
// resolved to an absolute URL against base. It returns "" when none is found.
func careersLink(html, base string) string {
	return firstLink(html, base, looksCareers)
}

// deeperLink returns the first anchor on a careers page that points one level deeper
// into the recruitment section (a vacancy listing / apply / open-positions page),
// where the ATS board is often linked instead of on the careers landing page.
func deeperLink(html, base string) string {
	return firstLink(html, base, deepRe.MatchString)
}

// firstLink returns the first anchor whose lowercased href or text satisfies match,
// resolved to an absolute URL against base, or "" when none does.
func firstLink(html, base string, match func(string) bool) string {
	b, err := url.Parse(base)
	if err != nil {
		return ""
	}
	for _, m := range anchorRe.FindAllStringSubmatch(html, -1) {
		href, text := m[1], strings.ToLower(stripTags(m[2]))
		if match(strings.ToLower(href)) || match(text) {
			if ref, err := url.Parse(href); err == nil {
				return b.ResolveReference(ref).String()
			}
		}
	}
	return ""
}

func looksCareers(s string) bool {
	return strings.Contains(s, "career") || strings.Contains(s, "job")
}

// deepRe matches the link words a careers landing page uses to reach its live
// vacancy listing (the page that actually embeds the ATS board).
var deepRe = regexp.MustCompile(`(?i)(vacan|opening|apply|position|current-|search.?job|job.?search|opportunit)`)

// careerHosts derives dedicated careers-host guesses (jobs.<domain>, careers.<domain>)
// from a site's base URL, dropping a leading "www." so the prefix lands on the apex.
func careerHosts(base string) []string {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" {
		return nil
	}
	domain := strings.TrimPrefix(u.Hostname(), "www.")
	out := make([]string, 0, len(careerHostPrefixes))
	for _, p := range careerHostPrefixes {
		out = append(out, u.Scheme+"://"+p+"."+domain)
	}
	return out
}

var tagRe = regexp.MustCompile(`<[^>]*>`)

func stripTags(s string) string { return tagRe.ReplaceAllString(s, "") }

// fetchFunc fetches a URL's body, or returns an error. Injected so resolve is
// testable without network.
type fetchFunc func(string) (string, error)

// resolve follows a company website to its ATS board: it fetches the homepage and
// a small fixed set of careers/jobs pages (plus a careers link found on the
// homepage), runs atsdetect on each, and returns the first board found. A fetch
// error on any single page is ignored (best-effort); ok is false when no page
// yields a board.
func resolve(website string, fetch fetchFunc) (hit, bool) {
	base := strings.TrimRight(strings.TrimSpace(website), "/")
	if base == "" {
		return hit{}, false
	}

	home, err := fetch(base)
	if err != nil {
		// Homepage unreachable: the careers paths live on the same host, so probing them only
		// burns timeouts. Give up on this company.
		return hit{}, false
	}
	if h, ok := detectBoard(home, base); ok {
		return h, true
	}

	seen := map[string]bool{base: true}
	var candidates []string
	for _, path := range careerPaths {
		candidates = append(candidates, base+path)
	}
	candidates = append(candidates, careerHosts(base)...)
	if link := careersLink(home, base); link != "" {
		candidates = append(candidates, link)
	}

	for _, u := range candidates {
		if seen[u] {
			continue
		}
		seen[u] = true
		html, err := fetch(u)
		if err != nil {
			continue
		}
		if h, ok := detectBoard(html, u); ok {
			return h, true
		}
		// One deeper hop: a careers landing page often links to the live vacancy
		// listing (which embeds the board) rather than the board itself.
		if link := deeperLink(html, u); link != "" && !seen[link] {
			seen[link] = true
			if dh, err := fetch(link); err == nil {
				if h, ok := detectBoard(dh, link); ok {
					return h, true
				}
			}
		}
	}
	return hit{}, false
}

// detectBoard finds the ATS board a fetched page belongs to. It first runs the URL-shape scan;
// only when that comes up empty does it ask whether the page IS a board. Radancy, Phenom, Jibe
// and Teamtailor tenants serve from the employer's own domain and link to no ATS host, so the
// vendor's bundle is the only tell, and the careers host itself is the board (how those
// adapters key jobs.external_id).
//
// The order matters: a careers site that merely embeds another ATS must resolve to that board.
func detectBoard(html, pageURL string) (hit, bool) {
	if p, s, boardURL, ok := atsdetect.Detect(html); ok {
		return hit{provider: p, region: atsboard.Region(boardURL), slug: s}, true
	}
	u, err := url.Parse(pageURL)
	if err != nil {
		return hit{}, false
	}
	p, board, ok := atsdetect.DetectSelfHosted(html, u.Hostname())
	return hit{provider: p, slug: board}, ok
}
