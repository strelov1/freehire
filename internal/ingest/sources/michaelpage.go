package sources

import (
	"context"
	"errors"
	"fmt"
	"html"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/platform/regexp"
	xhtml "golang.org/x/net/html"
)

// michaelpage adapts the Michael Page country sites (michaelpage.com.au, .co.jp, ...), one
// recruitment agency's job search on one Drupal engine. Board = the country site's host; the
// employer is the agency (the clients are anonymous), so every board files its postings under
// "Michael Page". See providers/michaelpage.md for what was measured.
//
// robots.txt asks for a one-second Crawl-delay and disallows /search/, /job-apply*/ and salary
// filters, not /jobs or /job-detail/. The listing is /jobs?page=N (0-based, 30 tiles a page); a
// page past the end answers 404, and the first page states the total. A tile carries the title,
// place, contract, salary and a short summary; the posting page's schema.org JobPosting buys
// the full body for postings the catalogue lacks, newest first, within a per-run budget.
type michaelpage struct {
	http           HTMLGetter
	maxNewPerRun   int
	maxPages       int
	deadlineMargin time.Duration
}

const (
	// michaelpageRequestInterval is the Crawl-delay robots.txt states, and paces listing pages
	// and posting pages alike.
	michaelpageRequestInterval = time.Second
	michaelpageDetailWorkers   = 2
	// michaelpageMaxPages is a ceiling that FAILS the crawl when reached: the largest board
	// (Japan) is about 103 pages.
	michaelpageMaxPages = 400
	// michaelpageMaxNewPerRun is the posting pages one board buys a run. A cold board is
	// thousands of postings, drained over a few days; the listing walk of every board
	// (about 520 pages) shares the same one-a-second pace.
	michaelpageMaxNewPerRun   = 100
	michaelpageDeadlineMargin = 5 * time.Minute
	// michaelpageMinShare is how much of the total the first page states the walk must have read
	// to count as complete. Postings withdrawn while ~100 pages are read shift the ones behind
	// them forward past a page boundary, so a few are missed on a busy board.
	michaelpageMinShare = 0.97
	michaelpageCompany  = "Michael Page"
)

// michaelpageCountries maps each country site's host (without "www.") to its ISO country. A board
// outside it is not a Michael Page site this adapter has read.
var michaelpageCountries = map[string]string{
	"michaelpage.com.au": "au", "michaelpage.com.sg": "sg", "michaelpage.com.hk": "hk",
	"michaelpage.co.jp": "jp", "michaelpage.co.in": "in", "michaelpage.com.my": "my",
	"michaelpage.com.cn": "cn", "michaelpage.com.mx": "mx", "michaelpage.com.br": "br",
	"michaelpage.ca": "ca", "michaelpage.co.th": "th", "michaelpage.com.ph": "ph",
	"michaelpage.com.vn": "vn", "michaelpage.com.tw": "tw", "michaelpage.co.id": "id",
	"michaelpage.com.ar": "ar", "michaelpage.com.co": "co",
	// Sites that answered a maintenance page on 2026-12-17 (the same engine, read once back).
	"michaelpage.ae": "ae", "michaelpage.co.uk": "gb", "michaelpage.fr": "fr", "michaelpage.de": "de",
	"michaelpage.nl": "nl", "michaelpage.es": "es", "michaelpage.it": "it", "michaelpage.ch": "ch",
	"michaelpage.pt": "pt", "michaelpage.be": "be", "michaelpage.at": "at", "michaelpage.ie": "ie",
	"michaelpage.pl": "pl", "michaelpage.co.za": "za", "michaelpage.co.nz": "nz",
}

// michaelpageRef matches a posting's path; the number after the creation month is the identity.
var michaelpageRef = regexp.MustCompile(`/job-detail/[^/]+/ref/jn-\d{6}-(\d+)/?$`)

// NewMichaelPage builds the adapter over the given client.
func NewMichaelPage(c HTMLGetter) Source {
	return michaelpage{
		http:           pacedHTMLGetter(c, michaelpageRequestInterval, 1),
		maxNewPerRun:   michaelpageMaxNewPerRun,
		maxPages:       michaelpageMaxPages,
		deadlineMargin: michaelpageDeadlineMargin,
	}
}

