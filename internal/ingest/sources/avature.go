package sources

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/platform/regexp"
	"golang.org/x/net/html"
	"golang.org/x/time/rate"
)

// avature adapts Avature career sites (e.g. EA's jobs.ea.com, canonically ea.avature.net).
// The board is the career-site host. A portal names its postings in a sitemap index with one
// sitemap per locale, of which the English one is read (the other locales list the same postings).
// Since November 2026 most tenants leave the postings out of that sitemap, and such a portal is
// read through its SearchJobs page. Each job page is server-rendered HTML: the title comes from
// og:title, the facts and the description from the article__content__view__field label/value blocks
// or from schema.org data (see avature_fields.go).
//
// Almost every tenant names its public portal "careers", so that path is tried first at no extra
// request. Some use another name (Qatar Airways: "global"); robots.txt lists every portal for the
// host, so when /careers/ has no postings each same-host Sitemap: line is tried in turn. A tenant
// whose portals all wall off requisitions (Bain) exhausts every candidate and errors.
// See providers/avature.md.
type avatureHTTP interface {
	XMLGetter
	HTMLGetter
	TextGetter
}

type avature struct {
	http avatureHTTP
}

// NewAvature builds the Avature adapter over the given HTTP client.
func NewAvature(c avatureHTTP) Source { return avature{http: c} }

func (avature) Provider() string { return "avature" }

// avaturePosting is one listed posting: its page, and its place when the search page states one.
type avaturePosting struct {
	sitemapLoc
	place string
}

const (
	// One edge serves every tenant and counts an address's requests: ~800 in up to eleven minutes
	// drew 406 on all of them for five to ten more, at 4 a second and at 1.25.
	avatureRequestInterval = 1350 * time.Millisecond // ~0.75 req/s
	avatureRequestBurst    = 2

	avatureMaxNewPerRun   = 2000
	avatureDeadlineMargin = 5 * time.Minute

	// avatureSearchDepth is how many postings are read from one end of a search listing. The page
	// answers 406 to an offset of 2,000 or more; the difference leaves room for postings that move
	// down a page while the walk is under way.
	avatureSearchDepth = 1900

	// avatureEndChecked is how many postings at an end of a search listing must all be gone for the
	// listing to be distrusted.
	avatureEndChecked = 3
)

// rateLimitedAvature paces all three request kinds through one limiter.
type rateLimitedAvature struct {
	inner   avatureHTTP
	limiter waiter
}

func (g rateLimitedAvature) GetXML(ctx context.Context, url string, v any) error {
	return gate{limiter: g.limiter}.call(ctx, func() error { return g.inner.GetXML(ctx, url, v) })
}

func (g rateLimitedAvature) GetHTML(ctx context.Context, url string) (*html.Node, error) {
	return gated(ctx, gate{limiter: g.limiter}, func() (*html.Node, error) { return g.inner.GetHTML(ctx, url) })
}

func (g rateLimitedAvature) GetText(ctx context.Context, url string) (string, error) {
	return gated(ctx, gate{limiter: g.limiter}, func() (string, error) { return g.inner.GetText(ctx, url) })
}

// pacedAvature wraps a client with a fresh limiter shared across one registry build.
func pacedAvature(c avatureHTTP) avatureHTTP {
	return rateLimitedAvature{inner: c, limiter: rate.NewLimiter(rate.Every(avatureRequestInterval), avatureRequestBurst)}
}

func (s avature) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	return s.FetchNew(ctx, e, func(string) bool { return false })
}

