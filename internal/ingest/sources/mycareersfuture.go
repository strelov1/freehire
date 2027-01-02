package sources

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"
	"golang.org/x/time/rate"
)

// mycareersfuture adapts mycareersfuture.gov.sg, the Singapore government job portal.
// Boardless (one public API, no per-tenant board) and multi-company, so it stays in the
// source facet and takes each posting's company from the API. The v2 jobs endpoint carries
// every posting's body inline and paginates by page, so there is no per-posting detail
// request. A whole walk takes about 25 minutes at the pace the portal bears, so the adapter
// streams each page to the pipeline and reads ahead while the pipeline writes.
type mycareersfuture struct {
	http      JSONGetter
	retryBase time.Duration
}

const (
	// mcfListURL ends in a number of the request's own, which the portal ignores. It keeps an answer
	// under its address for an hour: pages kept from different moments repeat some postings and hide
	// others, and a page asked for again would answer as before.
	mcfListURL  = "https://api.mycareersfuture.gov.sg/v2/jobs?limit=%d&page=%d&nonce=%d"
	mcfJobURL   = "https://www.mycareersfuture.gov.sg/job/%s"
	mcfPageSize = 100
	// mcfRequestInterval paces the walk. Of 42 walks in the six days to 2027-01-02, the portal cut
	// off (429) the ones that read over 40 pages a minute, most of them near page 450 of 700, and
	// served the three that read 27 to 36 a minute to the end.
	mcfRequestInterval = 2 * time.Second
	// mcfReaders is how many pages may be asked for at once. At busy hours the portal takes four
	// seconds over a page, twice the pace.
	mcfReaders = 3
	// mcfMaxRetries and mcfRetryBase give a refused page over three minutes: the portal answers
	// deep pages with 503 for a while and then serves them.
	mcfMaxRetries = 6
	mcfRetryBase  = 10 * time.Second
	// mcfReadAhead is how many pages may wait, read, for the pipeline to save them. Saving a page
	// takes about as long as the pace, and a walk that waited on its own writes would not end in
	// time.
	mcfReadAhead = 20
	// mcfMinShare is how much of the total its first page states a walk must read. Postings taken down
	// and published during it move others past the page being read.
	mcfMinShare = 0.98
)

// NewMyCareersFuture builds the MyCareersFuture (Singapore) adapter over the given client.
func NewMyCareersFuture(c JSONGetter) Source {
	return mycareersfuture{
		http:      rateLimitedJSONGetter{inner: c, limiter: rate.NewLimiter(rate.Every(mcfRequestInterval), 1)},
		retryBase: mcfRetryBase,
	}
}

func (mycareersfuture) Provider() string { return "mycareersfuture" }

func (mycareersfuture) Boardless() {}

func (mycareersfuture) Aggregator() {}

// fullCatalog: FetchStream fails on a page that is not whole and on a walk that falls short of the
// stated total, so a posting no walk has named for two days is gone. On 2027-01-02 the portal had
// closed all 110 sampled ones, and none of 12 listed ones; the company-scoped close alone had left
// 53,288 such rows open.
func (mycareersfuture) FullCatalog() {}

// mcfPage is one page of the v2 list; Total is the size of the catalogue, stated on every page.
type mcfPage struct {
	Results []mcfPosting `json:"results"`
	Total   int          `json:"total"`
}

// mcfPosting is one job from the v2 list, body inline (no detail call).
type mcfPosting struct {
	UUID          string `json:"uuid"`
	Title         string `json:"title"`
	Description   string `json:"description"`
	PostedCompany struct {
		Name string `json:"name"`
	} `json:"postedCompany"`
	Address struct {
		IsOverseas      bool   `json:"isOverseas"`
		OverseasCountry string `json:"overseasCountry"`
	} `json:"address"`
	Metadata struct {
		NewPostingDate string `json:"newPostingDate"`
		// ExpiryDate is the last day to apply, which the employer picks up to 30 days ahead.
		ExpiryDate string `json:"expiryDate"`
	} `json:"metadata"`
	// Salary is the employer's stated range in Singapore dollars — MyCareersFuture
	// requires one on every posting, in SGD, overseas roles included.
	Salary struct {
		Minimum float64 `json:"minimum"`
		Maximum float64 `json:"maximum"`
		Type    struct {
			SalaryType string `json:"salaryType"`
		} `json:"type"`
	} `json:"salary"`
}

// mcfSalaryPeriod maps MyCareersFuture's salary type onto freehire's salary_period. An
// unrecognised type maps to "" and the salary is dropped rather than published against a guessed
// period.
func mcfSalaryPeriod(t string) string {
	switch t {
	case "Monthly":
		return "month"
	case "Annually", "Yearly":
		return "year"
	case "Daily":
		return "day"
	case "Hourly":
		return "hour"
	default:
		return ""
	}
}

func (s mycareersfuture) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	var jobs []Job
	err := s.FetchStream(ctx, e, func(j Job) { jobs = append(jobs, j) })
	return jobs, err
}

