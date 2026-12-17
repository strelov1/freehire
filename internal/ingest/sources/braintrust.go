package sources

import (
	"context"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/platform/regexp"
	"golang.org/x/net/html"
	"golang.org/x/time/rate"
)

// braintrust adapts Braintrust (usebraintrust.com), a talent marketplace whose public job list
// shows the open engagements of named clients (Google DeepMind, Deloitte, Etsy, Carrier ...) next
// to AI-training contracts placed through staffing vendors (Turing, Outlier, DATAmundi). Boardless
// and a multi-company aggregator. See providers/braintrust.md for what was measured, and
// .out-of-scope/freelance-marketplaces-as-sources.md for why it qualifies (a public, keyless
// listing naming each client; the Hubstaff Talent precedent).
//
// THE LIST IS SHORT. The header counts "2,266 job openings" and every filter echoes a count, but
// the pages hold ~170 postings in total (9 pages of 20, the last one short) and a page past the
// end serves the FIRST page again: the same 169 ids came back unfiltered and as the union of the
// job_type, country and remote filters. The rest of the count is closed postings, whose pages
// still answer ("This job is closed"). So the listing IS the live set, and the walk ends on the
// first page that adds no unseen id.
//
// The cards carry company, title, job type, pay, places and skills, and the page's flight payload
// carries each posting's creation time; the body is only on the posting page, which is read for
// postings the catalogue lacks. robots.txt disallows /api, which is never called.
type braintrust struct {
	http interface {
		TextGetter
		HTMLGetter
	}
	limiter        waiter
	maxNewPerRun   int
	deadlineMargin time.Duration
}

const (
	braintrustBase = "https://app.usebraintrust.com"
	// braintrustMaxPages is a ceiling over the 9 pages of the live list; reaching it without a
	// repeated page fails the crawl.
	braintrustMaxPages = 40
	// braintrustRequestInterval is the one request a second the site's robots.txt names no limit
	// for and a courtesy toward a Next.js app that renders ~380 KB per list page.
	braintrustRequestInterval = time.Second
	braintrustMaxNewPerRun    = 400
	braintrustDetailWorkers   = 2
	braintrustDeadlineMargin  = 5 * time.Minute
	// braintrustAnonymous is the label the platform files an undisclosed client under. Many
	// unrelated clients share it, so it would be one company that is none of them.
	braintrustAnonymous = "leading ai lab"
)

// NewBraintrust builds the adapter over the given HTTP client.
func NewBraintrust(c interface {
	TextGetter
	HTMLGetter
}) Source {
	return braintrust{
		http:           c,
		limiter:        rate.NewLimiter(rate.Every(braintrustRequestInterval), 1),
		maxNewPerRun:   braintrustMaxNewPerRun,
		deadlineMargin: braintrustDeadlineMargin,
	}
}

func (braintrust) Provider() string { return "braintrust" }

// One marketplace catalogue, no per-tenant board id.
func (braintrust) Boardless() {}

// Every posting names its client, so Braintrust stays in the source facet and in the
// cross-source duplicate suppression set.
func (braintrust) Aggregator() {}

// A finished walk has seen every open posting: any page failing fails the crawl and a walk that
// never reaches the repeated page does too. See the fullCatalog interface.
func (braintrust) FullCatalog() {}

// braintrustCard is one list row.
type braintrustCard struct {
	id         string
	company    string
	title      string
	jobType    string // "Freelance" | "Employee"
	rate       string
	location   string
	hours      int
	created    *time.Time
	anonymised bool
}

func (c braintrustCard) url() string { return braintrustBase + "/jobs/" + c.id }

// Fetch is the list-only fallback HydratingSource specifies: everything is unseen.
func (s braintrust) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	return s.FetchNew(ctx, e, func(string) bool { return false })
}

