package sources

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/strelov1/freehire/internal/platform/regexp"
	"golang.org/x/time/rate"
)

// workforceaustralia adapts Workforce Australia (workforceaustralia.gov.au), the Australian
// government's job board. Boardless and a multi-company aggregator whose employer is read from each
// posting. See providers/workforceaustralia.md for the measurements behind each rule.
//
// THE INDEX IS MOSTLY NOT EMPLOYER POSTINGS. totalCount is ~181,000, but ~172,000 of those rows
// are syndicated copies (Adzuna's feed, flagged isExternalJob, with no employer name, an apply
// link that leaves the site and no source posting here) and only ~8,100 are vacancies employers and
// recruiters placed on Workforce Australia itself (4,551 of them "Internet Vacancies", the rest
// recruitment agencies and job-service providers). The search's own excludeExternal=true keeps
// exactly the second kind, so a whole crawl is one walk of ~82 pages of 100 rows, well inside the
// endpoint's 1,000-page window (a hard 400 beyond it, which is also why the full index cannot be
// walked). Each row carries the whole description, the coordinates and a pay bucket, so no detail
// request is made. The posting page is the apply target: applications go through a Workforce
// Australia account or the contact the page names, never a URL the API gives. Mostly trades, care and
// hospitality work: nothing here sets the tech hint.
type workforceaustralia struct {
	http    JSONGetter
	limiter waiter
}

// NewWorkforceAustralia builds the adapter over the given HTTP client.
func NewWorkforceAustralia(c JSONGetter) Source {
	return workforceaustralia{http: c, limiter: rate.NewLimiter(rate.Every(wfaRequestInterval), 1)}
}

func (workforceaustralia) Provider() string { return "workforceaustralia" }

// One national catalogue, no per-tenant board id.
func (workforceaustralia) Boardless() {}

// Every posting names its own employer, so the board stays in the source facet and in the
// cross-source duplicate suppression set.
func (workforceaustralia) Aggregator() {}

// fullCatalog: the walk ends on a short page (the platform's natural end) or fails, a page past
// the 1,000-page window it cannot prove the end of is a hard failure, and a walk that read well
// under the reported total is too, so a finished crawl has seen every posting the filter lists.
func (workforceaustralia) FullCatalog() {}

const (
	wfaBase     = "https://www.workforceaustralia.gov.au"
	wfaListing  = wfaBase + "/api/v1/global/vacancies"
	wfaPageSize = 100 // the endpoint refuses more: "Page size is between 1 and 100 documents."
	// wfaMaxPages is the endpoint's own window ("Max PageNumber is 1000."). Reaching it with a full
	// page proves nothing about the slice's end, so it fails the crawl.
	wfaMaxPages = 1000
	// wfaRequestInterval spaces requests across every board of a run: a page takes 2-4 s to
	// answer, so the pace bounds the load rather than the throughput.
	wfaRequestInterval = 500 * time.Millisecond
	// wfaMinCoverage is the share of the reported total a finished walk must have read. Rows are
	// ingested in batches that share one creation time, so the sort ties on its key and a page
	// boundary can repeat a row and lose another (3 of 446 on 2026-12-17); a walk far below the
	// total is a truncated one, which the sweep would read as closures.
	wfaMinCoverage = 0.9
)

type wfaListingPage struct {
	TotalCount int `json:"totalCount"`
	Results    []struct {
		Result wfaVacancy `json:"result"`
	} `json:"results"`
}

type wfaCode struct {
	Code  string `json:"code"`
	Label string `json:"label"`
}

// wfaVacancy is one search row: everything the platform states about a vacancy, body included.
// Dates are zone-less ISO timestamps in UTC (an expiry of T11:00 is the end of the Sydney day).
type wfaVacancy struct {
	VacancyID    int64   `json:"vacancyId"`
	Title        string  `json:"title"`
	EmployerName string  `json:"employerName"`
	Description  string  `json:"description"`
	Suburb       string  `json:"suburb"`
	State        string  `json:"state"`
	PostCode     string  `json:"postCode"`
	CreationDate string  `json:"creationDate"`
	ExpiryDate   string  `json:"expiryDate"`
	WorkType     wfaCode `json:"workType"`
	Tenure       wfaCode `json:"tenure"`
	Salary       wfaCode `json:"salary"`
}

