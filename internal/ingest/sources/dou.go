package sources

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/platform/regexp"
	xhtml "golang.org/x/net/html"
	"golang.org/x/time/rate"
)

// dou adapts DOU Vacancies (jobs.dou.ua), the Ukrainian IT job board (~6k new postings a month,
// about two thirds technical), behind a Cloudflare managed challenge that only the Scrapling
// tier passes (http + proxy). Boardless and an aggregator: the employer is read per posting. See
// providers/dou.md for what was measured.
//
// Discovery is the site's own RSS, one feed per category (/vacancies/feeds/?category=<name>, the
// newest 25 postings of it). The category names are read from the listing page's category filter
// each run, so a new category needs no release. The feed names a posting's id, address, time
// and body but not its employer, so a posting the catalogue lacks is read from its page, which
// states the employer, the title, the place and the salary; a stored one is refreshed by identity
// and costs no page.
type dou struct {
	http           douHTTP
	limiter        waiter
	maxNewPerRun   int
	deadlineMargin time.Duration
}

type douHTTP interface {
	XMLGetter
	HTMLGetter
}

const (
	douBase    = "https://jobs.dou.ua"
	douListURL = douBase + "/vacancies/"
	douFeedURL = douBase + "/vacancies/feeds/?category="
	// douRequestInterval paces every request of a run (listing, feeds and posting pages) at one
	// a second: a courtesy ceiling, not a measured limit.
	douRequestInterval = time.Second
	douDetailWorkers   = 2
	// douMaxNewPerRun bounds one run's posting pages. The site publishes ~200 postings a day and a
	// feed holds the newest 25 of its category, so a run every few days sees at most a few
	// hundred new ones.
	douMaxNewPerRun   = 400
	douDeadlineMargin = 5 * time.Minute
	// douSweepGrace: a feed shows only the newest 25 postings of a category, so a live posting
	// leaves it within days (a busy category turns over in under a day) and its absence is no
	// evidence it was closed. DOU states no lifetime for a posting; 30 days is the planning
	// horizon of the monthly flow. See providers/dou.md for what the sweep does not reach.
	douSweepGrace = 30 * 24 * time.Hour
)

// NewDOU builds the adapter over the given client.
func NewDOU(c douHTTP) Source {
	return dou{
		http:           c,
		limiter:        rate.NewLimiter(rate.Every(douRequestInterval), 1),
		maxNewPerRun:   douMaxNewPerRun,
		deadlineMargin: douDeadlineMargin,
	}
}

func (dou) Provider() string { return "dou" }

// One national board, no per-tenant id.
func (dou) Boardless() {}

// Employers post here, each named per posting.
func (dou) Aggregator() {}

func (dou) SweepGrace() time.Duration { return douSweepGrace }

// douTechCategories are the categories the site files technical work under; the rest (sales,
// marketing, HR, finance, ...) are left to the title dictionary. A posting in several feeds is
// technical when any of them is.
var douTechCategories = map[string]bool{
	".NET": true, "AI/ML": true, "Android": true, "Big Data": true, "Blockchain": true, "C++": true,
	"Data Engineer": true, "Data Science": true, "DBA": true, "DevOps": true, "Embedded": true,
	"Erlang": true, "Flutter": true, "Front End": true, "Golang": true, "iOS/macOS": true, "Java": true,
	"Node.js": true, "PHP": true, "Python": true, "QA": true, "React Native": true, "Ruby": true,
	"Rust": true, "Scala": true, "Security": true, "SysAdmin": true, "Unity": true, "Unreal Engine": true,
}

// douFeed is one category's RSS document.
type douFeed struct {
	Items []douItem `xml:"channel>item"`
}

// douItem is one feed item. The title reads "<role> в <employer>[, <salary>], <places>" and the
// description is the whole body as escaped HTML; neither is trusted for the employer, which the
// page states cleanly.
type douItem struct {
	Title   string `xml:"title"`
	Link    string `xml:"link"`
	PubDate string `xml:"pubDate"`
}

