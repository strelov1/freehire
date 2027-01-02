package sources

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/strelov1/freehire/internal/platform/regexp"
	xhtml "golang.org/x/net/html"
	"golang.org/x/time/rate"
)

// pandape adapts Pandapé, the ATS InfoJobs sells in Brazil and Computrabajo sells across the
// rest of Latin America: one <tenant>.<domain> career site per employer, and a board is that
// tenant label. The two deployments use separate domains and tenant namespaces (a Brazilian
// tenant 404s on the Latin-American domain), so each is its own provider (pandapeDomain). See
// the "Pandapé traps" section of AGENTS.md.
//
// The career site renders its first 20 vacancies; its own "load more" button POSTs
// /ListVacancies, which answers JSON carrying the page's vacancy cards as an HTML fragment, the
// tenant's total ("subtotal") and an isLast flag. The cards carry no body, so this is a
// HydratingSource over each vacancy's /Detail/<id> page, which server-renders the description
// and (usually) a schema.org JobPosting.
type pandape struct {
	domain         pandapeDomain
	http           pandapeHTTP
	limiter        waiter
	maxNewPerBoard int
}

type pandapeHTTP interface {
	FormJSONPoster
	HTMLGetter
	HTMLResolvedGetter
}

// pandapeDomain is one Pandapé deployment.
type pandapeDomain struct {
	provider string
	// host is the career-site domain every tenant is a subdomain of.
	host string
	// templatedJobPosting marks a deployment whose JobPosting is filled from a Brazilian
	// template, not from the vacancy: on the Latin-American domain it says addressCountry BR,
	// currency BRL and partial-time whatever the vacancy is, cuts the last letter off a locality
	// with no region ("Ayacuch"), and some pages carry none. There only datePosted and the salary
	// bounds are read from it; the place comes from the card, the country from the page's analytics
	// props, the currency from that country.
	templatedJobPosting bool
}

var (
	// pandapeBrazil is InfoJobs Brasil's deployment. The same tenant answers on
	// pandape.catho.com.br too (identical listing), so one host is canonical.
	pandapeBrazil = pandapeDomain{provider: "pandape", host: "pandape.infojobs.com.br"}
	// pandapeLatam is Computrabajo's deployment across Spanish-speaking Latin America (Chile,
	// Peru, Colombia, Mexico, ...); each tenant states its own country.
	pandapeLatam = pandapeDomain{provider: "pandapelatam", host: "pandape.computrabajo.com", templatedJobPosting: true}
)

// pandapePageSize is the listing page size. The server ignores anything larger (PageSize=200
// still answers 20 cards), so asking for more only hides the real page size.
const pandapePageSize = 20

// pandapeMaxPages is the pager's own window: it serves 500 pages (10,000 vacancies) and no
// more; page 501 answers {"isLast": true} with no cards. A tenant stating more is listed province
// by province (listByProvince).
const pandapeMaxPages = 500

// PandapeListingWindow is how many vacancies the pager can list for one tenant, or one province of
// it. Exported for cmd/harvest-boards, which does not propose a tenant stating more.
const PandapeListingWindow = pandapeMaxPages * pandapePageSize

// PandapeRequestInterval paces every request of a run, listing and detail alike: one origin
// serves every tenant and answers a burst with a 403 (not a 429, so the client's per-host
// backoff never sees it). About 2 requests a second sustained passed; 6-7 a second drew 403s
// that cleared within seconds. That is the rate observed to pass, not a known limit. Exported
// because cmd/harvest-boards probes the same origin and must hold the same pace.
const PandapeRequestInterval = 500 * time.Millisecond

// pandapeMaxNewPerBoard bounds how many unseen vacancies one board's crawl hydrates, so the
// first crawl of a huge tenant cannot hold the paced run while every other board waits.
// Vacancies past the bound are not yielded, so nothing is stored for them; the next run
// hydrates the next slice.
const pandapeMaxNewPerBoard = 300

// NewPandape builds the adapter for InfoJobs Brasil's Pandapé over the shared client.
func NewPandape(c pandapeHTTP) Source { return newPandape(pandapeBrazil, c) }

// NewPandapeLatam builds the adapter for Computrabajo's Latin-American Pandapé.
func NewPandapeLatam(c pandapeHTTP) Source { return newPandape(pandapeLatam, c) }