func (michaelpage) Provider() string { return "michaelpage" }

// ValidateBoard accepts a country site's host, with or without "www.".
func (michaelpage) ValidateBoard(board string) error {
	if _, ok := michaelpageCountries[michaelpageHost(board)]; !ok {
		return fmt.Errorf("michaelpage: board %q is not a known Michael Page country site", board)
	}
	return nil
}

func michaelpageHost(board string) string {
	return strings.TrimPrefix(strings.ToLower(strings.TrimSpace(board)), "www.")
}

// michaelpageTile is one listing tile.
type michaelpageTile struct {
	id, url, title, place, contract, salary, summary string
	bullets                                          []string
}

// Fetch is the list-only fallback HydratingSource specifies: everything is unseen.
func (s michaelpage) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	return s.FetchNew(ctx, e, func(string) bool { return false })
}

func (s michaelpage) FetchNew(ctx context.Context, e CompanyEntry, seen func(externalID string) bool) ([]Job, error) {
	return s.FetchNewGated(ctx, e, seen, DetailGate{})
}

// FetchNewGated walks the board's whole listing, refreshes the postings already stored by
// identity and reads up to maxNewPerRun posting pages of the rest, newest first. A posting whose
// page cannot be read is left for a later run rather than stored with the tile's summary alone.
func (s michaelpage) FetchNewGated(ctx context.Context, e CompanyEntry, seen func(externalID string) bool, gate DetailGate) ([]Job, error) {
	if err := s.ValidateBoard(e.Board); err != nil {
		return nil, err
	}
	host := michaelpageHost(e.Board)
	tiles, err := s.list(ctx, host)
	if err != nil {
		return nil, err
	}
	country := michaelpageCountries[host]
	return hydrateNew(ctx, hydration{Provider: "michaelpage", Noun: "posting", Plural: "postings", Unit: "posting pages",
		MaxNewPerRun: s.maxNewPerRun, Workers: michaelpageDetailWorkers, Deadline: s.deadlineMargin}, tiles, seen, gate,
		nil,
		func(t michaelpageTile) Job { return michaelpageBaseJob(t, country) },
		func(t michaelpageTile) any { return t.id },
		s.detail)
}

// list reads the listing to its end. Any page failing fails the board, because the board is
// swept by what the walk saw: the end is a 404 or an empty page after the first, and a walk that
// ends having read well under the total the first page states, or that reaches the page ceiling,
// is an error rather than a short success.
func (s michaelpage) list(ctx context.Context, host string) ([]michaelpageTile, error) {
	base := "https://www." + host
	seen := map[string]bool{}
	var out []michaelpageTile
	total := -1
	for page := 0; page < s.maxPages; page++ {
		root, err := s.http.GetHTML(ctx, fmt.Sprintf("%s/jobs?page=%d", base, page))
		if err != nil {
			if page > 0 && isGone(err) {
				return s.complete(host, out, total)
			}
			return nil, fmt.Errorf("michaelpage: %s listing page %d: %w", host, page, err)
		}
		tiles := michaelpageTiles(root, base)
		if page == 0 {
			if total = michaelpageTotal(root); total < 0 {
				return nil, fmt.Errorf("michaelpage: %s listing states no total", host)
			}
			if total == 0 && len(tiles) == 0 {
				return nil, nil
			}
		}
		if len(tiles) == 0 {
			if page == 0 {
				return nil, fmt.Errorf("michaelpage: %s listing carries no posting tile but states %d", host, total)
			}
			return s.complete(host, out, total)
		}
		for _, t := range tiles {
			if !seen[t.id] {
				seen[t.id] = true
				out = append(out, t)
			}
		}
	}
	return nil, fmt.Errorf("michaelpage: %s listing not at its end after %d pages (%d read of %d)", host, s.maxPages, len(out), total)
}

func (michaelpage) complete(host string, out []michaelpageTile, total int) ([]michaelpageTile, error) {
	if float64(len(out)) < michaelpageMinShare*float64(total) {
		return nil, fmt.Errorf("michaelpage: %s listing ended after %d postings of the %d it states", host, len(out), total)
	}
	return out, nil
}

