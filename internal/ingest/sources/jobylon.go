package sources

import (
	"context"
	"fmt"
	"strings"

	"github.com/strelov1/freehire/internal/platform/regexp"
	"golang.org/x/net/html"
)

// jobylon adapts Jobylon (jobylon.com), a Nordic ATS powering many employers' career sites. Its
// per-company embed widget caps at ~32 postings, so instead the adapter enumerates Jobylon's
// single global jobs sitemap (emp.jobylon.com/sitemap.xml → sitemap-jobs.xml) and
// hydrates each posting from its canonical page's schema.org JobPosting ld+json — the
// sitemap-plus-ld+json-detail shape shared with isolvedhire/successfactors/clinch.
//
// It is boardless (one global feed, no per-tenant board) and an aggregator (each posting's
// employer comes from its own hiringOrganization), so it stays in the source facet and inherits
// the reindex aggregator/ATS-duplicate suppression. It is also a HydratingSource: it lists every
// sitemap URL each crawl but fetches a posting's detail only when the catalogue does not already
// have it, so a routine crawl costs only as many detail requests as there are new postings.
type jobylon struct {
	http jobylonHTTP
}

// jobylonHTTP is the client capability the adapter needs: the sitemaps as buffered XML and each
// job page as parsed HTML (for its ld+json).
type jobylonHTTP interface {
	XMLGetter
	HTMLGetter
}

// NewJobylon builds the Jobylon adapter over the given client.
func NewJobylon(c jobylonHTTP) Source { return jobylon{http: c} }

func (jobylon) Provider() string { return "jobylon" }

func (jobylon) Boardless() {}

func (jobylon) Aggregator() {}

// fullCatalog: the jobs sitemap names every public posting, a run that cannot read it fails, and a
// listed posting whose page could not be read keeps its stored row. None of the 72 postings sampled
// outside the sitemap on 2026-12-25 was still public there: each was closed, marked noindex or moved
// to the employer's own site. Without the marker an employer that leaves the sitemap whole never
// enters the company scope, and its postings stay open.
func (jobylon) FullCatalog() {}

const (
	// jobylonSitemapIndex is the global sitemap index; its "sitemap-jobs" child lists every job.
	jobylonSitemapIndex = "https://emp.jobylon.com/sitemap.xml"
	// jobylonJobsNeedle selects the jobs sub-sitemap from the index, surviving a file rename.
	jobylonJobsNeedle = "sitemap-jobs"
)

// jobylonJobIDPattern captures the numeric posting id from a /jobs/<id>-<slug>/ URL. A company
// page (/companies/<id>-<slug>/) or any non-job loc yields no match and is skipped.
var jobylonJobIDPattern = regexp.MustCompile(`/jobs/(\d+)`)

// jobylonJobID extracts the native posting id from a job URL, or "" when the URL is not a job page.
func jobylonJobID(loc string) string { return firstSubmatch(jobylonJobIDPattern, loc) }

// Fetch is the list-only fallback: with no seen set, every posting is read.
func (s jobylon) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	return s.FetchNew(ctx, e, func(string) bool { return false })
}

// FetchNew is the hydrating crawl: it lists every sitemap URL, but fetches a posting's detail only
// for an id the catalogue does not already have. A seen posting is emitted as a liveness refresh
// (identity only, no detail request, no content rewrite); an unseen posting is hydrated from its
// ld+json. The run has no bound of its own: a cold start reads the whole sitemap.
func (s jobylon) FetchNew(ctx context.Context, _ CompanyEntry, seen func(externalID string) bool) ([]Job, error) {
	locs, err := s.jobLocs(ctx)
	if err != nil {
		return nil, err
	}
	return hydrateNew(ctx, hydration{
		Provider: "jobylon", Noun: "posting", Plural: "postings", Unit: "posting pages",
		MaxNewPerRun: len(locs), Workers: defaultDetailWorkers, DeferIdentities: true,
	}, locs, seen, DetailGate{}, nil,
		func(loc string) Job { return Job{ExternalID: jobylonJobID(loc), URL: loc} },
		func(loc string) any { return loc },
		s.detail)
}