func newPandape(d pandapeDomain, c pandapeHTTP) pandape {
	return pandape{
		domain:         d,
		http:           c,
		limiter:        rate.NewLimiter(rate.Every(PandapeRequestInterval), 1),
		maxNewPerBoard: pandapeMaxNewPerBoard,
	}
}

func (s pandape) Provider() string { return s.domain.provider }

// fullBoardListing: every page states the tenant's total and whether it is the last; the walk
// ends only on isLast and fails unless the distinct vacancies read reach the stated total, but for
// pandapeMayMiss. Any page failing, an empty page before the end, and the page cap all fail the crawl.
func (pandape) FullBoardListing() {}

// emptyBoardListing: an unknown tenant answers 404, and an emptied one answers 200 with the
// site's own "no vacancies" card, believed only after listHalves got it twice more.
func (pandape) EmptyBoardListing() {}

// pandapePage is the pager's answer.
type pandapePage struct {
	View     string `json:"view"`
	IsLast   *bool  `json:"isLast"`
	Subtotal *int   `json:"subtotal"`
}

// pandapeNoVacancies marks the card ("Sem resultados. Não há vagas") the pager answers with when
// it has nothing to list. That answer states no total.
const pandapeNoVacancies = `id="CardNoResults"`

// pandapeRows is one listing page, read.
type pandapeRows struct {
	cards []pandapeCard
	last  bool
	total int
	none  bool // the page is the pandapeNoVacancies card
}

// pandapeCard is one vacancy card of the listing: the title and the icon-tagged facts.
// Schedule and Salary are read only on the Latin-American domain, where the JobPosting's are
// a template's.
type pandapeCard struct {
	ID, Title, Location, WorkMode, Contract, Schedule, Salary string
}

var pandapeBoard = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

func (s pandape) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	return s.FetchNew(ctx, e, func(string) bool { return false })
}

// FetchNew lists the tenant's whole career site, refreshes the vacancies already stored and
// hydrates up to maxNewPerBoard of the rest.
func (s pandape) FetchNew(ctx context.Context, e CompanyEntry, seen func(externalID string) bool) ([]Job, error) {
	board := strings.ToLower(strings.TrimSpace(e.Board))
	if !pandapeBoard.MatchString(board) {
		return nil, fmt.Errorf("pandape: board %q is not a tenant label", e.Board)
	}
	cards, err := s.list(ctx, board)
	if err != nil {
		return nil, err
	}
	return s.hydrate(ctx, board, e, cards, seen)
}

func (d pandapeDomain) site(board string) string { return "https://" + board + "." + d.host }

func (d pandapeDomain) vacancyURL(board, id string) string { return d.site(board) + "/Detail/" + id }

func (s pandape) list(ctx context.Context, board string) ([]pandapeCard, error) {
	cards, err := s.listPart(ctx, board, "")
	var past pandapePastWindow
	if errors.As(err, &past) {
		return s.listByProvince(ctx, board, int(past))
	}
	return cards, err
}

// pandapeMayMiss is how many of the stated vacancies a walk may miss. One taken down while the walk
// runs moves the rest up a place, and the walk skips the one that crosses a page: in the five weeks
// to 2027-01-02 that failed 66 walks over 1 to 13 of up to 8,493. A page missed still fails.
func pandapeMayMiss(total int) int { return min(total/100, pandapePageSize-1) }

