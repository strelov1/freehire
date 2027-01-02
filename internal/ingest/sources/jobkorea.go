package sources

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/platform/flexjson"
	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/regexp"
	"golang.org/x/net/html"
	"golang.org/x/time/rate"
)

// jobkorea adapts JobKorea (jobkorea.co.kr), a large South Korean general job board, every
// trade, whose postings each name their own employer. It is boardless and an aggregator: one
// crawl covers the whole catalogue (102,455 postings in the sitemaps on 2026-11-22).
//
// The posting set is the site's own sitemaps (robots.txt names them and disallows none of the
// routes read here): the index names 21 files under /content/sitemapindex/agi/ of up to 5,000
// /Recruit/GI_Read/<id> URLs each. They carry nothing else (every lastmod is the generation
// time), so every fact is bought per posting, in two requests: the posting page, whose
// schema.org JobPosting states title, employer, dates, employment type, address and, when the
// poster gave one, a salary, but only a one-sentence summary as its description; and the frame
// the page embeds the poster's own body in (/Recruit/GI_Read_Comt_Ifrm?Gno=<id>). The adapter
// hydrates only postings the catalogue lacks, favoring newer IDs while rotating through a
// backlog, and refreshes the rest by identity. See providers/jobkorea.md.
type jobkorea struct {
	http         HTMLStreamGetter
	limiter      waiter
	maxNewPerRun int
	// retryBackoff is the first pause before a refused page is asked again; it doubles.
	retryBackoff time.Duration
	// now drives expiry checks and backlog selection.
	now func() time.Time
}

const (
	jobkoreaBase         = "https://www.jobkorea.co.kr"
	jobkoreaSitemapIndex = jobkoreaBase + "/content/sitemapindex.xml"
	// The index names ~270 files of company, salary, Q&A and search landing pages beside the
	// posting ones; the posting files all live under this directory.
	jobkoreaPostingFiles = jobkoreaBase + "/content/sitemapindex/agi/"
	jobkoreaPostingURL   = jobkoreaBase + "/Recruit/GI_Read/%d"
	// jobkoreaBodyURL is the frame the poster's body is rendered in. It is not disallowed
	// (robots.txt names /Recruit/JobList/SpaceClick and nothing else under /Recruit/).
	jobkoreaBodyURL = jobkoreaBase + "/Recruit/GI_Read_Comt_Ifrm?Gno=%d"
	// jobkoreaMaxSitemapBytes bounds one sitemap file (5,000 URLs are ~700 KB).
	jobkoreaMaxSitemapBytes = 16 << 20

	// jobkoreaSweepGrace absorbs a sitemap that misses a posting for some of the day's six runs; a
	// posting lives about a month.
	jobkoreaSweepGrace = 3 * 24 * time.Hour

	// A refused or failed page is asked again up to jobkoreaRetries times, doubling the wait.
	jobkoreaRetries      = 2
	jobkoreaRetryBackoff = 2 * time.Second

	// jobkoreaRequestInterval paces every request of a run, sitemap, page and frame alike, at two
	// a second — a courtesy ceiling toward a large site, not a measured limit.
	jobkoreaRequestInterval = 500 * time.Millisecond
	jobkoreaDetailWorkers   = 8 // an exit takes about three seconds over a request
	// jobkoreaRequestTimeout ends a request to an exit that took it and went silent: the client waits
	// fifteen minutes for a sitemap file, more than half the run.
	jobkoreaRequestTimeout = 2 * time.Minute
	// jobkoreaMaxNewPerRun bounds how many unseen postings one run reads: 1,100 postings are 2,200
	// requests, 18 minutes at the pace above. With the 17 sitemap files that fits the 20 minutes the
	// scheduler's crawl budget leaves before the margin below; past it the backlog lane, read last,
	// would be the one cut.
	jobkoreaMaxNewPerRun = 1100
	jobkoreaBacklogLane  = 300
	// jobkoreaDeadlineMargin ends the reads before the run's own end does: a run cut in the middle
	// of them closes nothing.
	jobkoreaDeadlineMargin = 5 * time.Minute
)