// FetchNew lists the open postings, refreshes the ones already stored and reads the page of up to
// maxNewPerRun of the rest.
func (s braintrust) FetchNew(ctx context.Context, _ CompanyEntry, seen func(externalID string) bool) ([]Job, error) {
	cards, err := s.list(ctx)
	if err != nil {
		return nil, err
	}
	return hydrateNew(ctx, hydration{Provider: "braintrust", Noun: "posting", Plural: "postings", Unit: "posting pages",
		MaxNewPerRun: s.maxNewPerRun, Workers: braintrustDetailWorkers, Deadline: s.deadlineMargin}, cards, seen, DetailGate{},
		nil,
		func(c braintrustCard) Job {
			return Job{ExternalID: c.id, URL: c.url(), Title: c.title, Company: c.company}
		},
		func(c braintrustCard) any { return c.id },
		s.detail)
}

// list walks /jobs?page=N until a page adds no unseen id. Postings filed under the anonymising
// label are counted and left out.
func (s braintrust) list(ctx context.Context) ([]braintrustCard, error) {
	var out []braintrustCard
	ids := map[string]bool{}
	anonymous := 0
	for page := 1; page <= braintrustMaxPages; page++ {
		if err := s.limiter.Wait(ctx); err != nil {
			return nil, err
		}
		raw, err := s.http.GetText(ctx, fmt.Sprintf("%s/jobs?page=%d", braintrustBase, page))
		if err != nil {
			return nil, fmt.Errorf("braintrust: page %d: %w", page, err)
		}
		root, err := html.Parse(strings.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("braintrust: page %d: %w", page, err)
		}
		cards := braintrustCards(root, braintrustCreated(raw))
		// Past the end the site repeats page 1, so a page with no card at all is unreadable
		// (moved markup, a shell page), never the end: it must not close what lies beyond it.
		if len(cards) == 0 {
			return nil, fmt.Errorf("braintrust: page %d holds no posting", page)
		}
		added := 0
		for _, c := range cards {
			if ids[c.id] {
				continue
			}
			// An identified card that lost its title or employer is a listed posting the crawl
			// cannot read; leaving it out would let the sweep close it as absent.
			if c.title == "" || c.company == "" {
				return nil, fmt.Errorf("braintrust: page %d: posting %s has no title or employer", page, c.id)
			}
			ids[c.id] = true
			added++
			if c.anonymised {
				anonymous++
				continue
			}
			out = append(out, c)
		}
		if added == 0 {
			if anonymous > 0 {
				log.Printf("braintrust: %d of %d open postings left out: client undisclosed", anonymous, len(ids))
			}
			return out, nil
		}
	}
	return nil, fmt.Errorf("braintrust: listing still not exhausted after %d pages", braintrustMaxPages)
}

// braintrustCreatedRE reads the creation time the page's flight payload attaches to each card's
// apply control: {"jobId":"18102","created":"2026-12-11T14:56:21.628Z", ...}, inside a JS string,
// so every quote is backslash-escaped.
var braintrustCreatedRE = regexp.MustCompile(`\\"jobId\\":\\"(\d+)\\",\\"created\\":\\"([^"\\]+)\\"`)

func braintrustCreated(raw string) map[string]*time.Time {
	out := map[string]*time.Time{}
	for _, m := range braintrustCreatedRE.FindAllStringSubmatch(raw, -1) {
		if t := parseRFC3339OrDate(m[2]); t != nil {
			out[m[1]] = t
		}
	}
	return out
}

var braintrustHours = regexp.MustCompile(`^(\d+)\s*hrs?/wk$`)