// FetchNew lists the board and reads the page of each posting the catalogue lacks.
func (s avature) FetchNew(ctx context.Context, e CompanyEntry, seen func(externalID string) bool) ([]Job, error) {
	entries, err := avatureJobLocs(ctx, s.http, fmt.Sprintf("https://%s/careers/sitemap_index.xml", e.Board))
	if err == nil && len(entries) == 0 {
		entries, err = avatureFallbackLocs(ctx, s.http, e.Board)
	}
	if err != nil {
		return nil, fmt.Errorf("avature: %s: %w", e.Board, err)
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("avature: %s: no postings found", e.Board)
	}
	return hydrateNew(ctx, hydration{
		Provider: "avature", Noun: "posting", Plural: "postings", Unit: "posting pages",
		MaxNewPerRun: avatureMaxNewPerRun, Workers: defaultDetailWorkers, Deadline: avatureDeadlineMargin,
		DeferIdentities: true,
	}, entries, seen, DetailGate{}, nil,
		func(p avaturePosting) Job {
			return Job{ExternalID: avatureJobID(p.Loc), URL: p.Loc, Company: e.Company}
		},
		func(p avaturePosting) any { return p.Loc },
		func(ctx context.Context, p avaturePosting) (Job, bool, error) { return s.detail(ctx, e, p) })
}

// avatureLocaleSegment matches a locale code path segment (e.g. "/en_US/", "/es_ES/").
var avatureLocaleSegment = regexp.MustCompile(`/[a-z]{2}_[A-Z]{2}/`)

// avatureJobLocs resolves one portal's sitemap index into its postings: those its sitemap names
// (utility routes like AgentCreate are excluded) or, when it names none or answers with an empty
// body (Radiology Partners), those its search page lists. A portal the tenant does not have (its
// index or its sitemap answers 404) has none.
func avatureJobLocs(ctx context.Context, c avatureHTTP, indexURL string) ([]avaturePosting, error) {
	index, err := getSitemap(ctx, c, indexURL)
	if isGone(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("sitemap index %s: %w", indexURL, err)
	}
	listURL := avatureListSitemap(index)
	if listURL == "" {
		return nil, nil
	}
	urlset, sitemapErr := getSitemap(ctx, c, listURL)
	var entries []avaturePosting
	for _, u := range urlset.URLs {
		if avatureJobID(u.Loc) != "" {
			entries = append(entries, avaturePosting{sitemapLoc: u})
		}
	}
	if len(entries) > 0 {
		return entries, nil
	}
	entries, err = avatureSearchLocs(ctx, c, strings.TrimSuffix(listURL, "sitemap.xml")+"SearchJobs")
	if len(entries) == 0 && err == nil && sitemapErr != nil && !isGone(sitemapErr) {
		return nil, fmt.Errorf("sitemap %s: %w", listURL, sitemapErr)
	}
	return entries, err
}

// avatureListSitemap picks the sub-sitemap to read. Most tenants split their index by locale:
// en_US wins, then any other English one, and a split with no English yields "" rather than a
// guessed language. A tenant with no split at all (Qatar Airways' "global" portal, one sub-sitemap
// with no locale segment) uses that sole sub-sitemap as-is.
func avatureListSitemap(index sitemapDoc) string {
	english, localeSplit := "", false
	for _, sm := range index.Sitemaps {
		locale := avatureLocaleSegment.FindString(sm.Loc)
		if locale == "/en_US/" {
			return sm.Loc
		}
		localeSplit = localeSplit || locale != ""
		if english == "" && strings.HasPrefix(locale, "/en_") {
			english = sm.Loc
		}
	}
	if !localeSplit && len(index.Sitemaps) == 1 {
		return index.Sitemaps[0].Loc
	}
	return english
}

// errAvatureSearch marks a search listing that cannot be trusted to be whole. It fails the board: the
// sweep closes the postings a crawl does not list, so neither a part of a listing nor another
// portal's may stand in for it.
var errAvatureSearch = errors.New("search listing")

// errAvatureListsClosed fails a tenant whose search page goes on listing closed postings. Bupa's named
// 1,714 on 2026-12-25, and five of seven sampled answered 404. The sweep closes only what a crawl no
// longer lists, so a posting closed there would stay open here.
var errAvatureListsClosed = fmt.Errorf("%w names closed postings", errAvatureSearch)

