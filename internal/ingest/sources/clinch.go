package sources

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"golang.org/x/net/html"

	"github.com/strelov1/freehire/internal/dict/location"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

// clinch adapts ClinchTalent / career-pages.com career sites (e.g. careers.withwaymo.com).
// The board is the career-site host. Detail pages sit behind a RATE-BASED AWS-WAF "challenge"
// action: a cold IP is served a handful of clean pages before the WAF flips to a 202 challenge
// (marked "x-amzn-waf-action: challenge") and holds a long per-IP penalty. The sitemap
// supplies posting identity and fallback metadata even when details are blocked:
//
//	/jobs/{title-words}-{city}-{state}-{country}[-{uuid}]
//
// Explicit detail metadata wins; title and location fall back to the slug (clinchSplitSlug).
// Descriptions hydrate best-effort from each detail page (div.job-description) through a paced
// detail getter that holds the run's request rate under the WAF window. The first WAF
// challenge LATCHES detail hydration off for the rest of the run (hammering a tripped WAF prolongs
// the penalty), so the remaining postings keep the empty description. Coverage is therefore partial
// and back-fills across runs using the catalogue hydration seen-set.
type clinch struct {
	sitemap XMLGetter  // the career-site sitemap.xml (one request per run)
	detail  HTMLGetter // per-posting detail pages, paced under the WAF window
}

// NewClinch builds the ClinchTalent adapter: sitemap fetches the board's sitemap.xml, detail
// hydrates each posting's description (paced, see pacedHTMLGetter).
func NewClinch(sitemap XMLGetter, detail HTMLGetter) Source {
	return clinch{sitemap: sitemap, detail: detail}
}

func (clinch) Provider() string { return "clinch" }

func (c clinch) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	return c.FetchNew(ctx, e, func(string) bool { return false })
}

// FetchNew spends detail requests only on missing or due bodies; all sitemap identities
// still yield liveness evidence when a detail cannot be read.
func (c clinch) FetchNew(ctx context.Context, e CompanyEntry, seen func(string) bool) ([]Job, error) {
	url := fmt.Sprintf("https://%s/sitemap.xml", e.Board)
	sitemap, err := getSitemap(ctx, c.sitemap, url)
	if err != nil {
		return nil, fmt.Errorf("clinch: sitemap %s: %w", e.Board, err)
	}

	var jobs []Job
	latched := false // set once the WAF challenges — stops further detail fetches this run
	for _, entry := range sitemap.URLs {
		slug := clinchJobSlug(entry.Loc)
		if slug == "" {
			continue // not a /jobs/ URL (marketing page) or empty slug
		}
		title, loc := clinchSplitSlug(slug)

		id := clinchExternalID(slug)
		known := seen(id)
		description := ""
		if !known && !latched {
			detail, challenged := c.hydrate(ctx, entry.Loc)
			if challenged {
				latched = true // remaining postings stay sitemap-only
			} else {
				description = detail.Description
				if detail.Title != "" {
					title = detail.Title
				}
				slugHasMoreGeography := !strings.Contains(detail.Location, ",") &&
					strings.HasPrefix(strings.ToLower(loc), strings.ToLower(detail.Location)+",")
				if detail.Location != "" && !slugHasMoreGeography {
					loc = detail.Location
				}
			}
		}

		jobs = append(jobs, Job{
			ExternalID:  id,
			URL:         entry.Loc,
			Title:       title,
			Company:     e.Company,
			Location:    loc,
			Description: description,
			Remote:      isRemote(loc),
			PostedAt:    parseDate(entry.LastMod),
			SeenRefresh: known,
			Unreadable:  !known && strings.TrimSpace(description) == "",
		})
	}
	for _, job := range jobs {
		if !job.Unreadable {
			return jobs, nil
		}
	}
	if len(jobs) > 0 {
		return nil, fmt.Errorf("clinch: %s: listed %d postings and read none of their details", e.Board, len(jobs))
	}
	return jobs, nil
}

// hydrate reads explicit posting metadata and its description from a detail page.
// The boolean reports a WAF ChallengeError — the caller's signal to latch off detail hydration for the rest of the run.
// Any other fetch failure (or a missing description block) returns an empty description without
// latching, so a single bad page never drops the posting or stops the crawl.
func (c clinch) hydrate(ctx context.Context, url string) (Job, bool) {
	node, err := c.detail.GetHTML(ctx, url)
	if err != nil {
		var chErr *ChallengeError
		return Job{}, errors.As(err, &chErr)
	}
	detail := Job{Description: clinchDescription(node)}
	if title := firstByClass(node, "job-title"); title != nil {
		detail.Title = strings.Join(strings.Fields(textContent(title)), " ")
	}
	locations := []string{}
	for _, class := range []string{"job-component-location", "job-location", "job-component-location-group"} {
		walk(node, func(n *html.Node) bool {
			if n.Type == html.ElementNode && HasClass(n, class) {
				loc := strings.Join(strings.Fields(textContent(n)), " ")
				if loc != "" && !slices.Contains(locations, loc) {
					locations = append(locations, loc)
				}
				return false
			}
			return true
		})
		if len(locations) > 0 {
			break
		}
	}
	detail.Location = strings.Join(locations, "; ")
	return detail, false
}

// clinchDescription returns the detail page's div.job-description block as sanitized HTML —
// preserving its paragraph/list structure like every other adapter's description — or "" when
// the page has no such block.
func clinchDescription(root *html.Node) string {
	return sanitizeHTML(elementInnerHTMLByClass(root, "div", "job-description"))
}