func braintrustCards(root *html.Node, created map[string]*time.Time) []braintrustCard {
	var out []braintrustCard
	walk(root, func(n *html.Node) bool {
		if n.Type != html.ElementNode || n.Data != "article" || Attr(n, "data-job-card") == "" {
			return true
		}
		c := braintrustCard{id: Attr(n, "data-job-card"), created: created[Attr(n, "data-job-card")]}
		if panel := braintrustByAttr(n, "data-employer-panel"); panel != nil {
			if p := firstByTag(panel, "p"); p != nil {
				c.company = collapseSpace(Attr(p, "title"))
				if c.company == "" {
					c.company = collapseSpace(textContent(p))
				}
			}
		}
		if h3 := firstByTag(n, "h3"); h3 != nil {
			c.title = collapseSpace(textContent(h3))
		}
		if b := braintrustByAttr(n, "data-card-budget"); b != nil {
			c.rate = collapseSpace(textContent(b))
		}
		// The first badge reads "Freelance" or "Employee".
		walk(n, func(m *html.Node) bool {
			if c.jobType == "" && m.Type == html.ElementNode && m.Data == "span" {
				if t := collapseSpace(textContent(m)); t == "Freelance" || t == "Employee" {
					c.jobType = t
				}
			}
			return c.jobType == ""
		})
		// The facts list: places, then a time zone, then hours a week (which may be missing).
		if ul := firstByTag(n, "ul"); ul != nil {
			first := true
			for li := ul.FirstChild; li != nil; li = li.NextSibling {
				if li.Type != html.ElementNode || li.Data != "li" {
					continue
				}
				t := collapseSpace(textContent(li))
				if m := braintrustHours.FindStringSubmatch(t); m != nil {
					c.hours, _ = strconv.Atoi(m[1])
				} else if first {
					c.location = t
				}
				first = false
			}
		}
		c.anonymised = strings.EqualFold(c.company, braintrustAnonymous)
		out = append(out, c) // an incomplete card is the list's to refuse, not to drop
		return false
	})
	return out
}

// braintrustByAttr returns the first element carrying the attribute, whatever its value.
func braintrustByAttr(root *html.Node, attr string) *html.Node {
	var found *html.Node
	walk(root, func(n *html.Node) bool {
		if found != nil {
			return false
		}
		if n.Type == html.ElementNode {
			for _, a := range n.Attr {
				if a.Key == attr {
					found = n
					return false
				}
			}
		}
		return true
	})
	return found
}

// braintrustRate reads the card's pay: "$45 – 55/hr", "$145/hr", "$170k – 200k/yr", "$170,000 – $200,000/yr".
var braintrustRate = regexp.MustCompile(`^\$\s*([\d.,]+)\s*(k?)(?:\s*[–-]\s*\$?\s*([\d.,]+)\s*(k?))?\s*/\s*(hr|yr|mo|wk|day)$`)

func braintrustSalary(label string) (min, max *int, period string) {
	m := braintrustRate.FindStringSubmatch(strings.TrimSpace(label))
	if m == nil {
		return nil, nil, ""
	}
	period = map[string]string{"hr": "hour", "yr": "year", "mo": "month", "wk": "", "day": "day"}[m[5]]
	if period == "" {
		return nil, nil, ""
	}
	num := func(v, k string) (int, bool) {
		f, err := strconv.ParseFloat(strings.ReplaceAll(v, ",", ""), 64)
		if err != nil || f <= 0 {
			return 0, false
		}
		if k == "k" {
			f *= 1000
		}
		return int(f + 0.5), true
	}
	lo, ok := num(m[1], m[2])
	if !ok {
		return nil, nil, ""
	}
	hi := lo
	if m[3] != "" {
		secondK := m[4]
		firstK := m[2]
		// "$100 – 150k/yr": the suffix is written once, on the second figure.
		if firstK == "" && secondK == "k" && lo < 1000 {
			firstK = "k"
		}
		var ok2 bool
		if lo, ok = num(m[1], firstK); !ok {
			return nil, nil, ""
		}
		if hi, ok2 = num(m[3], secondK); !ok2 || hi < lo {
			return nil, nil, ""
		}
	}
	return &lo, &hi, period
}

