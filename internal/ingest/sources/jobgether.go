package sources

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log"
	"math/rand/v2"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/regexp"
	xhtml "golang.org/x/net/html"
	"golang.org/x/time/rate"
)

// jobgether adapts Jobgether (jobgether.com), a remote-jobs board that re-lists postings from
// employers' own ATS boards (Workday, Ashby, Greenhouse, iCIMS, Rippling, Gupy, ...). Boardless
// and multi-company: the employer is read per posting, and the employer's own apply link, which
// the page carries, is kept as discovery evidence. See providers/jobgether.md for the
// measurements behind each rule.
//
// robots.txt leaves the sitemap and the /offer/<id>-<slug> pages open (it refuses query strings
// and the literal `/offer/{*}` template), so the whole catalogue is read the way a search engine
// reads it: sitemap.xml -> index-offers.xml -> offers-N.xml name every posting page, and each
// page's schema.org JobPosting carries the facts. The separate AI-agent search API
// (/astroapi/ai/jobs.json) is capped at 10 pages of 25, so it cannot enumerate the catalogue.
type jobgether struct {
	http    sitemapBoardHTTP
	limiter waiter
	maxNew  int
}

const (
	jobgetherSitemapURL = "https://jobgether.com/sitemap/index-offers.xml"
	// jobgetherRequestInterval is a courtesy ceiling: ~250 requests in a row from the prod host drew
	// no refusal, but the pages are ~220 KB each.
	jobgetherRequestInterval = 250 * time.Millisecond
	// jobgetherMaxNewPerRun bounds the pages one run buys. The sitemap names ~100k postings, so
	// the first runs work through a backlog; a steady state needs only the day's new postings.
	jobgetherMaxNewPerRun = 3000
	// jobgetherBrowserMaxNewPerRun is the bound when the pages come through the Scrapling browser
	// (scraplingtier.go). A page there takes ~6 s, so the two detail workers read about 800 in the
	// 50 minutes a one-hour run leaves the crawl; a bigger bound would only be cut by the deadline,
	// one "failed; deferring" line for every page it never reached.
	jobgetherBrowserMaxNewPerRun = 700
	// jobgetherSitemapAttempts is how often one sitemap document is asked for before the run
	// fails. Through the Scrapling browser a warm session often cannot hand back a shard's page
	// (the service answers 502 and retires the session, and the next session is served): on
	// 2026-12-18 each of the seven shards took two tries and the index three.
	jobgetherSitemapAttempts = 4
)

// jobgetherPostingPath matches a posting URL and captures its id, the 24-hex Mongo ObjectId that
// opens the path segment (the slug after it is the title and can change).
var jobgetherPostingPath = regexp.MustCompile(`^https://jobgether\.com/offer/([0-9a-f]{24})-[^/?#]+$`)

// NewJobgether builds the Jobgether adapter over the given client, bounded to
// jobgetherMaxNewPerRun new pages a run.
func NewJobgether(c sitemapBoardHTTP) Source { return newJobgether(c, jobgetherMaxNewPerRun) }

// NewJobgetherBounded is NewJobgether with an explicit page budget. The Scrapling tier passes
// jobgetherBrowserMaxNewPerRun; the sweep's integration test passes a small one to prove what a
// run does with the postings past it.
func NewJobgetherBounded(c sitemapBoardHTTP, maxNewPerRun int) Source {
	return newJobgether(c, maxNewPerRun)
}

func newJobgether(c sitemapBoardHTTP, maxNewPerRun int) jobgether {
	return jobgether{
		http:    c,
		limiter: rate.NewLimiter(rate.Every(jobgetherRequestInterval), 1),
		maxNew:  maxNewPerRun,
	}
}

func (jobgether) Provider() string { return "jobgether" }

// One global catalogue, no per-tenant board.
func (jobgether) Boardless() {}

// Employers post here, each named per posting, and most are reposts of an ATS posting we may
// already hold, which the aggregator-duplicate pass relies on this marker to settle.
func (jobgether) Aggregator() {}

// Every run reads the whole offers sitemap or fails (see locs), so the post-run sweep may close
// an unseen posting by source alone — retiring a company whose last posting left the sitemap,
// which the crawled-company scope cannot reach (freehire#5329). Every posting the sitemap names
// reaches the pipeline by the id its URL carries: a stored one as SeenRefresh, a read one as
// itself, and one left for a later run (past maxNew, or a failed page) as a Deferred identity,
// so none hides a live posting from a finished run and none withholds the close.
func (jobgether) FullCatalog() {}

