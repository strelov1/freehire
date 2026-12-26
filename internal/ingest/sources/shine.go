package sources

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/strelov1/freehire/internal/platform/regexp"
	"golang.org/x/time/rate"
)

// shine adapts Shine.com (www.shine.com), the HT Media group's Indian general job board, many
// postings on it by recruitment consultancies. It is boardless and an aggregator: the employer is
// read per posting. See the "Shine traps" section of AGENTS.md.
//
// The posting set comes from the job sitemaps (robots.txt disallows the site's API), which carry
// nothing but each posting's URL and date, so every other fact is bought with the posting page's
// schema.org JobPosting. The sitemaps go on naming postings that are over, so being listed does
// not keep a posting open for good: see FetchNewGated.
type shine struct {
	http         shineHTTP
	limiter      waiter
	maxNewPerRun int
	now          func() time.Time
}

// shineHTTP is the transport the adapter needs: the sitemaps as XML and each posting page.
type shineHTTP interface {
	XMLGetter
	HTMLGetter
}

const (
	shineBaseURL      = "https://www.shine.com"
	shineSitemapIndex = shineBaseURL + "/index-all-sitemap.xml"
	// shineSitemapNeedle selects the posting sitemaps among the index's entries
	// (all_jd_sitemap.xml, all_jd_1_sitemap.xml, ...); the rest list search, company, location
	// and blog pages.
	shineSitemapNeedle = "/sitemaps/all_jd"

	// shineRequestInterval paces every request of a run, sitemap and posting page alike, at one
	// a second — a courtesy ceiling toward a large site, not a measured limit.
	shineRequestInterval = time.Second
	// shineDetailWorkers keeps enough pages in flight that the limiter, not latency, sets the pace.
	shineDetailWorkers = 2
	// shineMaxNewPerRun bounds how many posting pages one run reads, new and re-read together:
	// 1,500 at one a second is 25 minutes. The rest of the scheduler's default 2,400 s crawl
	// budget goes to the sitemaps and the writes after the fetch. New postings come first; a
	// posting past the bound is read by a later run.
	shineMaxNewPerRun = 1500

	// shineRotation is how long the runs, one every shineRunEvery, take to read the page of every
	// listed posting once; a stored posting past shineValidityDays is read twice in that time. On
	// 2026-12-25 that was about 1,250 pages a run. It equals pipeline.DeadlineRecheckWindow, for
	// which a closed row stays out of the seen-set on every run: a longer rotation would leave the
	// runs until its next turn refreshing, and so rewriting, a row that is closed.
	shineRotation = 14 * 24 * time.Hour
	shineRunEvery = 2 * time.Hour
	// shineValidityDays is the longest a posting stays up: its page states a validThrough 60 days
	// after the posting date and answers 404 a day or two later (about 300 pages, 2026-12-25).
	shineValidityDays = 60
	// shineFreshDays is the shorter validity, given to many postings since 2026-12-09; only the
	// page tells which. An unstored posting older than that is mostly over (a closed row looks
	// unstored too, see shineRotation), so it is read in its turn and not on every run.
	shineFreshDays = 15
	// shineAllGone is how many pages, every one of them gone, it takes to say that the site
	// changed and not the postings.
	shineAllGone = 20
)

// NewShine builds the adapter over the given client.
func NewShine(c shineHTTP) Source {
	return shine{
		http:         c,
		limiter:      rate.NewLimiter(rate.Every(shineRequestInterval), 1),
		maxNewPerRun: shineMaxNewPerRun,
		now:          time.Now,
	}
}

func (shine) Provider() string { return "shine" }

// One national board, no per-tenant id.
func (shine) Boardless() {}

// Tens of thousands of employers and consultancies post here, each named per posting.
func (shine) Aggregator() {}

