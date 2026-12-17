package sources

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/platform/regexp"
	"golang.org/x/net/html"
	"golang.org/x/time/rate"
)

// jobsge adapts Jobs.ge, Georgia's main job board: ~4,400 live ads from Georgian employers
// (banks, telecom, retail, hospitality, NGOs), ~70 new a day. Boardless and a multi-company
// aggregator. See providers/jobsge.md for what was measured.
//
// THE LISTING IS THE LIVE SET. /en/?page=N holds 300 standard ads plus 11 VIP ads a page and
// answers the LAST page again for any page past the end, so the walk ends on the first page that
// adds no unseen id. The sitemap is not used: it names expired ads too (8.9k ids against 4.4k
// live). Each row carries id, title, employer, city, published and deadline dates; the body is
// bought per NEW id from the posting page, and a stored one is a free liveness refresh.
//
// THE ENGLISH PAGE IS OFTEN A STUB. An ad is written in one language; the other page carries a
// template ("X is pleased to announce an opening for the position of Y ... See full text of this
// announcement in Georgian"). The body is read from the English page, and from /ge/ when that one
// is the stub. Georgian text is kept as is.
type jobsge struct {
	http           HTMLGetter
	limiter        waiter
	maxNewPerRun   int
	deadlineMargin time.Duration
	now            func() time.Time
}

const (
	jobsgeBase = "https://jobs.ge"
	// jobsgeMaxPages is a ceiling over the ~15 pages the live set fills; reaching it without the
	// repeated last page fails the crawl.
	jobsgeMaxPages = 40
	// jobsgeRequestInterval paces every request, listing and posting pages alike. The site states
	// no limit: one a second with two in flight drew 25 CloudFront 429s in ~150 requests; one
	// every 2 s drew none in 120 on a cold IP but 82 in a 12-minute run on a warm one (the shared
	// client's own retries are not paced), so the run keeps to one request every 3 s, one worker.
	jobsgeRequestInterval = 3 * time.Second
	// jobsgeMaxNewPerRun bounds the postings one run hydrates (up to two requests each, ~30
	// minutes at the pace above): a cold start of 4,400 ads drains over about fifteen runs, newest
	// first, and ~70 new ads a day fit in one.
	jobsgeMaxNewPerRun   = 300
	jobsgeDetailWorkers  = 1
	jobsgeDeadlineMargin = 5 * time.Minute
	jobsgeEnglishStub    = "See full text of this announcement in"
	jobsgeGeorgianStub   = "იხილეთ ამ განცხადების სრული ტექსტი"
)

// errJobsgeNoText marks a posting page whose text cell holds no text (an ad that is only a picture).
var errJobsgeNoText = errors.New("ad has no text")

// NewJobsGe builds the adapter over the given HTTP client.
func NewJobsGe(c HTMLGetter) Source {
	return jobsge{
		http:           c,
		limiter:        rate.NewLimiter(rate.Every(jobsgeRequestInterval), 1),
		maxNewPerRun:   jobsgeMaxNewPerRun,
		deadlineMargin: jobsgeDeadlineMargin,
		now:            time.Now,
	}
}

func (jobsge) Provider() string { return "jobsge" }

// One national catalogue, no per-tenant board id.
func (jobsge) Boardless() {}

// Every ad names its own employer, so Jobs.ge stays in the source facet and in the cross-source
// duplicate suppression set.
func (jobsge) Aggregator() {}

// A finished listing walk has seen every live ad: a page failing fails the crawl, and so does a
// walk that never reaches the repeated last page. See the fullCatalog interface.
func (jobsge) FullCatalog() {}

// jobsgePosting is one listing row.
type jobsgePosting struct {
	id        string
	title     string
	company   string
	city      string
	published *time.Time
	deadline  *time.Time
	vip       bool // from the VIP block repeated on every page, not the numbered list
}

func (p jobsgePosting) url() string { return jobsgeBase + "/en/?view=jobs&id=" + p.id }

// Fetch is the list-only fallback HydratingSource specifies: everything is unseen.
func (s jobsge) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	return s.FetchNew(ctx, e, func(string) bool { return false })
}