// jobkoreaZone is the time zone the site states its deadlines in, which carry no offset.
var jobkoreaZone = time.FixedZone("KST", 9*60*60)

// NewJobKorea builds the JobKorea adapter over the given client.
func NewJobKorea(c HTMLStreamGetter) Source {
	return jobkorea{
		http:         c,
		limiter:      rate.NewLimiter(rate.Every(jobkoreaRequestInterval), 1),
		maxNewPerRun: jobkoreaMaxNewPerRun,
		retryBackoff: jobkoreaRetryBackoff,
		now:          time.Now,
	}
}

func (jobkorea) Provider() string { return "jobkorea" }

// boardless: one crawl covers the whole national catalogue.
func (jobkorea) Boardless() {}

// Every posting names its own employer, so JobKorea stays in the source facet and in the
// cross-source duplicate suppression set.
func (jobkorea) Aggregator() {}

func (jobkorea) SweepGrace() time.Duration { return jobkoreaSweepGrace }

// SliceBoardListing: the sitemaps leave out a few open postings, and what is unseen past the grace
// window closes by source. On 2027-01-02 the site had ended 113 of 120 sampled postings that they no
// longer named, and the company-scoped close had left 12,145 such rows open.
func (jobkorea) SliceBoardListing() {}

// jobkoreaPosting is one sitemap entry.
type jobkoreaPosting struct {
	id  int64
	url string
}

func (p jobkoreaPosting) externalID() string { return strconv.FormatInt(p.id, 10) }

var jobkoreaPostingPath = regexp.MustCompile(`^https://www\.jobkorea\.co\.kr/Recruit/GI_Read/(\d+)/?$`)

// jobkoreaParsePosting reads a sitemap URL, or ok=false when it is not a posting URL.
func jobkoreaParsePosting(raw string) (jobkoreaPosting, bool) {
	m := jobkoreaPostingPath.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return jobkoreaPosting{}, false
	}
	id, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil || id <= 0 {
		return jobkoreaPosting{}, false
	}
	return jobkoreaPosting{id: id, url: fmt.Sprintf(jobkoreaPostingURL, id)}, true
}

// Fetch is the list-only fallback HydratingSource specifies: everything is unseen.
func (s jobkorea) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	return s.FetchNew(ctx, e, func(string) bool { return false })
}

// FetchNew lists every posting the sitemaps name, refreshes the ones already stored, and reads
// up to maxNewPerRun of the rest, including a rotating backlog window. Unreadable details retain
// their listing identity when at least one attempted detail answers.
func (s jobkorea) FetchNew(ctx context.Context, _ CompanyEntry, seen func(externalID string) bool) ([]Job, error) {
	postings, err := s.list(ctx)
	if err != nil {
		return nil, err
	}
	// Expired and gone postings remain unseen. Reserve a moving window so a prefix of
	// terminal or unreadable postings cannot take every slot on every run.
	return hydrateNew(ctx, hydration{Provider: "jobkorea", Noun: "posting", Plural: "postings", Unit: "posting pages",
		MaxNewPerRun: s.maxNewPerRun, Backlog: jobkoreaBacklogLane, Now: s.now(),
		Workers: jobkoreaDetailWorkers, Deadline: jobkoreaDeadlineMargin, DeferIdentities: true}, postings, seen, DetailGate{}, nil,
		func(p jobkoreaPosting) Job { return Job{ExternalID: p.externalID(), URL: p.url} },
		func(p jobkoreaPosting) any { return p.id },
		s.detail)
}