// douRow is one posting the feeds name, with the signals a feed adds.
type douRow struct {
	id       string
	url      string
	title    string
	postedAt *time.Time
	tech     bool
}

// douLinkRE matches a posting link, /companies/<slug>/vacancies/<id>/, tracking query aside.
var douLinkRE = regexp.MustCompile(`^https://jobs\.dou\.ua/companies/([^/?#]+)/vacancies/(\d+)/?(?:[?#].*)?$`)

// douPosting returns a feed link's posting id and canonical address, or "" for a link that is
// not a posting.
func douPosting(link string) (id, canonical string) {
	m := douLinkRE.FindStringSubmatch(strings.TrimSpace(link))
	if m == nil {
		return "", ""
	}
	return m[2], douBase + "/companies/" + m[1] + "/vacancies/" + m[2] + "/"
}

// Fetch is the list-only fallback HydratingSource specifies: everything is unseen.
func (s dou) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	return s.FetchNew(ctx, e, func(string) bool { return false })
}

// FetchNew reads every category feed, refreshes the postings already stored, and reads up to
// maxNewPerRun pages of the rest, in feed order.
func (s dou) FetchNew(ctx context.Context, _ CompanyEntry, seen func(externalID string) bool) ([]Job, error) {
	rows, err := s.rows(ctx)
	if err != nil {
		return nil, err
	}
	return hydrateNew(ctx, hydration{Provider: "dou", Noun: "posting", Plural: "postings", Unit: "posting pages",
		MaxNewPerRun: s.maxNewPerRun, Workers: douDetailWorkers, Deadline: s.deadlineMargin}, rows, seen, DetailGate{},
		nil,
		douBaseJob,
		func(r douRow) any { return r.id },
		s.detail)
}

// rows lists the postings of every category feed, once each. One feed failing costs only its
// category for the run (a later run reads it); every feed failing, or the feeds naming no
// posting, fails the crawl.
func (s dou) rows(ctx context.Context) ([]douRow, error) {
	cats, err := s.categories(ctx)
	if err != nil {
		return nil, err
	}
	var rows []douRow
	index := map[string]int{}
	failed := 0
	for _, cat := range cats {
		items, err := s.feed(ctx, cat)
		if err != nil {
			failed++
			log.Printf("dou: category %q feed failed; skipping it this run: %v", cat, err)
			continue
		}
		for _, it := range items {
			id, link := douPosting(it.Link)
			if id == "" {
				continue
			}
			if i, dup := index[id]; dup {
				rows[i].tech = rows[i].tech || douTechCategories[cat]
				continue
			}
			index[id] = len(rows)
			rows = append(rows, douRow{
				id:       id,
				url:      link,
				title:    collapseSpace(html.UnescapeString(it.Title)),
				postedAt: NotFuture(parseLayout(time.RFC1123Z, strings.TrimSpace(it.PubDate))),
				tech:     douTechCategories[cat],
			})
		}
	}
	if failed == len(cats) {
		return nil, fmt.Errorf("dou: all %d category feeds failed", failed)
	}
	if len(rows) == 0 {
		return nil, errors.New("dou: feeds name no posting")
	}
	return rows, nil
}

// categories reads the category names off the listing page's filter.
func (s dou) categories(ctx context.Context) ([]string, error) {
	if err := s.limiter.Wait(ctx); err != nil {
		return nil, err
	}
	root, err := s.http.GetHTML(ctx, douListURL)
	if err != nil {
		return nil, fmt.Errorf("dou: listing: %w", err)
	}
	var cats []string
	walk(root, func(n *xhtml.Node) bool {
		if n.Type != xhtml.ElementNode || n.Data != "select" || Attr(n, "name") != "category" {
			return true
		}
		for o := n.FirstChild; o != nil; o = o.NextSibling {
			if v := strings.TrimSpace(Attr(o, "value")); o.Type == xhtml.ElementNode && o.Data == "option" && v != "" {
				cats = append(cats, v)
			}
		}
		return false
	})
	if len(cats) == 0 {
		return nil, errors.New("dou: listing page names no category")
	}
	return cats, nil
}

