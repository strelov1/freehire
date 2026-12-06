package aggregators

import (
	"context"
	"errors"
	"fmt"
	"html"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/ingest/sources/kit"
	"github.com/strelov1/freehire/internal/platform/regexp"
	"golang.org/x/time/rate"
)

// worknew adapts WorkNew (www.worknew.co), a Dutch intermediary that places contractors on
// assignments for public bodies (ministries, police, tax office, provinces) and companies. It is
// boardless and an aggregator: the end client is named per posting. See providers/worknew.md.
//
// The open set is the posting URLs in the site sitemap. The posting page is a Softr app whose
// body and JobPosting are rendered in the browser, so the body comes from the JSON the page
// itself reads: WorkNew's job-details service, called through the Softr app's own REST proxy.
type worknew struct {
	http         worknewHTTP
	limiter      *rate.Limiter
	maxNewPerRun int
}

// worknewHTTP is the transport the adapter needs: the sitemap as XML and the detail as a JSON POST.
type worknewHTTP interface {
	kit.XMLGetter
	kit.JSONPoster
}

const (
	worknewSitemapURL = "https://www.worknew.co/site-sitemap.xml"
	// worknewProxyURL is the Softr REST-datasource proxy the posting page's detail block calls. The
	// ids are the WorkNew app, its job page, that block and its datasource; a rebuilt page changes
	// them, and the crawl then fails loudly (none answered) rather than going quiet.
	worknewProxyURL = "https://www.worknew.co/v1/datasource/rest-api/applications/d53daaa2-7d9e-4fde-a57b-b6318324bd36" +
		"/pages/16938920-eaaf-4fa1-96ea-12ca3ba64750/blocks/9fdad995-a93e-41f4-8966-0367422776f7" +
		"/datasources/614e35f1-7b83-476f-8f8f-2db74ae503c4/proxy"
	// worknewDetailURL is the job-details call the proxy forwards; scope=public is what an
	// anonymous visitor's page asks for.
	worknewDetailURL = "https://cn-bot.onrender.com/api_3cvk90o3cb/v1/job-details?recordId=%s&scope=public"

	// One request a second is courtesy, not a known limit; the detail service is a small
	// Render instance answering in about two seconds.
	worknewRequestInterval = time.Second
	worknewDetailWorkers   = 2
	// The open catalogue is about 200 postings, so one run reads a first crawl whole.
	worknewMaxNewPerRun = 300
)

// worknewPostingURL matches a posting URL, /job/<slug>/r/<Airtable record id>. The slug is
// decoration; the record id is the identity.
var worknewPostingURL = regexp.MustCompile(`^https://www\.worknew\.co/job/[^/?#]+/r/(rec[A-Za-z0-9]{14})$`)

// NewWorkNew builds the adapter over the given client.
func NewWorkNew(c worknewHTTP) kit.Source {
	return worknew{
		http:         c,
		limiter:      rate.NewLimiter(rate.Every(worknewRequestInterval), 1),
		maxNewPerRun: worknewMaxNewPerRun,
	}
}

func (worknew) Provider() string { return "worknew" }

// One catalogue, no per-tenant id.
func (worknew) Boardless() {}

// Many public bodies and companies are placed through it, each named per posting.
func (worknew) Aggregator() {}

// FullCatalog: every run reads the whole sitemap, and every listed posting either refreshes or
// is a candidate for hydration; a sitemap that cannot be read or names no posting fails the run.
// So a stored posting the run did not see is genuinely gone, even when its client has vanished
// from the catalogue altogether. See the fullCatalog interface (sources/markers.go) for the bar.
func (worknew) FullCatalog() {}

type worknewPosting struct {
	id      string
	url     string
	lastMod string
}

// Fetch is the list-only fallback a hydrating source specifies: everything is unseen.
func (s worknew) Fetch(ctx context.Context, e kit.CompanyEntry) ([]kit.Job, error) {
	return s.FetchNew(ctx, e, func(string) bool { return false })
}

// FetchNew lists every posting the sitemap names, refreshes the ones already stored and reads up
// to maxNewPerRun of the rest, most recently modified first.
func (s worknew) FetchNew(ctx context.Context, _ kit.CompanyEntry, seen func(externalID string) bool) ([]kit.Job, error) {
	postings, err := s.list(ctx)
	if err != nil {
		return nil, err
	}
	h := kit.Hydration{
		Provider:     "worknew",
		Noun:         "posting",
		Plural:       "postings",
		Unit:         "job-details requests",
		MaxNewPerRun: s.maxNewPerRun,
		Workers:      worknewDetailWorkers,
	}
	base := func(p worknewPosting) kit.Job { return kit.Job{ExternalID: p.id, URL: p.url} }
	label := func(p worknewPosting) any { return p.id }
	return kit.HydrateNew(ctx, h, postings, seen, kit.DetailGate{}, nil, base, label, s.detail)
}