// avatureSearchLocs lists a portal's postings through its search page, the newest first. It reads
// from the oldest end, where closed postings gather, and a listing longer than one walk may read is
// read from the newest end too, until the walks meet.
func avatureSearchLocs(ctx context.Context, c avatureHTTP, searchURL string) ([]avaturePosting, error) {
	entries, whole, err := avatureSearchWalk(ctx, c, searchURL+"?jobSort=id&jobSortDirection=ASC", nil)
	if err != nil {
		return nil, err
	}
	slices.Reverse(entries)
	if whole {
		return entries, nil
	}
	listed := make(map[string]bool, len(entries))
	for _, entry := range entries {
		listed[avatureJobID(entry.Loc)] = true
	}
	newest, whole, err := avatureSearchWalk(ctx, c, searchURL+"?jobSort=id&jobSortDirection=DESC", listed)
	if err != nil {
		return nil, err
	}
	if !whole || len(newest) == 0 {
		return nil, fmt.Errorf("%w: walks from both ends do not meet after %d postings", errAvatureSearch, len(entries)+len(newest))
	}
	return append(newest, entries...), nil
}

// avatureSearchWalk follows a search listing by its own "next" link and returns the postings that
// other, the walk from the other end, has not listed. The page size is the tenant's choice (6 to 25)
// and a request cannot raise it. whole tells that the walk reached the listing's end or, given other, a
// page of its postings before avatureSearchDepth. A page that is blank, only repeats postings or leads off
// the portal's host is not an end: it fails the walk. Nor is a first page without a posting that has a
// next one: Maximus's 402 postings looked like that until their URLs were known.
func avatureSearchWalk(ctx context.Context, c avatureHTTP, pageURL string, other map[string]bool) (entries []avaturePosting, whole bool, err error) {
	listed := map[string]bool{}
	for len(entries) < avatureSearchDepth {
		base, err := url.Parse(pageURL)
		if err != nil {
			return nil, false, fmt.Errorf("%w: %w", errAvatureSearch, err)
		}
		root, err := c.GetHTML(ctx, pageURL)
		if isGone(err) && len(entries) == 0 {
			return nil, true, nil // the portal has no search page
		}
		if err != nil {
			return nil, false, fmt.Errorf("%w: page %s: %w", errAvatureSearch, pageURL, err)
		}
		next, err := base.Parse(ElementAttr(root, "a", "paginationNextLink", "href"))
		if err != nil {
			return nil, false, fmt.Errorf("%w: page %s: next link: %w", errAvatureSearch, pageURL, err)
		}
		last := next.String() == pageURL
		links := jobLinks(base, root, func(href string) bool { return avatureJobID(href) != "" })
		if len(links) == 0 && len(entries) == 0 {
			if !last || !avatureListsNothing(root) {
				return nil, false, fmt.Errorf("%w: page %s names no posting and is not an empty listing", errAvatureSearch, pageURL)
			}
			return nil, true, nil
		}
		places := avatureListedPlaces(root)
		known, met := len(entries), false
		for _, loc := range links {
			if u, err := url.Parse(loc); err != nil || u.Host != base.Host {
				continue // another tenant's posting
			}
			id := avatureJobID(loc)
			if other[id] {
				met = true
			} else if !listed[id] {
				listed[id] = true
				entries = append(entries, avaturePosting{sitemapLoc{Loc: avaturePostingURL(loc)}, places[id]})
			}
		}
		if known == 0 && avatureFirstGone(ctx, c, entries) {
			return nil, false, errAvatureListsClosed
		}
		added := len(entries) > known
		switch {
		case met && !added:
			return entries, true, nil
		case !added:
			return nil, false, fmt.Errorf("%w: page %s lists nothing new", errAvatureSearch, pageURL)
		case last:
			return entries, met || other == nil, nil
		case next.Host != base.Host:
			return nil, false, fmt.Errorf("%w: page %s leads to %s", errAvatureSearch, pageURL, next.Host)
		}
		pageURL = next.String()
	}
	return entries, false, nil
}

// avatureListsNothing tells a portal without public postings from a blank or foreign answer: its page
// holds the search form, or the login (a password field or a SAML request) that the staff portals
// send every visitor to.
func avatureListsNothing(root *html.Node) bool {
	found := false
	walk(root, func(n *html.Node) bool {
		switch n.Data {
		case "form":
			found = found || strings.Contains(Attr(n, "action"), "/SearchJobs")
		case "input":
			found = found || Attr(n, "type") == "password" || Attr(n, "name") == "SAMLRequest"
		}
		return !found
	})
	return found
}