// shinePosting is one sitemap entry: the posting's id, its URL, the title and employer its path
// spells — which is all the gate needs to judge it before its page is bought — and the day of its
// lastmod, which is the page's datePosted (162,011 of 162,379 stored postings, 2026-12-25). An
// entry that names no day has a zero one and counts as posted today.
type shinePosting struct {
	id      int64
	url     string
	title   string
	company string
	posted  time.Time
}

func (p shinePosting) externalID() string { return strconv.FormatInt(p.id, 10) }

func (p shinePosting) ageDays(today time.Time) int {
	if p.posted.IsZero() {
		return 0
	}
	return int(today.Sub(p.posted) / (24 * time.Hour))
}

// due reports whether the run at now is the one of the rotation that reads p's page. A turn that
// no run takes (they start up to 40 minutes late), or whose page is past the budget or fails, is
// made up in the next rotation: the adapter keeps no record of what it has read.
func (p shinePosting) due(now time.Time, rotation time.Duration) bool {
	runs := int64(rotation / shineRunEvery)
	return p.id%runs == now.UnixNano()/int64(shineRunEvery)%runs
}

// job is the posting as its URL spells it: an identity to refresh, or one the gate condemned.
func (p shinePosting) job() Job {
	return Job{ExternalID: p.externalID(), URL: p.url, Title: p.title, Company: p.company, FallbackCountries: []string{"in"}}
}

// over is the refresh that closes p's stored row. It states a passed deadline because the sitemaps
// go on listing the posting, and a refresh without one would open the row again.
func (p shinePosting) over(today time.Time) Job {
	j, yesterday := p.job(), today.AddDate(0, 0, -1)
	j.SeenRefresh, j.ApplicationDeadline = true, &yesterday
	return j
}

// shinePostingPath matches a posting URL, /jobs/<title-slug>/<company-slug>/<id>. Both slugs are
// cosmetic — the site serves the posting under any — so the id alone is the identity.
var shinePostingPath = regexp.MustCompile(`^/jobs/([^/]+)/([^/]+)/(\d+)/?$`)

// shineParsePosting reads a sitemap URL, or ok=false when it is not a posting URL.
func shineParsePosting(raw string) (shinePosting, bool) {
	u, err := url.Parse(raw)
	if err != nil {
		return shinePosting{}, false
	}
	m := shinePostingPath.FindStringSubmatch(u.Path)
	if m == nil {
		return shinePosting{}, false
	}
	id, err := strconv.ParseInt(m[3], 10, 64)
	if err != nil || id <= 0 {
		return shinePosting{}, false
	}
	unslug := func(s string) string { return strings.Join(strings.Fields(strings.ReplaceAll(s, "-", " ")), " ") }
	return shinePosting{id: id, url: raw, title: unslug(m[1]), company: unslug(m[2])}, true
}

// Fetch is the list-only fallback HydratingSource specifies: everything is unseen.
func (s shine) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	return s.FetchNew(ctx, e, func(string) bool { return false })
}

func (s shine) FetchNew(ctx context.Context, e CompanyEntry, seen func(externalID string) bool) ([]Job, error) {
	return s.FetchNewGated(ctx, e, seen, DetailGate{})
}