// FetchNew lists the live ads, refreshes the ones already stored and reads the body of up to
// maxNewPerRun of the rest, highest id (newest) first.
func (s jobsge) FetchNew(ctx context.Context, _ CompanyEntry, seen func(externalID string) bool) ([]Job, error) {
	postings, err := s.list(ctx)
	if err != nil {
		return nil, err
	}
	return hydrateNew(ctx, hydration{Provider: "jobsge", Noun: "posting", Plural: "postings", Unit: "posting pages",
		MaxNewPerRun: s.maxNewPerRun, Workers: jobsgeDetailWorkers, Deadline: s.deadlineMargin}, postings, seen, DetailGate{},
		nil,
		func(p jobsgePosting) Job {
			return Job{ExternalID: p.id, URL: p.url(), Title: p.title, Company: p.company, ApplicationDeadline: p.deadline}
		},
		func(p jobsgePosting) any { return p.id },
		s.detail)
}

// list walks /en/?page=N until a page adds no unseen id. A page past the end repeats the last
// one, so "nothing new" is the proof of the end; a page of rows already seen on its own would
// prove nothing, but the 311 rows a page holds make that the same event.
func (s jobsge) list(ctx context.Context) ([]jobsgePosting, error) {
	var out []jobsgePosting
	ids := map[string]bool{}
	for page := 1; page <= jobsgeMaxPages; page++ {
		if err := s.limiter.Wait(ctx); err != nil {
			return nil, err
		}
		root, err := s.http.GetHTML(ctx, fmt.Sprintf("%s/en/?page=%d", jobsgeBase, page))
		if err != nil {
			return nil, fmt.Errorf("jobsge: page %d: %w", page, err)
		}
		rows := jobsgeRows(root, s.now())
		added, standard := 0, 0
		for _, p := range rows {
			if !p.vip {
				standard++
			}
			if !ids[p.id] {
				ids[p.id] = true
				out = append(out, p)
				added++
			}
		}
		// A page past the end repeats the last one, so a page with no row at all is unreadable
		// (moved markup, an error page), never the end: it must not close what lies beyond it.
		if len(rows) == 0 {
			return nil, fmt.Errorf("jobsge: page %d holds no posting", page)
		}
		// The VIP block is the same on every page, so rows from it alone prove nothing: a page
		// that lost its numbered table must not read as the end.
		if standard == 0 {
			return nil, fmt.Errorf("jobsge: page %d holds no standard posting", page)
		}
		if added == 0 {
			return out, nil
		}
	}
	return nil, fmt.Errorf("jobsge: listing still not exhausted after %d pages", jobsgeMaxPages)
}

// jobsgeRows reads every ad row of a listing page, VIP and standard.
func jobsgeRows(root *html.Node, now time.Time) []jobsgePosting {
	var out []jobsgePosting
	walk(root, func(n *html.Node) bool {
		if n.Type != html.ElementNode || n.Data != "tr" {
			return true
		}
		if p, ok := jobsgeRow(n, now); ok {
			for a := n.Parent; a != nil; a = a.Parent {
				if a.Type == html.ElementNode && HasClass(a, "vipEntries") {
					p.vip = true
					break
				}
			}
			out = append(out, p)
		}
		return false
	})
	return out
}

var jobsgeAdLink = regexp.MustCompile(`^/en/\?view=jobs&id=(\d+)$`)

// jobsgeRow maps one <tr>: [fav button] [title link + city] [logo] [employer] [published] [deadline].
func jobsgeRow(tr *html.Node, now time.Time) (jobsgePosting, bool) {
	var p jobsgePosting
	var cells []*html.Node
	for c := tr.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.Data == "td" {
			cells = append(cells, c)
		}
	}
	if len(cells) < 6 {
		return p, false
	}
	var link *html.Node
	walk(cells[1], func(n *html.Node) bool {
		if link == nil && n.Type == html.ElementNode && n.Data == "a" && HasClass(n, "vip") {
			link = n
		}
		return link == nil
	})
	if link == nil {
		return p, false
	}
	m := jobsgeAdLink.FindStringSubmatch(Attr(link, "href"))
	if m == nil {
		return p, false
	}
	p.id = m[1]
	p.title = collapseSpace(textContent(link))
	if i := firstByTag(cells[1], "i"); i != nil {
		p.city = strings.TrimSpace(strings.TrimPrefix(collapseSpace(textContent(i)), "-"))
	}
	p.company = collapseSpace(textContent(cells[3]))
	p.published = jobsgeDay(collapseSpace(textContent(cells[4])), now, false, nil)
	p.deadline = jobsgeDay(collapseSpace(textContent(cells[5])), now, true, p.published)
	if p.title == "" || p.company == "" {
		return jobsgePosting{}, false
	}
	return p, true
}