// avatureFirstGone reports whether the first postings a walk met are all gone; an honest listing
// costs one request.
func avatureFirstGone(ctx context.Context, c avatureHTTP, entries []avaturePosting) bool {
	if len(entries) < avatureEndChecked {
		return false
	}
	for _, entry := range entries[:avatureEndChecked] {
		if _, err := c.GetHTML(ctx, entry.Loc); !isGone(err) {
			return false
		}
	}
	return true
}

// avatureFallbackLocs is reached only when the conventional /careers/ portal is missing or carries
// no postings. It fetches robots.txt from the board host and tries every other Sitemap: line
// targeting that same host (a tenant can run several portals — applicant login, hiring-manager
// tools, a public listing under a differently-named one) until one yields postings. A
// portal named internal is skipped: its postings are for the employer's own staff.
func avatureFallbackLocs(ctx context.Context, c avatureHTTP, board string) ([]avaturePosting, error) {
	robots, err := c.GetText(ctx, fmt.Sprintf("https://%s/robots.txt", board))
	if err != nil {
		return nil, fmt.Errorf("robots.txt: %w", err)
	}

	prefix := "https://" + board + "/"
	tried := map[string]bool{prefix + "careers/sitemap_index.xml": true}
	var lastErr error
	for _, line := range strings.Split(robots, "\n") {
		u, ok := strings.CutPrefix(strings.TrimSpace(line), "Sitemap:")
		if !ok {
			continue
		}
		u = strings.TrimSpace(u)
		if !strings.HasPrefix(u, prefix) || tried[u] || strings.Contains(strings.ToLower(u), "internal") {
			continue // a different host's portal (e.g. the tenant's own *.avature.net) or a repeat
		}
		tried[u] = true

		entries, err := avatureJobLocs(ctx, c, u)
		if errors.Is(err, errAvatureSearch) {
			return nil, err
		}
		if err != nil {
			lastErr = err
			continue
		}
		if len(entries) > 0 {
			return entries, nil
		}
	}
	return nil, lastErr
}

// errAvatureHusk is a page that answered without a title or a body: an unrendered or blocked one.
var errAvatureHusk = errors.New("the page carries no title or no description")

// detail reads one job page. No job and no error means the posting is not public: gone, or marked
// noindex (Epic).
func (s avature) detail(ctx context.Context, e CompanyEntry, entry avaturePosting) (Job, bool, error) {
	root, err := s.http.GetHTML(ctx, entry.Loc)
	if isGone(err) {
		return Job{}, false, nil
	}
	if err != nil {
		return Job{}, false, err
	}

	var ld avatureLD // stays empty on the pages that carry none
	LDJobPosting(root, &ld)
	id := avatureJobID(entry.Loc)
	title := html.UnescapeString(firstNonEmpty(metaProperty(root, "og:title"), ld.Title))
	description := sanitizeHTML(avatureBody(root, ld))
	if title == "" || description == "" {
		return Job{}, false, errAvatureHusk
	}
	if strings.Contains(metaContent(root, "name", "robots"), "noindex") {
		return Job{}, false, nil // read last: a challenge page can carry the mark too
	}

	workMode := avatureStatedWorkMode(root)
	postedAt := avaturePostedAt(root, ld)
	if postedAt == nil {
		postedAt = parseDate(entry.LastMod)
	}
	return Job{
		ExternalID:  id,
		URL:         entry.Loc,
		Title:       title,
		Company:     e.Company,
		Location:    firstNonEmpty(avatureLocation(root, ld), entry.place, avatureTitlePlace(root, title, id)),
		Description: description,
		Remote:      workMode == "remote",
		WorkMode:    workMode,
		PostedAt:    postedAt,
	}, true, nil
}