type worknewSitemap struct {
	URLs []struct {
		Loc     string `xml:"loc"`
		LastMod string `xml:"lastmod"`
	} `xml:"url"`
}

// list reads the sitemap, which also names the site's own pages, and returns its postings once
// each, most recently modified first (RFC 3339 UTC stamps sort as strings).
func (s worknew) list(ctx context.Context) ([]worknewPosting, error) {
	if err := s.limiter.Wait(ctx); err != nil {
		return nil, err
	}
	var doc worknewSitemap
	if err := s.http.GetXML(ctx, worknewSitemapURL, &doc); err != nil {
		return nil, fmt.Errorf("worknew: sitemap: %w", err)
	}
	seen := make(map[string]bool)
	var out []worknewPosting
	for _, u := range doc.URLs {
		loc := strings.TrimSpace(u.Loc)
		m := worknewPostingURL.FindStringSubmatch(loc)
		if m == nil || seen[m[1]] {
			continue
		}
		seen[m[1]] = true
		out = append(out, worknewPosting{id: m[1], url: loc, lastMod: strings.TrimSpace(u.LastMod)})
	}
	// An empty listing is a broken sitemap, not a closed catalogue: FullCatalog would otherwise
	// let it close every stored posting.
	if len(out) == 0 {
		return nil, errors.New("worknew: sitemap names no posting")
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].lastMod > out[j].lastMod })
	return out, nil
}

type worknewProxyRequest struct {
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
}

type worknewDetailResponse struct {
	Job *worknewJob `json:"job"`
}

type worknewJob struct {
	RecordID            string   `json:"recordId"`
	Role                string   `json:"role"`
	Client              string   `json:"client"`
	Location            string   `json:"location"`
	Category            []string `json:"category"`
	Status              string   `json:"status"`
	Description         string   `json:"description"`
	Requirements        string   `json:"requirements"`
	Wishes              string   `json:"wishes"`
	CreatedDate         string   `json:"createdDate"`
	RateOfPayMin        float64  `json:"rateOfPayMin"`
	RateOfPayMax        float64  `json:"rateOfPayMax"`
	TypeOfRateOfPay     string   `json:"typeOfRateOfPay"`
	HoursPerWeek        float64  `json:"hoursPerWeek"`
	EngagementType      string   `json:"engagementType"`
	StartDate           string   `json:"startDate"`
	EndDate             string   `json:"endDate"`
	ApplicationDeadline string   `json:"applicationDeadline"`
}

// detail reads one posting. A record the service no longer returns, or one past the open
// statuses, is not ok: it is simply not yielded, and the sweep closes it once the sitemap drops it.
func (s worknew) detail(ctx context.Context, p worknewPosting) (kit.Job, bool, error) {
	if err := s.limiter.Wait(ctx); err != nil {
		return kit.Job{}, false, err
	}
	req := worknewProxyRequest{Method: http.MethodGet, URL: fmt.Sprintf(worknewDetailURL, p.id), Headers: map[string]string{}}
	var resp worknewDetailResponse
	if err := s.http.PostJSON(ctx, worknewProxyURL, req, &resp); err != nil {
		return kit.Job{}, false, err
	}
	j, ok := worknewToJob(resp.Job, p)
	return j, ok, nil
}

// worknewOpenStatuses are the pipeline stages a posting is published under ("2. New", "3. Active");
// anything else is a closed or withdrawn assignment.
var worknewOpenStatuses = map[string]bool{"2. new": true, "3. active": true}