// clinchJobSlug returns the posting slug from a career-site URL — the path segment after
// "/jobs/" — or "" for a non-job URL (the sitemap also lists marketing pages).
func clinchJobSlug(loc string) string {
	const marker = "/jobs/"
	i := strings.Index(loc, marker)
	if i < 0 {
		return ""
	}
	return strings.Trim(loc[i+len(marker):], "/")
}

// clinchUUIDSuffix matches a trailing "-{uuid}" that ClinchTalent appends to some slugs.
var clinchUUIDSuffix = regexp.MustCompile(`-([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})$`)

// clinchExternalID is the stable dedup id for a slug: the trailing UUID when present (it
// survives a title edit that reshuffles the slug words), else the whole slug.
func clinchExternalID(slug string) string {
	if m := clinchUUIDSuffix.FindStringSubmatch(slug); m != nil {
		return m[1]
	}
	return slug
}

// clinchSplitSlug splits a posting slug into a display title and a location string. The
// location is the slug's place tail ("{city}-{state}-{country}"); the cut point is the
// leftmost token that starts a place the location dictionary recognizes (a single- or
// multi-word city such as "warsaw" or "mountain-view") with a country somewhere after it.
// Bare two-letter title tokens (e.g. "be" for Backend, which is also Belgium's ISO code)
// never start the location because the dictionary is consulted by place NAME, length > 2.
// When nothing resolves, the whole slug becomes the title and the location is empty.
func clinchSplitSlug(slug string) (title, locationText string) {
	clean := clinchUUIDSuffix.ReplaceAllString(slug, "")
	tokens := strings.Split(clean, "-")

	cut := clinchLocationStart(tokens)
	if cut < 0 {
		return titleCase(strings.Join(tokens, " ")), ""
	}
	return titleCase(strings.Join(tokens[:cut], " ")), clinchFormatLocation(tokens[cut:])
}

// clinchFormatLocation joins the location tail into a comma-separated, title-cased string,
// keeping a recognized multi-word place ("mountain view", "united states") together as one
// segment ("masovian voivodeship" too) while a token the dictionary does not resolve stands
// alone. The result reads cleanly AND re-resolves through location.Parse for the geo facet.
func clinchFormatLocation(tokens []string) string {
	var segs []string
	for i := 0; i < len(tokens); {
		n := clinchSegmentLen(tokens, i)
		segs = append(segs, titleCase(strings.Join(tokens[i:i+n], " ")))
		i += n
	}
	return strings.Join(segs, ", ")
}

// clinchSegmentLen returns how many tokens starting at i form one location segment.
func clinchSegmentLen(tokens []string, i int) int {
	// A window that is ITSELF a city name wins outright, longest first: "san francisco"
	// is one place even though "san" alone also resolves (a town in Mali). The
	// whole-name test is what keeps this from over-reaching — "mountain view california"
	// resolves geography but is not a city name, so it does not qualify and cannot
	// swallow the trailing subdivision.
	for k := 3; k >= 2; k-- {
		if i+k <= len(tokens) && clinchNamesCity(strings.Join(tokens[i:i+k], " ")) {
			return k
		}
	}
	// Otherwise the SHORTEST window that resolves, so a multi-word place name
	// ("mountain view") groups but a city+state phrase does not swallow the next
	// segment.
	if clinchResolves(tokens[i]) {
		return 1
	}
	for k := 2; k <= 3 && i+k <= len(tokens); k++ {
		if clinchResolves(strings.Join(tokens[i:i+k], " ")) {
			return k
		}
	}
	return 1
}

// clinchNamesCity reports whether cand is itself the name of a city — not merely a
// phrase that resolves to some geography. "san francisco" qualifies; "mountain view
// california" does not, because the city it resolves is only its first two words.
// This is the test that lets a multi-word city beat its own first token now that a
// short fragment ("san") can resolve a real long-tail town on its own.
func clinchNamesCity(cand string) bool {
	for _, c := range location.Parse(cand).Cities {
		if strings.EqualFold(c, cand) {
			return true
		}
	}
	return false
}

// clinchResolves reports whether a candidate place phrase resolves to geography. The
// length > 2 guard keeps a bare ISO code from matching as a country.
func clinchResolves(cand string) bool {
	if len(cand) <= 2 {
		return false
	}
	geo := location.Parse(cand)
	return len(geo.Countries) > 0 || len(geo.Regions) > 0
}

// clinchLocationStart returns the index of the first token that begins the location tail,
// or -1 when no location resolves. A valid start is a token (or 2–3 token window, for
// multi-word cities) the dictionary resolves to geography, with a country anywhere in the
// remaining tail. Index 0 is never a start, so the title is never empty.
func clinchLocationStart(tokens []string) int {
	for i := 1; i < len(tokens); i++ {
		if !clinchPlaceStartsAt(tokens, i) {
			continue
		}
		if len(location.Parse(strings.Join(tokens[i:], ", ")).Countries) == 0 {
			continue
		}
		return i
	}
	return -1
}

// clinchPlaceStartsAt reports whether a recognized place begins at token i, trying a 1-,
// 2-, then 3-word window so multi-word cities ("mountain view", "new york city") anchor on
// their first word. Candidates of length ≤ 2 are skipped so a bare ISO code embedded in the
// title cannot masquerade as a country.
func clinchPlaceStartsAt(tokens []string, i int) bool {
	for k := 1; k <= 3 && i+k <= len(tokens); k++ {
		if clinchResolves(strings.Join(tokens[i:i+k], " ")) {
			return true
		}
	}
	return false
}

// titleCase upper-cases the first letter of each space-separated word, leaving the rest as
// is. The slug tokens are lowercase ASCII, so this is enough for a readable display title
// without pulling in a Unicode caser.
func titleCase(s string) string {
	words := strings.Fields(s)
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}