// listPart lists the tenant's vacancies in one province, or all of them when it is empty.
func (s pandape) listPart(ctx context.Context, board, province string) ([]pandapeCard, error) {
	var cards []pandapeCard
	ids := map[string]bool{}
	total := -1
	for page := 1; ; page++ {
		if page > pandapeMaxPages {
			return nil, fmt.Errorf("pandape: no end of the listing after %d pages", pandapeMaxPages)
		}
		rows, err := s.listPage(ctx, board, province, page, pandapePageSize)
		if err == nil && rows.none {
			rows, err = s.listHalves(ctx, board, province, page)
		}
		if err != nil {
			var se *StatusError
			if page == 1 && errors.As(err, &se) && se.Code == http.StatusNotFound {
				return nil, s.noListing(ctx, board)
			}
			return nil, fmt.Errorf("pandape: page %d: %w", page, err)
		}
		if page == 1 {
			if rows.none {
				return nil, nil // no vacancies now
			}
			total = rows.total
			if total > PandapeListingWindow {
				return nil, pandapePastWindow(total)
			}
		}
		for _, c := range rows.cards {
			if !ids[c.ID] {
				ids[c.ID] = true
				cards = append(cards, c)
			}
		}
		if rows.last {
			// More than the total is fine — a vacancy published mid-walk shifts the pages and
			// the total was read before it existed. Fewer is a walk that missed some.
			if total-len(cards) > pandapeMayMiss(total) {
				return nil, fmt.Errorf("pandape: read %d vacancies, the career site states %d", len(cards), total)
			}
			return cards, nil
		}
		// The empty-page proof is the RAW card count: a page of already-seen cards (a re-served
		// page) is not proof that nothing follows it.
		if len(rows.cards) == 0 {
			return nil, fmt.Errorf("pandape: page %d is empty before the last page (%d of %d)", page, len(cards), total)
		}
	}
}

// noListing says why a tenant's pager answered 404, which a live one never does. An unknown tenant
// answers every address so, with the platform's "A Página de Carreiras desta empresa não está mais
// disponível no Pandapé" page. A renamed one redirects every address to its new label; the client
// follows a redirected POST with a GET, and the pager there has none. Its vacancies stay open under
// the new label, so it is not gone. The front page tells the two apart.
func (s pandape) noListing(ctx context.Context, board string) error {
	if err := s.limiter.Wait(ctx); err != nil {
		return err
	}
	site := s.domain.site(board) + "/"
	_, final, err := s.http.GetHTMLResolved(ctx, site)
	switch {
	case isGone(err):
		return fmt.Errorf("pandape: board %q: %w", board, ErrBoardGone)
	case err != nil:
		return fmt.Errorf("pandape: board %q has no listing, and its front page was not read: %w", board, err)
	case strings.HasPrefix(final, site):
		return fmt.Errorf("pandape: board %q has no listing, but its front page is served", board)
	}
	return fmt.Errorf("pandape: board %q: %w: %s", board, ErrBoardMoved, final)
}

// listPage reads one page of the listing, or of one province's part of it, at size vacancies a page.
func (s pandape) listPage(ctx context.Context, board, province string, page, size int) (pandapeRows, error) {
	if err := s.limiter.Wait(ctx); err != nil {
		return pandapeRows{}, err
	}
	var resp pandapePage
	form := url.Values{"PageNumber": {strconv.Itoa(page)}, "PageSize": {strconv.Itoa(size)}}
	if province != "" {
		form.Set("IdLocation2List", province)
	}
	if err := s.http.PostFormJSON(ctx, s.domain.site(board)+"/ListVacancies", form, &resp); err != nil {
		return pandapeRows{}, err
	}
	cards, err := parsePandapeCards(resp.View)
	if err != nil {
		return pandapeRows{}, err
	}
	if len(cards) == 0 && resp.IsLast != nil && *resp.IsLast && strings.Contains(resp.View, pandapeNoVacancies) {
		return pandapeRows{last: true, none: true}, nil
	}
	if resp.IsLast == nil || resp.Subtotal == nil {
		return pandapeRows{}, errors.New("no isLast/subtotal")
	}
	return pandapeRows{cards: cards, last: *resp.IsLast, total: *resp.Subtotal}, nil
}

// listHalves reads the vacancies of one page as two pages of half the size. For minutes at a time
// the pager answers "no vacancies" for a page in the middle of a listing while it serves the same
// rows at another page size (page 76 of 327, 2026-12-24), so that answer counts only when both
// halves repeat it.
func (s pandape) listHalves(ctx context.Context, board, province string, page int) (pandapeRows, error) {
	rows := pandapeRows{last: true, none: true}
	for n := 2*page - 1; n <= 2*page; n++ {
		half, err := s.listPage(ctx, board, province, n, pandapePageSize/2)
		if err != nil {
			return pandapeRows{}, err
		}
		if half.none {
			continue
		}
		half.cards = append(rows.cards, half.cards...)
		rows = half
	}
	return rows, nil
}