// michaelpageTotal reads the count the listing page states, or -1.
func michaelpageTotal(root *xhtml.Node) int {
	n := firstByClass(root, "no-of-jobs")
	if n == nil {
		return -1
	}
	v, err := strconv.Atoi(strings.ReplaceAll(strings.TrimSpace(textContent(n)), ",", ""))
	if err != nil || v < 0 {
		return -1
	}
	return v
}

func michaelpageTiles(root *xhtml.Node, base string) []michaelpageTile {
	var out []michaelpageTile
	walk(root, func(n *xhtml.Node) bool {
		if n.Type != xhtml.ElementNode || n.Data != "div" || !HasClass(n, "search-job-tile") {
			return true
		}
		if t, ok := michaelpageTileFrom(n, base); ok {
			out = append(out, t)
		}
		return false
	})
	return out
}

func michaelpageTileFrom(n *xhtml.Node, base string) (michaelpageTile, bool) {
	heading := firstByTag(n, "h3")
	if heading == nil {
		return michaelpageTile{}, false
	}
	a := firstByTag(heading, "a")
	if a == nil {
		return michaelpageTile{}, false
	}
	u, err := url.Parse(strings.TrimSpace(Attr(a, "href")))
	if err != nil {
		return michaelpageTile{}, false
	}
	m := michaelpageRef.FindStringSubmatch(u.Path)
	if m == nil {
		return michaelpageTile{}, false
	}
	text := func(class string) string {
		if f := firstByClass(n, class); f != nil {
			return collapseSpace(textContent(f))
		}
		return ""
	}
	t := michaelpageTile{
		id:       m[1],
		url:      base + u.EscapedPath(),
		title:    collapseSpace(textContent(a)),
		place:    text("job-location"),
		contract: text("job-contract-type"),
		salary:   text("job-salary"),
		summary:  text("job_advert__job-summary-text"),
	}
	if b := firstByClass(n, "bullet_points"); b != nil {
		walk(b, func(x *xhtml.Node) bool {
			if x.Type == xhtml.ElementNode && x.Data == "li" {
				if s := collapseSpace(textContent(x)); s != "" {
					t.bullets = append(t.bullets, s)
				}
				return false
			}
			return true
		})
	}
	return t, t.title != ""
}

// michaelpageBaseJob is the tile's posting: enough to store, with the tile's summary as the body
// until the posting page replaces it.
func michaelpageBaseJob(t michaelpageTile, country string) Job {
	j := Job{
		ExternalID:        t.id,
		URL:               t.url,
		Title:             t.title,
		Company:           michaelpageCompany,
		Location:          t.place,
		Description:       michaelpageTileBody(t),
		FallbackCountries: []string{country},
	}
	if lo, hi, cur, period := michaelpageSalary(t.salary); period != "" {
		j.SalaryMin, j.SalaryMax, j.SalaryCurrency, j.SalaryPeriod = lo, hi, cur, period
	}
	return j
}

func michaelpageTileBody(t michaelpageTile) string {
	var b strings.Builder
	if t.summary != "" {
		b.WriteString("<p>" + html.EscapeString(t.summary) + "</p>")
	}
	if len(t.bullets) > 0 {
		b.WriteString("<ul>")
		for _, x := range t.bullets {
			b.WriteString("<li>" + html.EscapeString(x) + "</li>")
		}
		b.WriteString("</ul>")
	}
	return b.String()
}

// detail adds the posting page's body, date, employment type and place to the tile's job. ok is
// false, with a nil error, for a page the site says is gone (404/410).
func (s michaelpage) detail(ctx context.Context, t michaelpageTile) (Job, bool, error) {
	root, err := s.http.GetHTML(ctx, t.url)
	if err != nil {
		if isGone(err) {
			return Job{}, false, nil
		}
		return Job{}, false, err
	}
	var p sitemapBoardPosting
	if !ldJobPosting(root, &p) {
		return Job{}, false, errNoPosting
	}
	j := michaelpageBaseJob(t, michaelpageCountryOf(t.url))
	body := sanitizeHTML(html.UnescapeString(p.Description))
	if strings.TrimSpace(body) == "" {
		return Job{}, false, errors.New("posting page carries no body")
	}
	j.Description = body
	j.EmploymentType = schemaEmploymentRaw(p.EmploymentType)
	j.PostedAt = NotFuture(parseRFC3339OrDate(p.DatePosted))
	if loc := strings.Join(p.localities(), "; "); loc != "" {
		j.Location = loc
	}
	if cs := countriesFromCodes(p.countryCodes()); cs != nil {
		j.Countries, j.FallbackCountries = cs, nil
	}
	return j, true, nil
}