// list reads every posting sitemap the index names and returns their postings, newest id first.
// Any file failing fails the crawl: a short list would leave the postings it missed
// un-refreshed, and the index only names files that exist.
func (s jobkorea) list(ctx context.Context) ([]jobkoreaPosting, error) {
	index, err := s.sitemap(ctx, jobkoreaSitemapIndex)
	if err != nil {
		return nil, fmt.Errorf("jobkorea: sitemap index: %w", err)
	}
	ids := make(map[int64]bool)
	var out []jobkoreaPosting
	files := 0
	for _, sm := range index.Sitemaps {
		loc := strings.TrimSpace(sm.Loc)
		if !strings.HasPrefix(loc, jobkoreaPostingFiles) {
			continue
		}
		files++
		doc, err := s.sitemap(ctx, loc)
		if err != nil {
			return nil, fmt.Errorf("jobkorea: sitemap %s: %w", loc, err)
		}
		before := len(out)
		for _, u := range doc.URLs {
			p, ok := jobkoreaParsePosting(u.Loc)
			if !ok || ids[p.id] {
				continue
			}
			ids[p.id] = true
			out = append(out, p)
		}
		// Passed over, the file's postings would close by source.
		if len(out) == before {
			return nil, fmt.Errorf("jobkorea: sitemap %s lists no posting of its own", loc)
		}
	}
	if files == 0 {
		return nil, fmt.Errorf("jobkorea: sitemap index names no %s file", jobkoreaPostingFiles)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].id > out[j].id })
	return out, nil
}

// sitemap fetches and decodes one sitemap file. The body is read to EOF, so a truncated file
// fails instead of reading as a short list.
func (s jobkorea) sitemap(ctx context.Context, loc string) (sitemapDoc, error) {
	var doc sitemapDoc
	err := s.ask(ctx, func(ctx context.Context) error {
		return s.http.GetStream(ctx, loc, "application/xml, text/xml", func(r io.Reader) error {
			body, err := io.ReadAll(io.LimitReader(r, jobkoreaMaxSitemapBytes+1))
			if err != nil {
				return err
			}
			if len(body) > jobkoreaMaxSitemapBytes {
				return fmt.Errorf("sitemap exceeds %d bytes", jobkoreaMaxSitemapBytes)
			}
			doc, err = decodeSitemapBody(body, sitemapMaxUncompressed)
			return err
		})
	})
	return doc, err
}

// jobkoreaLD is the part of the posting page's schema.org JobPosting the adapter reads.
// validThrough is "2026-12-10T23:59" (no offset) or a bare date.
type jobkoreaLD struct {
	Title              string          `json:"title"`
	Description        string          `json:"description"`
	DatePosted         string          `json:"datePosted"`
	ValidThrough       string          `json:"validThrough"`
	EmploymentType     json.RawMessage `json:"employmentType"`
	HiringOrganization struct {
		Name string `json:"name"`
	} `json:"hiringOrganization"`
	JobLocation struct {
		Address struct {
			Street string `json:"streetAddress"`
		} `json:"address"`
	} `json:"jobLocation"`
	BaseSalary struct {
		Currency string `json:"currency"`
		Value    struct {
			UnitText string         `json:"unitText"`
			MinValue flexjson.Float `json:"minValue"`
			MaxValue flexjson.Float `json:"maxValue"`
		} `json:"value"`
	} `json:"baseSalary"`
}

// detail reads one posting: its page and then its body frame. ok=false with a nil error is the
// site's answer that the posting is gone (404/410), expired, or carries no usable posting; an
// error is the absence of an answer.
func (s jobkorea) detail(ctx context.Context, p jobkoreaPosting) (Job, bool, error) {
	page, err := s.get(ctx, p.url)
	if err != nil {
		return Job{}, false, jobkoreaGone(err)
	}
	var ld jobkoreaLD
	if !ldJobPosting(page, &ld) {
		return Job{}, false, fmt.Errorf("page carries no JobPosting")
	}
	job, ok := jobkoreaJob(ld, p, s.now())
	if !ok {
		return Job{}, false, nil
	}
	frame, err := s.get(ctx, fmt.Sprintf(jobkoreaBodyURL, p.id))
	if err != nil {
		// Without its frame the posting would be stored with a one-sentence body for good, so
		// a frame that could not be read defers the posting; one the site says is gone does not.
		if jobkoreaGone(err) == nil {
			return job, true, nil
		}
		return Job{}, false, err
	}
	content := firstByID(frame, "detail-content")
	if content == nil {
		return Job{}, false, errors.New("body frame lacks #detail-content")
	}
	// An image-only posting keeps the JobPosting summary.
	if body := sanitizeHTML(innerHTML(content)); strings.TrimSpace(textFromHTML(body)) != "" {
		job.Description = body
	}
	return job, true, nil
}