var pandapeDetailPath = regexp.MustCompile(`^/Detail/(\d+)$`)

// parsePandapeCards reads the vacancy cards of one listing fragment: an <a class="card-vacancy">
// linking /Detail/<id>, wrapping the title (h3[title]) and facts each led by an icon. The icon
// names differ between the card and the vacancy page, so a fact is identified by its icon here
// and only here. A draft may have no title; its card counts towards the stated total all the same.
// Cards that all lack one are a changed markup, which would hide every new vacancy if it passed.
func parsePandapeCards(fragment string) ([]pandapeCard, error) {
	root, err := xhtml.Parse(strings.NewReader(fragment))
	if err != nil {
		return nil, err
	}
	var out []pandapeCard
	titled := false
	walk(root, func(n *xhtml.Node) bool {
		if n.Type != xhtml.ElementNode || n.Data != "a" || !HasClass(n, "card-vacancy") {
			return true
		}
		m := pandapeDetailPath.FindStringSubmatch(Attr(n, "href"))
		if m == nil {
			return false
		}
		c := pandapeCard{ID: m[1]}
		if h := firstByTag(n, "h3"); h != nil {
			c.Title = strings.Join(strings.Fields(textContent(h)), " ")
			titled = titled || c.Title != ""
		}
		walk(n, func(i *xhtml.Node) bool {
			if i.Type != xhtml.ElementNode || i.Data != "i" || !HasClass(i, "icon") {
				return true
			}
			// <div class="..."><div class="icon-container"><i class="icon icon-X"></i></div> fact</div>
			holder := i.Parent
			if holder != nil {
				holder = holder.Parent
			}
			if holder == nil {
				return true
			}
			text := strings.Join(strings.Fields(textContent(holder)), " ")
			switch {
			case HasClass(i, "icon-location-pin-1"):
				c.Location = text
			case HasClass(i, "icon-buildings"), HasClass(i, "icon-building-house"), HasClass(i, "icon-user-with-headphones"):
				c.WorkMode = text
			case HasClass(i, "icon-sheet"):
				c.Contract = text
			case HasClass(i, "icon-clock"):
				c.Schedule = text
			case HasClass(i, "icon-wallet"):
				c.Salary = text
			}
			return true
		})
		out = append(out, c)
		return false
	})
	if len(out) > 1 && !titled {
		return nil, fmt.Errorf("pandape: none of %d vacancy cards has a title", len(out))
	}
	return out, nil
}

// hydrate reads the vacancy page of each vacancy the catalogue lacks, up to maxNewPerBoard. A page
// that could not be read is deferred to a later run rather than stored body-less; a crawl that
// listed new vacancies and read none of them fails.
func (s pandape) hydrate(ctx context.Context, board string, e CompanyEntry, cards []pandapeCard, seen func(string) bool) ([]Job, error) {
	var refreshed []Job
	var unseen []pandapeCard
	for _, c := range cards {
		if seen(c.ID) {
			refreshed = append(refreshed, Job{ExternalID: c.ID, URL: s.domain.vacancyURL(board, c.ID), Title: c.Title, Company: e.Company, SeenRefresh: true})
			continue
		}
		if c.Title != "" && len(unseen) < s.maxNewPerBoard {
			unseen = append(unseen, c)
		}
	}
	var read atomic.Int64
	jobs := fetchDetails(unseen, defaultDetailWorkers, func(c pandapeCard) (Job, bool) {
		link := s.domain.vacancyURL(board, c.ID)
		if err := s.limiter.Wait(ctx); err != nil {
			return Job{}, false
		}
		root, err := s.http.GetHTML(ctx, link)
		if err != nil {
			if detailUnreadable(err) {
				log.Printf("pandape: %s: %v; deferring", link, err)
			}
			return Job{}, false
		}
		job, ok := s.domain.job(root, c, link, e)
		if !ok {
			log.Printf("pandape: %s is not a vacancy page; deferring", link)
			return Job{}, false
		}
		read.Add(1)
		return job, true
	})
	if len(unseen) > 0 && read.Load() == 0 {
		return nil, fmt.Errorf("pandape: listed %d new vacancies and read none of their pages", len(unseen))
	}
	return append(jobs, refreshed...), nil
}