func (s dou) feed(ctx context.Context, category string) ([]douItem, error) {
	if err := s.limiter.Wait(ctx); err != nil {
		return nil, err
	}
	var f douFeed
	if err := s.http.GetXML(ctx, douFeedURL+url.QueryEscape(category), &f); err != nil {
		return nil, err
	}
	return f.Items, nil
}

// douBaseJob is the Job the feed alone supports; it carries no employer, so it is only ever
// yielded as the identity of a stored posting.
func douBaseJob(r douRow) Job {
	return Job{ExternalID: r.id, URL: r.url, Title: r.title, PostedAt: r.postedAt, IsTechHint: r.tech}
}

// detail reads one posting page. A page the site answers 404 or 410 for is gone and not yielded;
// any other failure defers the posting to a later run.
func (s dou) detail(ctx context.Context, r douRow) (Job, bool, error) {
	if err := s.limiter.Wait(ctx); err != nil {
		return Job{}, false, err
	}
	root, err := s.http.GetHTML(ctx, r.url)
	if err != nil {
		if isGone(err) {
			return Job{}, false, nil
		}
		return Job{}, false, err
	}
	p, ok := douParsePage(root)
	if !ok {
		return Job{}, false, errNoPosting
	}
	job := douBaseJob(r)
	job.Title, job.Company, job.Description = p.title, p.company, p.body
	job.Location, job.Remote, job.WorkMode = p.place, p.remote, p.workMode
	job.Countries = countriesFromCodes(p.countries)
	if job.Countries == nil {
		job.FallbackCountries = p.fallbackCountries
	}
	if p.salaryCurrency != "" {
		job.SalaryMin, job.SalaryMax = p.salaryMin, p.salaryMax
		job.SalaryCurrency, job.SalaryPeriod = p.salaryCurrency, "month"
	}
	return job, true, nil
}

// douPage is what a posting page states.
type douPage struct {
	title, company, body, place string
	remote                      bool
	workMode                    string
	countries                   []string
	fallbackCountries           []string
	salaryMin, salaryMax        *int
	salaryCurrency              string
}

// douParsePage reads the employer, title, place, salary and body off a posting page. ok is false
// for a page that carries no title, no employer or no body.
func douParsePage(root *xhtml.Node) (douPage, bool) {
	var p douPage
	var company, body, place, salary *xhtml.Node
	var title *xhtml.Node
	walk(root, func(n *xhtml.Node) bool {
		if n.Type != xhtml.ElementNode {
			return true
		}
		switch {
		case n.Data == "div" && hasClass(n, "l-n") && company == nil:
			for a := n.FirstChild; a != nil && company == nil; a = a.NextSibling {
				if a.Type == xhtml.ElementNode && a.Data == "a" && !hasClass(a, "all-v") {
					company = a
				}
			}
		case n.Data == "h1" && hasClass(n, "g-h2") && title == nil:
			title = n
		case n.Data == "span" && hasClass(n, "place") && place == nil:
			place = n
		case n.Data == "span" && hasClass(n, "salary") && salary == nil:
			salary = n
		case n.Data == "div" && hasClass(n, "vacancy-section") && body == nil:
			body = n
		}
		return true
	})
	if company == nil || title == nil || body == nil {
		return douPage{}, false
	}
	p.company, p.title = collapseSpace(textContent(company)), collapseSpace(textContent(title))
	p.body = strings.TrimSpace(sanitizeHTML(innerHTML(body)))
	if p.company == "" || p.title == "" || p.body == "" {
		return douPage{}, false
	}
	if place != nil {
		p.place = collapseSpace(textContent(place))
		douPlace(&p)
	}
	if salary != nil {
		p.salaryMin, p.salaryMax, p.salaryCurrency = douSalary(textContent(salary))
	}
	return p, true
}