func michaelpageCountryOf(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return michaelpageCountries[michaelpageHost(u.Host)]
}

// FullBoardListing: the walk reads the board to its 404 and is checked against the total the
// first page states; any page failing, a short read or the page ceiling fails the crawl.
func (michaelpage) FullBoardListing() {}

var michaelpageSalaryNumber = regexp.MustCompile(`([A-Z]{1,3}\$?)\s?([0-9][0-9,]*)(?:\s*-\s*[A-Z]{0,3}\$?\s?([0-9][0-9,]*))?`)

var michaelpageSalaryYen = regexp.MustCompile(`([0-9][0-9,]*)万円(?:\s*-\s*([0-9][0-9,]*)万円)?`)

// michaelpageSalaryCurrencies spell the sites' currency prefixes that are not an ISO code.
var michaelpageSalaryCurrencies = map[string]string{
	"AU$": "AUD", "HK$": "HKD", "SG$": "SGD", "CA$": "CAD", "R$": "BRL", "NTD": "TWD",
}

// michaelpageSalary reads a tile's salary line: "SG$7,000 - SG$9,000 per month (SG$84,000 -
// SG$108,000 per year)", "AU$115,000 - AU$120,000 per year", "年収 700万円 - 1000万円". A line
// that states a year figure (alone or in the brackets) is stored per year, one that states only
// a month, day or hour figure per that period. Anything it cannot read yields no salary.
func michaelpageSalary(s string) (lo, hi *int, currency, period string) {
	s = strings.TrimSpace(s)
	if m := michaelpageSalaryYen.FindStringSubmatch(s); m != nil && strings.Contains(s, "年収") {
		lo, hi = scaledAmounts(m[1], m[2], 10_000)
		return lo, hi, "JPY", "year"
	}
	seg := s
	if i, j := strings.Index(s, "("), strings.LastIndex(s, ")"); i >= 0 && j > i {
		if inner := s[i+1 : j]; michaelpageSalaryPeriod(inner) == "year" {
			seg = inner
		} else {
			seg = s[:i]
		}
	}
	period = michaelpageSalaryPeriod(seg)
	m := michaelpageSalaryNumber.FindStringSubmatch(seg)
	if m == nil || period == "" {
		return nil, nil, "", ""
	}
	currency = michaelpageSalaryCurrencies[m[1]]
	if currency == "" && len(m[1]) == 3 && !strings.Contains(m[1], "$") {
		currency = m[1]
	}
	if currency == "" {
		return nil, nil, "", ""
	}
	lo, hi = scaledAmounts(m[2], m[3], 1)
	if lo == nil {
		return nil, nil, "", ""
	}
	return lo, hi, currency, period
}

// michaelpageSalaryPeriod names the period a salary phrase states, in the sites' languages.
func michaelpageSalaryPeriod(s string) string {
	s = strings.ToLower(s)
	for _, p := range []struct{ period, word string }{
		{"year", "per year"}, {"year", "por año"}, {"year", "por ano"}, {"year", "ao ano"},
		{"month", "per month"}, {"month", "por mes"}, {"month", "por mês"},
		{"day", "per day"}, {"day", "por día"}, {"day", "por dia"},
		{"hour", "per hour"}, {"hour", "por hora"},
	} {
		if strings.Contains(s, p.word) {
			return p.period
		}
	}
	return ""
}

// scaledAmounts parses the low and high figures (comma-grouped) times scale; a lone figure is
// both ends.
func scaledAmounts(low, high string, scale float64) (lo, hi *int) {
	parse := func(v string) *int {
		f, err := strconv.ParseFloat(strings.ReplaceAll(v, ",", ""), 64)
		if err != nil || f <= 0 {
			return nil
		}
		r := int(math.Round(f * scale))
		return &r
	}
	if lo = parse(low); lo == nil {
		return nil, nil
	}
	if hi = parse(high); hi == nil {
		hi = lo
	}
	if *hi < *lo {
		lo, hi = hi, lo
	}
	return lo, hi
}