// jobgetherID returns the posting id a sitemap URL carries, or "".
func jobgetherID(loc string) string {
	if m := jobgetherPostingPath.FindStringSubmatch(loc); m != nil {
		return m[1]
	}
	return ""
}

// Fetch is the list-only fallback HydratingSource specifies: everything is unseen.
func (s jobgether) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	return s.FetchNew(ctx, e, func(string) bool { return false })
}

// FetchNew refreshes the postings already stored by identity and hydrates up to maxNew of the
// rest. A posting past the bound or whose page fails keeps its listing identity as a Deferred
// marker, as long as at least one requested page answers.
func (s jobgether) FetchNew(ctx context.Context, _ CompanyEntry, seen func(externalID string) bool) ([]Job, error) {
	locs, err := s.locs(ctx)
	if err != nil {
		return nil, err
	}
	var unseen, deferredJobs []string
	jobs := make([]Job, 0, len(locs))
	for _, loc := range locs {
		id := jobgetherID(loc)
		if seen(id) {
			jobs = append(jobs, Job{ExternalID: id, URL: loc, SeenRefresh: true})
			continue
		}
		unseen = append(unseen, loc)
	}
	// A random slice, not the sitemap's first: a page that stays unreadable stays unseen, and a
	// fixed prefix would hand it the same slot every run while later pages starve.
	if deferred := len(unseen) - s.maxNew; deferred > 0 {
		log.Printf("jobgether: %d new postings past this run's bound of %d, deferred to later runs", deferred, s.maxNew)
		rand.Shuffle(len(unseen), func(i, j int) { unseen[i], unseen[j] = unseen[j], unseen[i] }) //nolint:gosec // Only selects which postings to crawl this run.
		unseen, deferredJobs = unseen[:s.maxNew], unseen[s.maxNew:]
	}
	var answered atomic.Int64
	read := fetchDetails(unseen, sitemapBoardDetailWorkers, func(loc string) (Job, bool) {
		job, ok, err := s.detail(ctx, loc)
		if err != nil {
			log.Printf("jobgether: posting %s failed; deferring: %v", loc, err)
			return deferredDetail(jobgetherID(loc), loc, ""), true
		}
		answered.Add(1)
		return job, ok
	})
	if len(unseen) > 0 && answered.Load() == 0 {
		return nil, fmt.Errorf("jobgether: requested %d posting pages and none answered", len(unseen))
	}
	// A deferred posting is still named by the sitemap, and under INGEST_REFETCH_ALL or a body
	// refresh the seen-set withholds STORED rows too, so one of them may be a live stored posting.
	// Yielding nothing for it would let the source-wide close retire a posting the catalogue
	// still lists, so its identity refreshes the stored row instead. The sitemap names it by the
	// id a read would store, so it does not withhold the close either (Job.Deferred): the backlog
	// past the bound lasts for days, and withholding the close for it kept every posting that
	// left the sitemap open that long.
	for _, loc := range deferredJobs {
		jobs = append(jobs, deferredDetail(jobgetherID(loc), loc, ""))
	}
	return append(jobs, read...), nil
}

// locs walks the offers sitemap index to every shard and returns the posting URLs, each once.
// An unreadable shard or one that names no posting fails the run. A shorter listing could let
// the unseen sweep close the missed postings.
func (s jobgether) locs(ctx context.Context) ([]string, error) {
	index, err := getSitemapAttempts(ctx, s.http, s.limiter, jobgetherSitemapURL, jobgetherSitemapAttempts)
	if err != nil {
		return nil, fmt.Errorf("jobgether: sitemap index: %w", err)
	}
	if len(index.Sitemaps) == 0 {
		return nil, fmt.Errorf("jobgether: sitemap index names no shard")
	}
	var out []string
	dup := map[string]bool{}
	for _, sm := range index.Sitemaps {
		shard, err := getSitemapAttempts(ctx, s.http, s.limiter, sm.Loc, jobgetherSitemapAttempts)
		if err != nil {
			return nil, fmt.Errorf("jobgether: sitemap %s: %w", sm.Loc, err)
		}
		hasPosting := false
		for _, u := range shard.URLs {
			id := jobgetherID(u.Loc)
			if id == "" {
				continue
			}
			hasPosting = true
			if dup[id] {
				continue
			}
			dup[id] = true
			out = append(out, u.Loc)
		}
		if !hasPosting {
			return nil, fmt.Errorf("jobgether: sitemap %s names no posting", sm.Loc)
		}
	}
	return out, nil
}