// FetchStream walks the listing and emits each posting once, as its page arrives. Offset pages
// overlap as new postings push the older ones on, and the first usable row read is kept.
// A page that stays refused fails the crawl, with what was read before it already saved.
func (s mycareersfuture) FetchStream(ctx context.Context, _ CompanyEntry, emit func(Job)) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	pages := make(chan mcfPage, mcfReadAhead)
	var walkErr error
	go func() {
		defer close(pages)
		walkErr = s.walk(ctx, pages)
	}()

	usable := make(map[string]bool) // every uuid named, and whether its posting was emitted
	emitted, listed := 0, 0
	for page := range pages {
		if listed == 0 {
			listed = page.Total // when the walk began
		}
		for _, p := range page.Results {
			if usable[p.UUID] {
				continue
			}
			job, ok := p.toJob()
			usable[p.UUID] = ok
			if ok {
				emitted++
				emit(job)
			}
		}
	}
	if walkErr != nil {
		return walkErr
	}
	if float64(emitted) < mcfMinShare*float64(listed) {
		return fmt.Errorf("mycareersfuture: read %d of the %d postings listed when the walk began", emitted, listed)
	}
	// A posting listed without its title or employer cannot be stored, and one stored before must not
	// close.
	for uuid, ok := range usable {
		if !ok && uuid != "" {
			emit(deferredDetail(uuid, fmt.Sprintf(mcfJobURL, uuid), ""))
		}
	}
	return nil
}

// walk reads every page of the listing into pages: those the first one promises mcfReaders at a time,
// then on to the end, which postings published meanwhile push out.
func (s mycareersfuture) walk(ctx context.Context, pages chan<- mcfPage) error {
	first, err := s.page(ctx, 0, 1)
	if err != nil {
		return err
	}
	pages <- first // there is room: nothing else is read yet
	least := max(1, int(mcfMinShare*float64(first.Total)))
	// read hands page n on and returns the total it states.
	read := func(ctx context.Context, n int) (int, error) {
		page, err := s.page(ctx, n, least)
		if err != nil {
			return 0, err
		}
		select {
		case pages <- page:
			return page.Total, nil
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	}
	last := (first.Total - 1) / mcfPageSize
	g, readCtx := errgroup.WithContext(ctx)
	g.SetLimit(mcfReaders)
	for n := 1; n <= last; n++ {
		g.Go(func() error {
			_, err := read(readCtx, n)
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return err
	}
	for n := last + 1; ; n++ {
		if total, err := read(ctx, n); err != nil || total <= (n+1)*mcfPageSize {
			return err
		}
	}
}

// page reads one page of the listing. It holds exactly what the total it states leaves for it, so one
// that holds less, or states a total under least, counts as refused: passed over, it would close the
// postings it hides.
func (s mycareersfuture) page(ctx context.Context, n, least int) (mcfPage, error) {
	var page mcfPage
	err := retryWhile(ctx, mcfMaxRetries, s.retryBase, isRefusedOrTransient, func() error {
		page = mcfPage{}      // a refused answer may have filled it
		nonce := rand.Int64() //nolint:gosec // Only makes the address new.
		if err := s.http.GetJSON(ctx, fmt.Sprintf(mcfListURL, mcfPageSize, n, nonce), &page); err != nil {
			return err
		}
		if due := min(page.Total-n*mcfPageSize, mcfPageSize); page.Total < least || len(page.Results) < due {
			return fmt.Errorf("it holds %d postings of a listing of %d", len(page.Results), page.Total)
		}
		return nil
	})
	if err != nil {
		return mcfPage{}, fmt.Errorf("mycareersfuture: page %d: %w", n, err)
	}
	return page, nil
}

// toJob maps an inline posting to a Job, returning ok=false for an unusable posting (no
// uuid, which would collide on the dedup key, no company, which would break the slug, or no title).
// The public job page is keyed by uuid.
func (p mcfPosting) toJob() (Job, bool) {
	if p.UUID == "" || strings.TrimSpace(p.PostedCompany.Name) == "" || strings.TrimSpace(p.Title) == "" {
		return Job{}, false
	}
	location := "Singapore"
	if p.Address.IsOverseas && p.Address.OverseasCountry != "" {
		location = p.Address.OverseasCountry
	}
	job := Job{
		ExternalID:          p.UUID,
		URL:                 fmt.Sprintf(mcfJobURL, p.UUID),
		Title:               p.Title,
		Company:             p.PostedCompany.Name,
		Location:            location,
		Description:         sanitizeHTML(p.Description),
		Remote:              isRemote(p.Title),
		PostedAt:            parseDate(p.Metadata.NewPostingDate),
		ApplicationDeadline: glintsDeadline(p.Metadata.ExpiryDate),
	}
	if period := mcfSalaryPeriod(p.Salary.Type.SalaryType); period != "" {
		salMin, salMax := roundSalaryPart(p.Salary.Minimum), roundSalaryPart(p.Salary.Maximum)
		if salMin != nil || salMax != nil {
			job.SalaryMin, job.SalaryMax, job.SalaryCurrency, job.SalaryPeriod = salMin, salMax, "SGD", period
		}
	}
	return job, true
}