// wfaDate is the layout of the platform's zone-less timestamps; fractional seconds parse under it.
const wfaDate = "2006-01-02T15:04:05"

// wfaDeadline reads the expiry, which is in the future by nature, so parseLayout's not-in-the-future
// guard for a posted date does not apply.
func wfaDeadline(s string) *time.Time {
	t, err := time.Parse(wfaDate, s)
	if err != nil {
		return nil
	}
	return &t
}

// wfaPageAttempts bounds how often one listing page is asked for. A page is ~400 KB, and now and
// then its connection breaks off mid-body (a reset at page 13 failed the second production walk on
// 2026-12-17). The shared client retries a failed connect or a 5xx, not a body cut short, and any
// failed page fails the whole ~81-page walk.
const wfaPageAttempts = 3

// page reads one listing page, asking again after a network error. Every attempt waits on the
// limiter and decodes into an empty page, so a broken answer's rows never mix into the next one.
// A status error or a malformed body is final: the client has already retried what can recover.
func (s workforceaustralia) page(ctx context.Context, page int) (wfaListingPage, error) {
	var err error
	for attempt := 1; attempt <= wfaPageAttempts; attempt++ {
		if err = s.limiter.Wait(ctx); err != nil {
			return wfaListingPage{}, err
		}
		var resp wfaListingPage
		if err = s.http.GetJSON(ctx, wfaListingURL(page), &resp); err == nil {
			return resp, nil
		}
		var netErr net.Error
		if !errors.As(err, &netErr) || ctx.Err() != nil {
			break
		}
		if attempt < wfaPageAttempts {
			log.Printf("workforceaustralia: page %d: network error, asking again: %v", page, err)
		}
	}
	return wfaListingPage{}, err
}

func (s workforceaustralia) Fetch(ctx context.Context, _ CompanyEntry) ([]Job, error) {
	var (
		jobs    []Job
		listed  = map[int64]bool{}
		total   int
		skipped int
		done    bool
	)
	for page := 1; page <= wfaMaxPages; page++ {
		resp, err := s.page(ctx, page)
		if err != nil {
			// Any page failing fails the board: a short walk would let the sweep close the rest.
			return nil, fmt.Errorf("workforceaustralia: page %d: %w", page, err)
		}
		if page == 1 {
			total = resp.TotalCount
		}
		for _, r := range resp.Results {
			v := r.Result
			if v.VacancyID == 0 || listed[v.VacancyID] {
				continue
			}
			listed[v.VacancyID] = true
			j, ok := v.job()
			if !ok {
				// Listed but unusable (no title, employer or body): it is still observed, so a
				// stored copy is refreshed by identity rather than left to the unseen sweep.
				skipped++
				id := strconv.FormatInt(v.VacancyID, 10)
				jobs = append(jobs, Job{ExternalID: id, URL: wfaBase + "/individuals/jobs/details/" + id, SeenRefresh: true})
				continue
			}
			jobs = append(jobs, j)
		}
		// The RAW row count ends the walk, read before dedup: a short page is the slice's end,
		// while a page of repeated rows (a sort tie spanning a page boundary) proves nothing.
		if len(resp.Results) < wfaPageSize {
			done = true
			break
		}
	}
	if !done {
		return nil, fmt.Errorf("workforceaustralia: reached the %d-page window without proving the end", wfaMaxPages)
	}
	if total > 0 && float64(len(listed)) < wfaMinCoverage*float64(total) {
		return nil, fmt.Errorf("workforceaustralia: walk read %d of %d reported vacancies", len(listed), total)
	}
	if skipped > 0 {
		log.Printf("workforceaustralia: %d of %d vacancies listed without a title, employer or body: refreshed by identity, not stored", skipped, len(listed))
	}
	return jobs, nil
}