// jobgetherPosting is the part of a posting page's JobPosting the adapter reads. Every posting is
// a TELECOMMUTE one; where it may be worked from is applicantLocationRequirements (a country per
// entry), while jobLocation repeats the same countries once per state or country.
type jobgetherPosting struct {
	Title                         string             `json:"title"`
	Description                   string             `json:"description"`
	DatePosted                    string             `json:"datePosted"`
	ValidThrough                  string             `json:"validThrough"`
	EmploymentType                json.RawMessage    `json:"employmentType"`
	ApplicantLocationRequirements schemaNamedAreas   `json:"applicantLocationRequirements"`
	JobLocation                   sitemapBoardPlaces `json:"jobLocation"`
	HiringOrganization            sitemapldjsonOrg   `json:"hiringOrganization"`
	BaseSalary                    sitemapBoardSalary `json:"baseSalary"`
}

// detail returns a nil error for a readable posting, including one that is gone or expired.
func (s jobgether) detail(ctx context.Context, loc string) (Job, bool, error) {
	if err := s.limiter.Wait(ctx); err != nil {
		return Job{}, false, err
	}
	root, err := s.http.GetHTML(ctx, loc)
	if err != nil {
		if detailUnreadable(err) {
			return Job{}, false, err
		}
		return Job{}, false, nil
	}
	var p jobgetherPosting
	if !ldJobPosting(root, &p) {
		return Job{}, false, errNoPosting
	}
	title := strings.TrimSpace(p.Title)
	company := strings.TrimSpace(p.HiringOrganization.Name)
	if title == "" || company == "" {
		return Job{}, false, errors.New("JobPosting lacks a title or employer")
	}
	// The sitemap keeps naming a posting after it has lapsed; its own validThrough says so.
	validThrough := strings.TrimSpace(p.ValidThrough)
	deadline := jobgetherDeadline(validThrough)
	if deadline != nil {
		expires := *deadline
		if len(validThrough) == len(time.DateOnly) {
			expires = expires.AddDate(0, 0, 1)
		}
		if !time.Now().Before(expires) {
			return Job{}, false, nil
		}
	}
	body := sanitizeHTML(html.UnescapeString(p.Description))
	if strings.TrimSpace(textFromHTML(body)) == "" {
		return Job{}, false, errors.New("posting description has no readable text")
	}
	job := Job{
		ExternalID:          jobgetherID(loc),
		URL:                 loc,
		Title:               title,
		Company:             company,
		Countries:           countriesFromCodes(p.countryCodes()),
		Description:         body,
		Remote:              true,
		WorkMode:            "remote",
		EmploymentType:      schemaEmploymentRaw(p.EmploymentType),
		PostedAt:            NotFuture(parseRFC3339OrDate(strings.TrimSpace(p.DatePosted))),
		ApplicationDeadline: deadline,
	}
	if salary := p.BaseSalary.amount; salary != nil {
		if currency := strings.ToUpper(strings.TrimSpace(salary.Currency)); currency != "" {
			salary.apply(&job, currency)
		}
	}
	if target := jobgetherApplyURL(root); target != "" {
		job.ApplyMethod, job.ExternalApplyURL = ApplyExternal, target
	}
	return job, true, nil
}

func jobgetherDeadline(raw string) *time.Time {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999-0700", time.DateOnly} {
		if date, err := time.Parse(layout, raw); err == nil {
			return &date
		}
	}
	return nil
}

// countryCodes lists where the posting may be worked from: the applicant requirements when it
// states them, else the countries its job locations name.
func (p jobgetherPosting) countryCodes() []string {
	if names := p.ApplicantLocationRequirements.Names(); len(names) > 0 {
		return names
	}
	var out []string
	for _, a := range p.JobLocation {
		out = append(out, a.AddressCountry)
	}
	return out
}

// jobgetherApplyURL reads the employer's own apply link from the page body's data-offer
// attribute, a JSON object the apply button is rendered from. A posting applied for on Jobgether
// itself (isEasyApply) has no destination of ours to record.
func jobgetherApplyURL(root *xhtml.Node) string {
	var raw string
	walk(root, func(n *xhtml.Node) bool {
		if raw != "" {
			return false
		}
		if n.Type == xhtml.ElementNode && n.Data == "body" {
			raw = Attr(n, "data-offer")
			return false
		}
		return true
	})
	if raw == "" {
		return ""
	}
	var offer struct {
		ApplyURL    string `json:"applyUrl"`
		IsEasyApply bool   `json:"isEasyApply"`
	}
	if json.Unmarshal([]byte(raw), &offer) != nil || offer.IsEasyApply {
		return ""
	}
	u, err := url.Parse(strings.TrimSpace(offer.ApplyURL))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return ""
	}
	return u.String()
}