// pandapeLD is the part of the vacancy page's schema.org JobPosting the adapter reads.
type pandapeLD struct {
	Title          string       `json:"title"`
	Description    string       `json:"description"`
	DatePosted     string       `json:"datePosted"`
	EmploymentType string       `json:"employmentType"`
	JobLocation    schemaPlaces `json:"jobLocation"`
	BaseSalary     *struct {
		Currency string `json:"currency"`
		Value    struct {
			UnitText string   `json:"unitText"`
			MinValue *float64 `json:"minValue"`
			MaxValue *float64 `json:"maxValue"`
		} `json:"value"`
	} `json:"baseSalary"`
}

// job maps a vacancy page plus its card. Brazilian pages without a JobPosting must
// identify the requested vacancy and carry its main description. The Latin-American
// deployment's JobPosting is optional and templated (templatedJobPosting).
func (d pandapeDomain) job(root *xhtml.Node, c pandapeCard, link string, e CompanyEntry) (Job, bool) {
	var ld pandapeLD
	if !ldJobPosting(root, &ld) && !d.templatedJobPosting {
		identity := firstByID(root, "HdnIdVacancy")
		if c.ID == "" || identity == nil || identity.Data != "input" || Attr(identity, "type") != "hidden" || Attr(identity, "value") != c.ID {
			return Job{}, false
		}
		description := firstByID(root, "description")
		if description == nil {
			return Job{}, false
		}
		body := firstByClass(description, "order-1")
		if body == nil || strings.TrimSpace(textContent(body)) == "" {
			return Job{}, false
		}
		// A failed JSON decode may have filled only some fields. Use none of them.
		ld = pandapeLD{}
	}
	job := Job{
		ExternalID:  c.ID,
		URL:         link,
		Title:       c.Title,
		Company:     e.Company,
		Location:    c.Location,
		Description: pandapeBody(root, ld.Description),
		PostedAt:    pandapePostedAt(ld.DatePosted),
	}
	if job.Title == "" {
		job.Title = strings.TrimSpace(ld.Title)
	}
	switch c.WorkMode {
	case "Home Office", "Remoto":
		job.WorkMode, job.Remote = "remote", true
	case "Híbrido", "Presencial y remoto":
		job.WorkMode = "hybrid"
	case "Presencial":
		job.WorkMode = "onsite"
	}
	currency := ""
	if d.templatedJobPosting {
		job.Countries = countryFromCode(pandapeAnalyticsCountry(root))
		job.EmploymentType = pandapeLatamEmploymentType(c.Contract, c.Schedule)
		if len(job.Countries) == 1 {
			currency = pandapeLatamCurrency(job.Countries[0], c.Salary)
		}
	} else {
		job.EmploymentType = pandapeEmploymentType(c.Contract, ld.EmploymentType)
		job.Engagement = brazilRegimeEngagement(c.Contract)
		if len(ld.JobLocation) > 0 {
			a := ld.JobLocation[0].Address
			// "Todo Brasil" (nationwide) postings state the country and no city; the card's own
			// wording is the better location text there.
			if a.AddressLocality != "" {
				job.Location = joinNonEmpty(a.AddressLocality, a.AddressRegion)
			}
			job.Countries = countryFromCode(a.AddressCountry)
		}
		if job.Countries == nil {
			job.FallbackCountries = []string{"br"}
		}
		if ld.BaseSalary != nil {
			currency = strings.ToUpper(ld.BaseSalary.Currency)
		}
	}
	if b := ld.BaseSalary; b != nil && b.Value.MinValue != nil {
		lo := int(math.Round(*b.Value.MinValue))
		hi := lo
		if b.Value.MaxValue != nil {
			hi = int(math.Round(*b.Value.MaxValue))
		}
		period := schemaSalaryPeriod(b.Value.UnitText)
		plausible := !d.templatedJobPosting || (len(job.Countries) == 1 && pandapeLatamSalaryPlausible(job.Countries[0], period, lo, hi))
		if lo > 0 && hi >= lo && period != "" && currency != "" && plausible {
			job.SalaryMin, job.SalaryMax = &lo, &hi
			job.SalaryCurrency, job.SalaryPeriod = currency, period
		}
	}
	return job, job.Title != "" && job.Description != ""
}