func wfaListingURL(page int) string {
	q := url.Values{
		"pageNumber": {strconv.Itoa(page)},
		"pageSize":   {strconv.Itoa(wfaPageSize)},
		// Drops the syndicated copies (isExternalJob): 181k rows become ~8k.
		"excludeExternal": {"true"},
		// Newest first, so a walk cut short by the window loses the oldest postings.
		"sort": {"DateAddedDescending"},
	}
	return wfaListing + "?" + q.Encode()
}

// wfaAmount reads the dollar figures of a pay bucket label: "$80,001 - $100,000", ">$100,000".
var wfaAmount = regexp.MustCompile(`\$([\d,]+)`)

func (v wfaVacancy) job() (Job, bool) {
	title := strings.TrimSpace(v.Title)
	company := strings.TrimSpace(v.EmployerName)
	body := strings.TrimSpace(v.Description)
	if v.VacancyID == 0 || title == "" || company == "" || body == "" {
		return Job{}, false
	}
	id := strconv.FormatInt(v.VacancyID, 10)
	j := Job{
		ExternalID:          id,
		URL:                 wfaBase + "/individuals/jobs/details/" + id,
		Title:               title,
		Company:             company,
		Description:         sanitizeHTML(plainTextToHTML(body)),
		Location:            v.location(),
		Countries:           []string{"au"},
		PostedAt:            parseLayout(wfaDate, v.CreationDate),
		ApplicationDeadline: wfaDeadline(v.ExpiryDate),
	}
	switch {
	case v.Tenure.Code == "N" || v.Tenure.Code == "T":
		j.EmploymentType = "contract" // "Contract position", "Temporary position"
	case v.WorkType.Code == "F":
		j.EmploymentType = "full_time"
	case v.WorkType.Code == "P":
		j.EmploymentType = "part_time"
	}
	j.SalaryMin, j.SalaryMax = wfaSalary(v.Salary.Label)
	if j.SalaryMin != nil || j.SalaryMax != nil {
		j.SalaryCurrency, j.SalaryPeriod = "AUD", "year"
	}
	return j, true
}

// location reads "Caversham, WA 6055" from the suburb, state and postcode fields.
func (v wfaVacancy) location() string {
	parts := []string{}
	if sub := wfaTitleCase(v.Suburb); sub != "" {
		parts = append(parts, sub)
	}
	region := strings.TrimSpace(strings.TrimSpace(v.State) + " " + strings.TrimSpace(v.PostCode))
	if region != "" {
		parts = append(parts, region)
	}
	return strings.Join(parts, ", ")
}

// wfaTitleCase turns the platform's upper-case suburb ("MOUNT GAMBIER") into a display name.
func wfaTitleCase(s string) string {
	prev := ' '
	return strings.Map(func(r rune) rune {
		out := unicode.ToLower(r)
		if !unicode.IsLetter(prev) && prev != '\'' {
			out = unicode.ToUpper(r)
		}
		prev = r
		return out
	}, strings.TrimSpace(s))
}

// wfaSalary reads a pay bucket's annual dollar range. The platform's picklist is the only
// structured pay it states: "$80,001 - $100,000", ">$100,000" (and, by symmetry, "<$40,000"), and bare words ("Award",
// "Above Award", "Hourly Rate", "Not Specified") that name no figure. A bucket's lower edge is
// written one dollar above the previous bucket's top, so it is read back as the round figure.
func wfaSalary(label string) (min, max *int) {
	m := wfaAmount.FindAllStringSubmatch(label, -1)
	if len(m) == 0 || len(m) > 2 {
		return nil, nil
	}
	figures := make([]int, 0, 2)
	for _, g := range m {
		n, err := strconv.Atoi(strings.ReplaceAll(g[1], ",", ""))
		if err != nil || n < 0 {
			return nil, nil
		}
		figures = append(figures, n)
	}
	lo := figures[0]
	if lo%1000 == 1 {
		lo--
	}
	if len(figures) == 1 {
		switch {
		case strings.Contains(label, ">"):
			return &lo, nil
		case strings.Contains(label, "<"):
			return nil, &lo
		}
		return nil, nil
	}
	hi := figures[1]
	if hi < lo {
		return nil, nil
	}
	return &lo, &hi
}