// FetchNewGated refreshes the stored postings the sitemaps list and reads the pages of new ones.
//
// The listing alone cannot show that a posting is over: the site regenerates it when it likes
// (nothing changed in it from 2026-12-11 to the 25th, while 27,508 stored postings ran out). So
// the pages of the stored postings are read again in rotation: a live one states its own deadline,
// a gone one closes its row. A posting's age only brings its turn forward. It never closes a row:
// the validity is the site's to change, and has changed.
//
// A posting the pipeline will discard anyway is judged on what its URL spells and yielded
// body-less without a request: it is never stored, so without the gate every run would buy it
// again. A posting whose page cannot be read is not yielded; a later run tries again.
func (s shine) FetchNewGated(ctx context.Context, _ CompanyEntry, seen func(externalID string) bool, gate DetailGate) ([]Job, error) {
	listed, err := s.list(ctx)
	if err != nil {
		return nil, err
	}
	now := s.now()
	today := now.UTC().Truncate(24 * time.Hour)
	var postings []shinePosting
	reread := map[string]bool{} // the stored postings whose page this run reads again
	for _, p := range listed {
		id, age := p.externalID(), p.ageDays(today)
		stored, rotation := seen(id), shineRotation
		if stored && age > shineValidityDays {
			rotation /= 2
		}
		due := p.due(now, rotation)
		if stored && due {
			reread[id] = true
		}
		if stored || due || age <= shineFreshDays {
			postings = append(postings, p)
		}
	}
	var live, gone atomic.Int64
	jobs, err := hydrateNew(ctx, hydration{Provider: "shine", Noun: "posting", Plural: "postings", Unit: "posting pages",
		MaxNewPerRun: s.maxNewPerRun, Workers: shineDetailWorkers, Deadline: 0}, postings,
		func(id string) bool { return seen(id) && !reread[id] }, gate,
		nil,
		shinePosting.job,
		func(p shinePosting) any { return p.id },
		func(ctx context.Context, p shinePosting) (Job, bool, error) {
			job, ok, err := s.detail(ctx, p)
			if isGone(err) {
				gone.Add(1)
				if !reread[p.externalID()] {
					return Job{}, false, nil
				}
				return p.over(today), true, nil
			}
			if ok {
				live.Add(1)
			}
			return job, ok, err
		})
	if err != nil {
		return nil, err
	}
	if n := gone.Load(); n >= shineAllGone && live.Load() == 0 {
		return nil, fmt.Errorf("shine: all %d posting pages read are gone", n)
	}
	// What the pages said goes first: a run cut short in its writes must not lose it.
	var read, refreshes []Job
	for _, j := range jobs {
		if j.SeenRefresh && j.ApplicationDeadline == nil {
			refreshes = append(refreshes, j)
		} else {
			read = append(read, j)
		}
	}
	return append(read, refreshes...), nil
}

// list reads every posting sitemap the index names and returns their postings, newest id first.
// Any sitemap failing fails the crawl: a short list would read a skewed slice and leave the
// postings it missed un-refreshed. The index only names the files that exist (a file it has
// dropped answers 500).
func (s shine) list(ctx context.Context) ([]shinePosting, error) {
	if err := s.limiter.Wait(ctx); err != nil {
		return nil, err
	}
	index, err := getSitemap(ctx, s.http, shineSitemapIndex)
	if err != nil {
		return nil, fmt.Errorf("shine: sitemap index: %w", err)
	}
	ids := make(map[int64]bool)
	var out []shinePosting
	files := 0
	for _, sm := range index.Sitemaps {
		if !strings.Contains(sm.Loc, shineSitemapNeedle) {
			continue
		}
		files++
		if err := s.limiter.Wait(ctx); err != nil {
			return nil, err
		}
		doc, err := getSitemap(ctx, s.http, sm.Loc)
		if err != nil {
			return nil, fmt.Errorf("shine: sitemap %s: %w", sm.Loc, err)
		}
		for _, u := range doc.URLs {
			p, ok := shineParsePosting(strings.TrimSpace(u.Loc))
			if !ok || ids[p.id] {
				continue
			}
			if day := helloworkDeadline(u.LastMod); day != nil {
				p.posted = *day
			}
			ids[p.id] = true
			out = append(out, p)
		}
	}
	if files == 0 {
		return nil, fmt.Errorf("shine: sitemap index names no %s file", shineSitemapNeedle)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].id > out[j].id })
	return out, nil
}