// jobsgeDay reads the site's year-less "17 December". A published day is the latest such date not
// after tomorrow (Tbilisi is ahead of UTC); a deadline is the first such date not before the
// publication day (or today, without one). It returns nil for anything else.
func jobsgeDay(s string, now time.Time, deadline bool, published *time.Time) *time.Time {
	f := strings.Fields(s)
	if len(f) != 2 {
		return nil
	}
	day, err := strconv.Atoi(f[0])
	month, ok := jobsgeMonths[strings.ToLower(f[1])]
	if err != nil || !ok {
		return nil
	}
	at := func(year int) (time.Time, bool) {
		t := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
		return t, t.Day() == day // 30 February rolls into March
	}
	if !deadline {
		limit := now.Add(24 * time.Hour)
		for y := limit.Year(); y >= limit.Year()-1; y-- {
			if t, ok := at(y); ok && !t.After(limit) {
				return &t
			}
		}
		return nil
	}
	from := now.Truncate(24 * time.Hour)
	if published != nil {
		from = *published
	}
	for y := from.Year(); y <= from.Year()+1; y++ {
		if t, ok := at(y); ok && !t.Before(from) {
			return &t
		}
	}
	return nil
}

var jobsgeMonths = map[string]time.Month{
	"january": time.January, "february": time.February, "march": time.March, "april": time.April,
	"may": time.May, "june": time.June, "july": time.July, "august": time.August,
	"september": time.September, "october": time.October, "november": time.November, "december": time.December,
}

// detail reads the body of one new ad. ok=false with a nil error is the site's own answer that
// the ad is gone (404/410); an error is the absence of an answer.
func (s jobsge) detail(ctx context.Context, p jobsgePosting) (Job, bool, error) {
	body, stub, err := s.body(ctx, "en", p.id, jobsgeEnglishStub)
	if err != nil {
		if isGone(err) {
			return Job{}, false, nil
		}
		return Job{}, false, err
	}
	if stub {
		// The English page is the template; the ad itself is in Georgian. An ad with no text in
		// either language (a picture) keeps the template, which names the employer and position.
		ge, geStub, err := s.body(ctx, "ge", p.id, jobsgeGeorgianStub)
		switch {
		case errors.Is(err, errJobsgeNoText) || isGone(err):
		case err != nil:
			return Job{}, false, err
		case !geStub:
			body = ge
		}
	}
	j := Job{
		ExternalID:          p.id,
		URL:                 p.url(),
		Title:               p.title,
		Company:             p.company,
		Description:         body,
		Location:            p.location(),
		FallbackCountries:   []string{"ge"},
		PostedAt:            p.published,
		ApplicationDeadline: p.deadline,
	}
	return j, true, nil
}

func (p jobsgePosting) location() string {
	if p.city == "" {
		return ""
	}
	return p.city + ", Georgia"
}

// body reads the text cell of a posting page in one language and reports whether it is the
// other-language template. A page without the cell is unreadable, never an empty body.
func (s jobsge) body(ctx context.Context, lang, id, stubMarker string) (string, bool, error) {
	if err := s.limiter.Wait(ctx); err != nil {
		return "", false, err
	}
	root, err := s.http.GetHTML(ctx, fmt.Sprintf("%s/%s/?view=jobs&id=%s", jobsgeBase, lang, url.QueryEscape(id)))
	if err != nil {
		return "", false, err
	}
	cell := jobsgeBodyCell(root)
	if cell == nil {
		return "", false, fmt.Errorf("no ad text in the page")
	}
	inner := innerHTML(cell)
	if strings.TrimSpace(textContent(cell)) == "" {
		return "", false, errJobsgeNoText
	}
	return strings.TrimSpace(sanitizeHTML(inner)), strings.Contains(textContent(cell), stubMarker), nil
}

// jobsgeBodyCell finds the cell after the ad's title/employer/dates rows: the last <td> of the
// details table (class dtable).
func jobsgeBodyCell(root *html.Node) *html.Node {
	table := firstByClass(root, "dtable")
	if table == nil {
		return nil
	}
	var last *html.Node
	walk(table, func(n *html.Node) bool {
		if n.Type == html.ElementNode && n.Data == "td" {
			if !HasClass(n, "dtitle") {
				last = n
			}
			return false // a table inside the description is part of it, not another cell
		}
		return true
	})
	return last
}