func worknewToJob(w *worknewJob, p worknewPosting) (kit.Job, bool) {
	if w == nil || w.RecordID != p.id || !worknewOpenStatuses[strings.ToLower(strings.TrimSpace(w.Status))] {
		return kit.Job{}, false
	}
	title := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(w.Role), "."))
	if title == "" {
		return kit.Job{}, false
	}
	// Some assignments are published without naming the client; WorkNew is then the only
	// employer the posting states.
	company := strings.TrimSpace(w.Client)
	if company == "" {
		company = "WorkNew"
	}
	j := kit.Job{
		ExternalID:          p.id,
		URL:                 p.url,
		Title:               title,
		Company:             company,
		Location:            strings.TrimSpace(w.Location),
		Description:         kit.SanitizeHTML(worknewBody(w)),
		PostedAt:            kit.ParseRFC3339OrDate(strings.TrimSpace(w.CreatedDate)),
		ApplicationDeadline: worknewDeadline(w.ApplicationDeadline),
		FallbackCountries:   []string{"nl"},
		// Every posting is a fixed-term assignment: a secondment (detachering) or a freelance one.
		EmploymentType: "contract",
	}
	if strings.EqualFold(strings.TrimSpace(w.EngagementType), "freelance") {
		// A Dutch freelance assignment is taken as a self-employed contractor.
		j.Engagement = []string{"zzp"}
	}
	for _, c := range w.Category {
		if strings.EqualFold(strings.TrimSpace(c), "tech") {
			j.IsTechHint = true
			break
		}
	}
	worknewSalary(w, &j)
	return j, true
}

// worknewAmsterdam is the zone WorkNew's deadlines are set in ("Reageren voor: 9-12-2026, 12:23
// (Europe/Amsterdam)"); a fixed CET fallback keeps a host without tzdata from losing the day.
var worknewAmsterdam = func() *time.Location {
	if loc, err := time.LoadLocation("Europe/Amsterdam"); err == nil {
		return loc
	}
	return time.FixedZone("CET", 3600)
}()

// worknewDeadline turns the deadline instant into the inclusive last day Job.ApplicationDeadline
// holds, as a Dutch applicant reads it. Unlike posted_at it is normally in the future, so the
// kit date parsers (which refuse future dates) do not apply.
func worknewDeadline(s string) *time.Time {
	t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(s))
	if err != nil {
		return nil
	}
	y, m, d := t.In(worknewAmsterdam).Date()
	day := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	return &day
}

// worknewRatePeriods maps typeOfRateOfPay to Job.SalaryPeriod.
var worknewRatePeriods = map[string]string{"per uur": "hour", "per maand": "month", "per dag": "day", "per jaar": "year"}

// worknewSalary maps the published client rate, in euros. Either bound may be zero (absent): a
// zero maximum is "from" the minimum, a zero minimum "up to" the maximum. An equal pair is one
// fixed rate.
func worknewSalary(w *worknewJob, j *kit.Job) {
	period := worknewRatePeriods[strings.ToLower(strings.TrimSpace(w.TypeOfRateOfPay))]
	if period == "" || (w.RateOfPayMin <= 0 && w.RateOfPayMax <= 0) {
		return
	}
	if w.RateOfPayMin > 0 {
		lo := int(math.Round(w.RateOfPayMin))
		j.SalaryMin = &lo
	}
	if w.RateOfPayMax > 0 && w.RateOfPayMax >= w.RateOfPayMin {
		hi := int(math.Round(w.RateOfPayMax))
		j.SalaryMax = &hi
	}
	j.SalaryCurrency, j.SalaryPeriod = "EUR", period
}

// worknewBody joins the posting's HTML description with its terms and the plain-text
// requirement and wish lists, one item per line.
func worknewBody(w *worknewJob) string {
	var b strings.Builder
	var terms []string
	if e := strings.TrimSpace(w.EngagementType); e != "" {
		terms = append(terms, "Contractvorm: "+html.EscapeString(e))
	}
	if w.HoursPerWeek > 0 {
		terms = append(terms, fmt.Sprintf("Omvang: %g uur per week", w.HoursPerWeek))
	}
	if d := strings.TrimSpace(w.StartDate); d != "" {
		terms = append(terms, "Startdatum: "+html.EscapeString(d))
	}
	if d := strings.TrimSpace(w.EndDate); d != "" {
		terms = append(terms, "Einddatum: "+html.EscapeString(d))
	}
	if len(terms) > 0 {
		b.WriteString("<p>" + strings.Join(terms, "<br>") + "</p>")
	}
	b.WriteString(w.Description)
	worknewList(&b, "Eisen", w.Requirements)
	worknewList(&b, "Wensen", w.Wishes)
	return b.String()
}

func worknewList(b *strings.Builder, heading, text string) {
	var items []string
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			items = append(items, "<li>"+html.EscapeString(line)+"</li>")
		}
	}
	if len(items) == 0 {
		return
	}
	b.WriteString("<h2>" + heading + "</h2><ul>" + strings.Join(items, "") + "</ul>")
}