// avatureJobIDPattern captures the numeric posting id of a posting URL, in any shape a portal links:
// ".../JobDetail/<title-slug>/<id>", ".../FolderDetail/<title-slug>/<id>" (Rosewood),
// ".../Job-Description/<title-slug>/<id>" (Maximus) or ".../JobDetail?jobId=<id>" (Macquarie).
var avatureJobIDPattern = regexp.MustCompile(`/(?:JobDetail|FolderDetail|Job-Description)(?:/[^/?#]+/|/?\?jobId=)(\d+)/?(?:[?&#]|$)`)

// avatureJobID extracts the native numeric posting id from a job page URL, "" when it has none.
func avatureJobID(loc string) string {
	return firstSubmatch(avatureJobIDPattern, loc)
}

// avaturePostingURL drops what a search page appends to a slug URL (Synopsys:
// "?businessTitle=…"), so the stored link is the one the sitemap named.
func avaturePostingURL(loc string) string {
	if path, query, ok := strings.Cut(loc, "?"); ok && !strings.HasPrefix(query, "jobId=") {
		return path
	}
	return loc
}

// avatureWorkMode maps an Avature "Work Model" field value to the controlled work-mode
// vocabulary, returning "" for an absent or unrecognized value (no structured signal).
func avatureWorkMode(v string) string {
	switch l := strings.ToLower(strings.TrimSpace(v)); {
	case strings.Contains(l, "remote"):
		return "remote"
	case strings.Contains(l, "hybrid"):
		return "hybrid"
	case strings.Contains(l, "on-site"), strings.Contains(l, "on site"),
		strings.Contains(l, "onsite"), strings.Contains(l, "in-office"),
		strings.Contains(l, "in office"):
		return "onsite"
	default:
		return ""
	}
}

// avatureFieldValue returns the text, its spacing collapsed, of the article__content__view__field whose
// label matches label (case-insensitively, a trailing colon aside), or "" when no such field exists.
func avatureFieldValue(root *html.Node, label string) string {
	var out string
	walk(root, func(n *html.Node) bool {
		if out != "" {
			return false
		}
		if n.Type != html.ElementNode || !HasClass(n, "article__content__view__field") {
			return true
		}
		var lab, val string
		walk(n, func(c *html.Node) bool {
			if c.Type != html.ElementNode {
				return true
			}
			switch {
			case HasClass(c, "article__content__view__field__label"):
				lab = strings.TrimRight(strings.TrimSpace(textContent(c)), ": ")
			case HasClass(c, "article__content__view__field__value"):
				val = avatureValueText(c)
			}
			return true
		})
		if strings.EqualFold(lab, label) {
			out = val
			return false
		}
		return true
	})
	return out
}

// avatureLabeledValue returns the value of an inline-labeled field — an
// article__content__view__field__value rendered as "<strong>Label</strong>: value"
// (how Avature shows Locations) — for the given label, or "" when no such field exists.
// It is distinct from avatureFieldValue, which reads the sidebar __label/__value pairs.
func avatureLabeledValue(root *html.Node, label string) string {
	var out string
	found := false
	walk(root, func(n *html.Node) bool {
		if found {
			return false
		}
		if n.Type != html.ElementNode || !HasClass(n, "article__content__view__field__value") {
			return true
		}
		var strongText string
		walk(n, func(c *html.Node) bool {
			if strongText == "" && c.Type == html.ElementNode && c.Data == "strong" {
				strongText = strings.TrimSpace(textContent(c))
				return false
			}
			return true
		})
		if !strings.EqualFold(strongText, label) {
			return true
		}
		found = true
		v := textContent(n)
		// Avature appends a hidden multi-location list after the primary value, separated
		// by a non-breaking space; keep only the primary value.
		if i := strings.IndexRune(v, '\u00A0'); i >= 0 {
			v = v[:i]
		}
		v = strings.TrimSpace(v)
		v = strings.TrimSpace(strings.TrimPrefix(v, strongText))
		out = strings.TrimSpace(strings.TrimLeft(v, ":  "))
		return false
	})
	return out
}