// douCountryCodes maps the country names the site writes in brackets after a city ("Варшава
// (Польща)") to ISO codes; a name not listed leaves the place's country unstated.
var douCountryCodes = map[string]string{
	"Польща": "pl", "Чехія": "cz", "Німеччина": "de", "Португалія": "pt", "Іспанія": "es", "Кіпр": "cy",
	"Литва": "lt", "Латвія": "lv", "Естонія": "ee", "Румунія": "ro", "Болгарія": "bg", "Словаччина": "sk",
	"Угорщина": "hu", "Великобританія": "gb", "США": "us", "Канада": "ca", "Нідерланди": "nl",
	"Чорногорія": "me", "Сербія": "rs", "Грузія": "ge", "Вірменія": "am", "Туреччина": "tr", "ОАЕ": "ae",
	"Ізраїль": "il", "Італія": "it", "Франція": "fr", "Австрія": "at", "Швейцарія": "ch", "Ірландія": "ie",
	"Бельгія": "be", "Данія": "dk", "Швеція": "se", "Норвегія": "no", "Фінляндія": "fi", "Хорватія": "hr",
	"Словенія": "si", "Греція": "gr", "Молдова": "md",
}

const (
	douRemoteWord = "віддалено"
	douAbroadWord = "за кордоном"
)

// douPlace reads the place line, a comma list of Ukrainian cities, "City (Country)" abroad, and
// the words "віддалено" (remote) and "за кордоном" (abroad). Cities without brackets are in
// Ukraine. A line that is only remote and abroad words is a remote posting; any other line that
// allows remote work leaves the arrangement unstated, as the line names offices too.
func douPlace(p *douPage) {
	onlyWords := true
	ukraine := false
	bracketed := false
	for _, tok := range strings.Split(p.place, ",") {
		tok = collapseSpace(tok)
		switch {
		case tok == "":
		case tok == douRemoteWord:
			p.remote = true
		case tok == douAbroadWord:
		case strings.HasSuffix(tok, ")") && strings.Contains(tok, "("):
			onlyWords = false
			bracketed = true
			name := tok[strings.LastIndex(tok, "(")+1 : len(tok)-1]
			if code, ok := douCountryCodes[collapseSpace(name)]; ok {
				p.countries = append(p.countries, code)
			}
		default:
			onlyWords = false
			ukraine = true
		}
	}
	if ukraine {
		p.countries = append(p.countries, "ua")
	}
	if p.remote && onlyWords {
		p.workMode = "remote"
	}
	if len(p.countries) == 0 && !bracketed && !strings.Contains(p.place, douAbroadWord) {
		// A remote-only posting names no country; the board's whole audience is Ukrainian. A
		// bracketed country the table lacks is a stated foreign place, not a missing one.
		p.fallbackCountries = []string{"ua"}
	}
}

var douSalaryRE = regexp.MustCompile(`([$€£])\s*(\d[\d\s]*)(?:[–-]\s*(\d[\d\s]*))?`)

// douSalary reads the salary badge ("$1500–3000", "від $6000"), always a monthly figure in the
// currency its sign names. A one-sided figure sets both bounds to it only when the site states
// no direction ("$3000"); "від" (from) and "до" (up to) leave the other bound unstated.
func douSalary(text string) (lo, hi *int, currency string) {
	text = strings.ReplaceAll(strings.ReplaceAll(text, " ", " "), "&nbsp;", " ")
	m := douSalaryRE.FindStringSubmatch(text)
	if m == nil {
		return nil, nil, ""
	}
	num := func(s string) *int {
		n, err := strconv.Atoi(strings.Join(strings.Fields(s), ""))
		if err != nil || n <= 0 {
			return nil
		}
		return &n
	}
	first, second := num(m[2]), num(m[3])
	switch {
	case first == nil:
		return nil, nil, ""
	case second != nil:
		lo, hi = first, second
	case strings.Contains(text, "до"):
		hi = first
	case strings.Contains(text, "від"):
		lo = first
	default:
		lo, hi = first, first
	}
	return lo, hi, map[string]string{"$": "USD", "€": "EUR", "£": "GBP"}[m[1]]
}