// jobLocs returns every /jobs/<id> URL of the index's jobs sitemaps. One that cannot be read or
// names no posting fails the run: the source is swept whole, so a part of the listing must not
// pass for all of it.
func (s jobylon) jobLocs(ctx context.Context) ([]string, error) {
	index, err := getSitemap(ctx, s.http, jobylonSitemapIndex)
	if err != nil {
		return nil, fmt.Errorf("jobylon: sitemap index: %w", err)
	}
	var locs []string
	for _, sm := range index.Sitemaps {
		if !strings.Contains(sm.Loc, jobylonJobsNeedle) {
			continue
		}
		part, err := sitemapJobLocs(ctx, s.http, sm.Loc, jobylonJobID)
		if err != nil {
			return nil, fmt.Errorf("jobylon: jobs sitemap: %w", err)
		}
		if len(part) == 0 {
			return nil, fmt.Errorf("jobylon: %s names no posting", sm.Loc)
		}
		locs = append(locs, part...)
	}
	if len(locs) == 0 {
		return nil, fmt.Errorf("jobylon: no %q sub-sitemap in index", jobylonJobsNeedle)
	}
	return locs, nil
}

// detail reads one job page. No job and no error means the posting is no longer public: its page is
// gone, or carries the noindex mark Jobylon puts on a closed posting and on one its employer withdrew.
// A posting without a title or a company cannot be stored (they form the dedup key and the public
// slug), but the sitemap still names it, so one stored earlier stays open.
func (s jobylon) detail(ctx context.Context, loc string) (Job, bool, error) {
	root, err := s.http.GetHTML(ctx, loc)
	if isGone(err) {
		return Job{}, false, nil
	}
	if err != nil {
		return Job{}, false, err
	}
	if strings.Contains(metaName(root, "robots"), "noindex") {
		return Job{}, false, nil
	}
	var p jobylonPosting
	if !ldJobPosting(root, &p) {
		return Job{}, false, errNoPosting
	}
	id := jobylonJobID(loc)
	title := html.UnescapeString(p.Title)
	company := html.UnescapeString(p.HiringOrganization.Name)
	if title == "" || company == "" {
		return deferredDetail(id, loc, company), true, nil
	}

	location := p.location()
	return Job{
		ExternalID:  id,
		URL:         loc,
		Title:       title,
		Company:     company,
		Location:    location,
		Description: sanitizeHTML(html.UnescapeString(p.Description)),
		// Jobylon states no structured workplace-type, so remote is inferred from the location
		// text alone; WorkMode stays empty for the pipeline to resolve.
		Remote:   isRemote(location),
		PostedAt: parseRFC3339(p.DatePosted),
	}, true, nil
}

// jobylonPosting is the schema.org JobPosting decoded from a job page's ld+json. It deliberately
// does NOT model employmentType: Jobylon emits it inconsistently (absent, a string, or an array
// like ["CONTRACTOR"]), and modeling it as a string would fail the whole-posting decode on the
// array form; Go ignores the unmodeled field and the classify/enrich stages derive the value.
type jobylonPosting struct {
	Title              string `json:"title"`
	Description        string `json:"description"`
	DatePosted         string `json:"datePosted"`
	HiringOrganization struct {
		Name string `json:"name"`
	} `json:"hiringOrganization"`
	JobLocation schemaPlaces `json:"jobLocation"`
}

// location joins each jobLocation place as "City, Region, Country" (skipping blank parts), deduped
// and separated by "; ", so a job open in several places lists them all. Most postings carry only
// the locality; the country is left to the geo dictionary rather than parsed out of streetAddress.
func (p jobylonPosting) location() string {
	return distinctJoin(p.JobLocation, "; ", func(pl schemaPlace) string { return pl.Address.Location() })
}