// avatureDescription returns the inner HTML of the job ad body: every field that has no
// sidebar label and is not an inline-labeled value, and every labeled one that holds prose, under
// its label as a heading (Synopsys: "Job Description and Requirements"), joined in page order.
// Tenants like UNOPS split the body into many sections, each opening with its own <style>, so
// picking the "richest" one would keep only a closing disclaimer. A page with no field wrappers
// falls back to avatureRichestValue.
func avatureDescription(root *html.Node) string {
	var parts []string
	walk(root, func(n *html.Node) bool {
		if n.Type != html.ElementNode || !HasClass(n, "article__content__view__field") {
			return true
		}
		var label string
		var value *html.Node
		walk(n, func(c *html.Node) bool {
			if c.Type == html.ElementNode {
				if HasClass(c, "article__content__view__field__label") {
					label = strings.TrimSpace(textContent(c))
				} else if value == nil && HasClass(c, "article__content__view__field__value") {
					value = c
				}
			}
			return true
		})
		if value == nil || !avatureBodyField(label, value) {
			return false
		}
		if body := innerHTML(value); strings.TrimSpace(sanitizeHTML(body)) != "" {
			if label != "" {
				body = "<h3>" + html.EscapeString(label) + "</h3>" + body
			}
			parts = append(parts, body)
		}
		return false
	})
	if len(parts) > 0 {
		return strings.Join(parts, "\n")
	}
	return avatureRichestValue(root)
}

// avatureBodyField reports whether a field is part of the ad's body rather than a fact about the
// posting. A labeled one is when it holds block markup, or line breaks in a value longer than any
// fact (the Ministry of Justice).
func avatureBodyField(label string, value *html.Node) bool {
	if label == "" {
		return !avatureInlineLabeled(value)
	}
	return hasProseMarkup(value) || (firstByTag(value, "br") != nil && len(textContent(value)) > 300)
}

// avatureInlineLabeled reports whether a field value opens with its own bold label and a
// colon — the shape avatureLabeledValue reads ("<strong>Locations</strong>: Austin"). A value
// with prose markup is body text even when it opens that way ("<p><strong>Responsibilities
// </strong>: …</p>"); the metadata values are plain inline text, or a list of data sets (EA's
// further locations).
func avatureInlineLabeled(value *html.Node) bool {
	if hasProseMarkup(value) && firstByClass(value, "MultipleDataSetFields") == nil {
		return false
	}
	var strong string
	walk(value, func(c *html.Node) bool {
		if strong == "" && c.Type == html.ElementNode && c.Data == "strong" {
			strong = strings.TrimSpace(textContent(c))
		}
		return strong == ""
	})
	text := strings.TrimSpace(textContent(value))
	return strong != "" && strings.HasPrefix(text, strong) &&
		strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(text, strong)), ":")
}

// avatureRichestValue returns the inner HTML of the richest (most text) field value that
// carries prose markup (a paragraph/heading/list). The prose requirement keeps a long inline
// value such as the Locations field's hidden multi-location dump (plain text, no block tags)
// from being mistaken for the description. It falls back to the richest value overall if
// none carries prose markup.
func avatureRichestValue(root *html.Node) string {
	var prose, any string
	proseLen, anyLen := 0, 0
	walk(root, func(n *html.Node) bool {
		if n.Type != html.ElementNode || !HasClass(n, "article__content__view__field__value") {
			return true
		}
		l := len(textContent(n))
		if l > anyLen {
			anyLen, any = l, innerHTML(n)
		}
		if l > proseLen && hasProseMarkup(n) {
			proseLen, prose = l, innerHTML(n)
		}
		return true
	})
	if prose != "" {
		return prose
	}
	return any
}

// hasProseMarkup reports whether n contains a block-level prose element (paragraph,
// heading, or list) — the structure of a job ad body, absent from inline-labeled fields.
func hasProseMarkup(n *html.Node) bool {
	found := false
	walk(n, func(c *html.Node) bool {
		if c.Type == html.ElementNode {
			switch c.Data {
			case "p", "ul", "ol", "li", "h1", "h2", "h3", "h4", "h5", "h6", "table":
				found = true
				return false
			}
		}
		return true
	})
	return found
}