// detail reads the posting page of one new card. ok=false with a nil error is the platform's own
// answer that the posting is gone (404, or a page that says it is closed).
func (s braintrust) detail(ctx context.Context, c braintrustCard) (Job, bool, error) {
	if err := s.limiter.Wait(ctx); err != nil {
		return Job{}, false, err
	}
	root, err := s.http.GetHTML(ctx, c.url())
	if err != nil {
		if isGone(err) {
			return Job{}, false, nil
		}
		return Job{}, false, err
	}
	if braintrustClosed(root) {
		return Job{}, false, nil
	}
	desc := braintrustDescription(root)
	if desc == nil || strings.TrimSpace(textContent(desc)) == "" {
		return Job{}, false, fmt.Errorf("no job description in the page")
	}
	facts := braintrustFacts(root)
	j := Job{
		ExternalID:  c.id,
		URL:         c.url(),
		Title:       c.title,
		Company:     c.company,
		Description: sanitizeHTML(innerHTML(desc)),
		Location:    c.location,
		PostedAt:    c.created,
	}
	if loc := facts["Location"]; loc != "" {
		j.Location = loc
	}
	if site := braintrustCompanySite(root); site != "" {
		j.CompanyWebsite = site
	}
	hours := c.hours
	if m := braintrustHours.FindStringSubmatch(facts["Hours per week"]); m != nil {
		hours, _ = strconv.Atoi(m[1])
	}
	switch c.jobType {
	case "Freelance":
		j.EmploymentType = "contract"
	case "Employee":
		j.EmploymentType = "full_time"
		if hours > 0 && hours < 30 {
			j.EmploymentType = "part_time"
		}
	}
	if lo, hi, period := braintrustSalary(c.rate); lo != nil {
		j.SalaryMin, j.SalaryMax, j.SalaryCurrency, j.SalaryPeriod = lo, hi, "USD", period
	}
	return j, true, nil
}

// braintrustClosed reports the page's own statement that the posting is closed.
func braintrustClosed(root *html.Node) bool {
	closed := false
	walk(root, func(n *html.Node) bool {
		if n.Type == html.ElementNode && (n.Data == "h2" || n.Data == "h1") &&
			strings.EqualFold(collapseSpace(textContent(n)), "This job is closed") {
			closed = true
		}
		return !closed
	})
	return closed
}

// braintrustDescription is the block after the "Job description" heading, or nil.
func braintrustDescription(root *html.Node) *html.Node {
	var out *html.Node
	walk(root, func(n *html.Node) bool {
		if out != nil {
			return false
		}
		if n.Type == html.ElementNode && n.Data == "h2" && collapseSpace(textContent(n)) == "Job description" {
			for sib := n.NextSibling; sib != nil; sib = sib.NextSibling {
				if sib.Type == html.ElementNode {
					out = sib
					break
				}
			}
			return false
		}
		return true
	})
	return out
}

// braintrustFacts reads the page's <dt>/<dd> pairs (Location, Time zone, Hours per week, Rate ...).
func braintrustFacts(root *html.Node) map[string]string {
	out := map[string]string{}
	walk(root, func(n *html.Node) bool {
		if n.Type == html.ElementNode && n.Data == "dt" {
			for sib := n.NextSibling; sib != nil; sib = sib.NextSibling {
				if sib.Type == html.ElementNode && sib.Data == "dd" {
					k := collapseSpace(textContent(n))
					if _, dup := out[k]; !dup {
						out[k] = collapseSpace(textContent(sib))
					}
					break
				}
			}
		}
		return true
	})
	return out
}

// braintrustCompanySite is the client's own website from the "More About" panel.
func braintrustCompanySite(root *html.Node) string {
	panel := braintrustByAttr(root, "data-job-company")
	if panel == nil {
		return ""
	}
	site := ""
	walk(panel, func(n *html.Node) bool {
		if site == "" && n.Type == html.ElementNode && n.Data == "a" && Attr(n, "target") == "_blank" {
			if href := Attr(n, "href"); strings.HasPrefix(href, "https://") || strings.HasPrefix(href, "http://") {
				site = href
			}
		}
		return site == ""
	})
	return site
}