// get reads one page.
func (s jobkorea) get(ctx context.Context, u string) (*html.Node, error) {
	var root *html.Node
	err := s.ask(ctx, func(ctx context.Context) error {
		var err error
		root, err = s.http.GetHTML(ctx, u)
		return err
	})
	return root, err
}

// ask makes one paced request, and makes it again when it is refused or lost: every one goes out
// through another exit, and one sitemap file lost costs the run.
func (s jobkorea) ask(ctx context.Context, request func(context.Context) error) error {
	return retryWhile(ctx, jobkoreaRetries, s.retryBackoff, isRefusedOrTransient, func() error {
		if err := s.limiter.Wait(ctx); err != nil {
			return err
		}
		ctx, stop := context.WithTimeout(ctx, jobkoreaRequestTimeout)
		defer stop()
		return request(ctx)
	})
}

// jobkoreaGone returns nil when err is the site saying the page does not exist, else err.
func jobkoreaGone(err error) error {
	var se *StatusError
	if errors.As(err, &se) && (se.Code == http.StatusNotFound || se.Code == http.StatusGone) {
		return nil
	}
	return err
}

// jobkoreaDeadline reads validThrough, a bare date or a date and minute in KST.
func jobkoreaDeadline(s string) *time.Time {
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", time.DateOnly} {
		if t, err := time.ParseInLocation(layout, s, jobkoreaZone); err == nil {
			return &t
		}
	}
	return nil
}

// jobkoreaJob maps a posting's JobPosting to a Job. ok is false for one with no title or
// employer, or whose deadline has passed (the site keeps serving a closed posting's page).
// The description is the JobPosting's one-sentence summary until the caller replaces it with
// the poster's body.
func jobkoreaJob(ld jobkoreaLD, p jobkoreaPosting, now time.Time) (Job, bool) {
	title := collapseSpace(ld.Title)
	company := collapseSpace(ld.HiringOrganization.Name)
	if title == "" || company == "" {
		return Job{}, false
	}
	validThrough := strings.TrimSpace(ld.ValidThrough)
	deadline := jobkoreaDeadline(validThrough)
	if deadline != nil {
		expires := *deadline
		if len(validThrough) == len(time.DateOnly) {
			expires = expires.AddDate(0, 0, 1)
		}
		if !now.Before(expires) {
			return Job{}, false
		}
	}
	j := Job{
		ExternalID:        p.externalID(),
		URL:               p.url,
		Title:             title,
		Company:           company,
		Description:       sanitizeHTML(ld.Description),
		Location:          collapseSpace(ld.JobLocation.Address.Street),
		FallbackCountries: []string{"kr"},
		PostedAt:          parseRFC3339OrDate(strings.TrimSpace(ld.DatePosted)),
	}
	j.ApplicationDeadline = deadline
	j.EmploymentType = schemaEmploymentType(schemaFirstEmploymentType(ld.EmploymentType))
	sal := ld.BaseSalary
	period := map[string]string{"YEAR": "year", "MONTH": "month", "DAY": "day", "HOUR": "hour"}[strings.ToUpper(sal.Value.UnitText)]
	if cur := strings.TrimSpace(sal.Currency); cur != "" && period != "" &&
		sal.Value.MinValue > 0 && sal.Value.MaxValue >= sal.Value.MinValue {
		lo, hi := int(sal.Value.MinValue), int(sal.Value.MaxValue)
		j.SalaryMin, j.SalaryMax = &lo, &hi
		j.SalaryCurrency = strings.ToUpper(cur)
		j.SalaryPeriod = period
	}
	return j, true
}