// pandapeAnalyticsCountry reads the country the career site tells its own analytics,
// "window.dataLayerProps.country = 'Peru';" — the only place a Latin-American vacancy page
// states its country correctly. It is the tenant's country, spelled in English, its non-ASCII
// letters HTML-escaped inside the script ("Espa&#xF1;a").
var pandapeAnalyticsCountryRe = regexp.MustCompile(`dataLayerProps\.country\s*=\s*'([^']*)'`)

func pandapeAnalyticsCountry(root *xhtml.Node) string {
	var country string
	walk(root, func(n *xhtml.Node) bool {
		if country != "" {
			return false
		}
		if n.Type == xhtml.ElementNode && n.Data == "script" {
			if m := pandapeAnalyticsCountryRe.FindStringSubmatch(textContent(n)); m != nil {
				country = html.UnescapeString(m[1])
			}
			return false
		}
		return true
	})
	return country
}

// pandapeBody renders the page's description and its structured requirement sections
// ("Requisitos", "Valorizado"). The page's HTML is preferred over the JobPosting's plain-text
// description, which the platform writes with every emoji replaced by "?".
func pandapeBody(root *xhtml.Node, ldDescription string) string {
	var b strings.Builder
	if d := firstByID(root, "description"); d != nil {
		if body := firstByClass(d, "order-1"); body != nil {
			b.WriteString(innerHTML(body))
		}
	}
	if strings.TrimSpace(b.String()) == "" && ldDescription != "" {
		b.WriteString("<p>" + strings.ReplaceAll(html.EscapeString(ldDescription), "\n", "<br>") + "</p>")
	}
	for _, id := range []string{"Requirements", "Valued"} {
		if n := firstByID(root, id); n != nil {
			_ = xhtml.Render(&b, n)
		}
	}
	return sanitizeHTML(b.String())
}

// pandapeZone is the zone datePosted is written in: the platform omits the offset, and its
// timestamps read as Brasília time (UTC-3, no daylight saving).
var pandapeZone = time.FixedZone("BRT", -3*60*60)

// pandapePostedAt parses datePosted ("2026-10-23T15:59:35.1108602", no offset).
func pandapePostedAt(s string) *time.Time {
	t, err := time.ParseInLocation("2006-01-02T15:04:05.9999999", s, pandapeZone)
	if err != nil {
		return nil
	}
	return NotFuture(&t)
}

// pandapeEmploymentType maps the card's contract picklist first — it says whether the
// vacancy is an internship or a contract — and otherwise the JobPosting's schedule, which the
// platform spells "full-time"/"partial-time". "Efetivo – CLT" (a permanent employee) and
// "Jovem Aprendiz" (an apprenticeship) name no schedule of their own.
func pandapeEmploymentType(contract, schedule string) string {
	switch contract {
	case "Estágio":
		return "internship"
	case "Prestador de Serviços (PJ)", "Autônomo", "Temporário":
		return "contract"
	}
	switch schedule {
	case "full-time":
		return "full_time"
	case "partial-time":
		return "part_time"
	}
	return ""
}

// pandapeLatamEmploymentType maps the Latin-American card's contract and schedule picklists
// (the JobPosting's employmentType is a constant there). The contract wins where it says the
// vacancy is not employment at all; the many employment contracts — indefinite, fixed-term,
// per-project ("a plazo fijo", "de obra o labor", Peru's "por Inicio o Incremento de
// Actividad") — say nothing about the schedule, which the schedule picklist states: a named
// full or part time, or a weekly hour count (Chile's statutory week is 40-45 hours).
func pandapeLatamEmploymentType(contract, schedule string) string {
	if contract == "Contrato civil por prestación de servicios" {
		return "contract"
	}
	switch strings.ToLower(schedule) {
	case "tiempo completo", "jornada completa":
		return "full_time"
	case "tiempo parcial", "jornada part time", "por horas", "jornada reducida":
		return "part_time"
	}
	if m := pandapeWeeklyHours.FindStringSubmatch(schedule); m != nil {
		if h, _ := strconv.Atoi(m[1]); h >= 40 {
			return "full_time"
		}
	}
	return ""
}

var pandapeWeeklyHours = regexp.MustCompile(`^Jornada de (\d+) horas semanales$`)