// shineLD is the part of the posting page's schema.org JobPosting the adapter reads.
type shineLD struct {
	Title              string `json:"title"`
	Description        string `json:"description"`
	DatePosted         string `json:"datePosted"`
	ValidThrough       string `json:"validThrough"`
	EmploymentType     string `json:"employmentType"`
	HiringOrganization struct {
		Name string `json:"name"`
	} `json:"hiringOrganization"`
	ExperienceRequirements struct {
		MonthsOfExperience int `json:"monthsOfExperience"`
	} `json:"experienceRequirements"`
	JobLocation []struct {
		Address struct {
			Locality string `json:"addressLocality"`
			Region   string `json:"addressRegion"`
		} `json:"address"`
	} `json:"jobLocation"`
	BaseSalary struct {
		Currency string `json:"currency"`
		Value    struct {
			UnitText string  `json:"unitText"`
			MinValue float64 `json:"minValue"`
			MaxValue float64 `json:"maxValue"`
		} `json:"value"`
	} `json:"baseSalary"`
}

// detail reads one posting page. ok=false with a nil error is a page carrying no usable posting; an
// error is the site's answer that the posting is gone (isGone) or the absence of an answer.
func (s shine) detail(ctx context.Context, p shinePosting) (Job, bool, error) {
	if err := s.limiter.Wait(ctx); err != nil {
		return Job{}, false, err
	}
	root, err := s.http.GetHTML(ctx, p.url)
	if err != nil {
		return Job{}, false, err
	}
	var ld shineLD
	if !ldJobPosting(root, &ld) {
		return Job{}, false, fmt.Errorf("page carries no JobPosting")
	}
	job, ok := shineJob(ld, p)
	return job, ok, nil
}

// shinePlaceNames rewrites the site's own non-places: "All India" names no city, and the
// location dictionary should read the country it means.
var shinePlaceNames = map[string]string{"all india": "India"}

// shineJob maps a posting's JobPosting to a Job. ok is false for one with no title, employer or
// body.
func shineJob(ld shineLD, p shinePosting) (Job, bool) {
	title := strings.Join(strings.Fields(ld.Title), " ")
	company := strings.TrimSpace(ld.HiringOrganization.Name)
	body := sanitizeHTML(ld.Description)
	if title == "" || company == "" || strings.TrimSpace(body) == "" {
		return Job{}, false
	}
	j := Job{
		ExternalID:          p.externalID(),
		URL:                 p.url,
		Title:               title,
		Company:             company,
		Description:         body,
		ApplicationDeadline: helloworkDeadline(ld.ValidThrough),
		FallbackCountries:   []string{"in"},
	}
	var places []string
	for _, l := range ld.JobLocation {
		city := strings.TrimSpace(l.Address.Locality)
		if mapped, ok := shinePlaceNames[strings.ToLower(city)]; ok {
			city = mapped
		}
		if city == "" {
			continue
		}
		if region := strings.TrimSpace(l.Address.Region); region != "" && !strings.EqualFold(region, city) {
			city += ", " + region
		}
		places = append(places, city)
	}
	j.Location = strings.Join(places, "; ")
	j.PostedAt = parseRFC3339(strings.TrimSpace(ld.DatePosted))
	switch strings.ToUpper(strings.TrimSpace(ld.EmploymentType)) {
	case "FULL_TIME":
		j.EmploymentType = "full_time"
	case "PART_TIME":
		j.EmploymentType = "part_time"
	case "INTERN", "INTERNSHIP":
		j.EmploymentType = "internship"
	case "CONTRACTOR", "TEMPORARY":
		j.EmploymentType = "contract"
	}
	// monthsOfExperience is the floor of the range the page shows ("4 to 8 Yrs" is 48).
	if years := ld.ExperienceRequirements.MonthsOfExperience / 12; years > 0 {
		j.ExperienceYearsMin = &years
	}
	sal := ld.BaseSalary
	if sal.Currency != "" && strings.EqualFold(sal.Value.UnitText, "YEAR") && sal.Value.MinValue > 0 && sal.Value.MaxValue >= sal.Value.MinValue {
		lo, hi := int(sal.Value.MinValue), int(sal.Value.MaxValue)
		j.SalaryMin, j.SalaryMax = &lo, &hi
		j.SalaryCurrency = strings.ToUpper(strings.TrimSpace(sal.Currency))
		j.SalaryPeriod = "year"
	}
	return j, true
}
