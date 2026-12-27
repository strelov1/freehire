package pipeline

import (
	"context"
	"log"
	"slices"
	"sync"

	"github.com/strelov1/freehire/internal/dict/classify"
	"github.com/strelov1/freehire/internal/dict/normalize"
	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/job/job"
	"github.com/strelov1/freehire/internal/job/jobderive"
	"github.com/strelov1/freehire/internal/platform/externalid"
)

// streamBatchSize is how many streamed postings are written together: enough to keep
// saveConcurrency writers busy, few enough that an interrupted crawl loses only its last moments.
const streamBatchSize = 100

// ingestStream drives a streaming board: it writes the postings the adapter emits batch by batch
// as they are crawled, through the writers of the buffered path (writeBoard), so progress is
// durable mid-run and the counts are the same. A board-level FetchStream error counts the board
// failed, or interrupted when the run's end caused it, but keeps whatever was already saved, and
// withholds the board from the company and source closes (Stats.SkippedBoards), so the tail it did
// not reach is not read as gone.
//
// The crawl ends WriteReserve ahead of ctx and the writes run on ctx, as for a buffered board, so
// the batch still in memory when the deadline cuts the crawl is written too.
func (r Runner) ingestStream(ctx context.Context, e sources.CompanyEntry, ss sources.StreamingSource) (Stats, []string) {
	var (
		mu        sync.Mutex // the adapter may emit concurrently
		t         boardTally
		total     int
		listed    []string // every posting the stream named, for the listing fingerprint
		companies []string // the canonical slug of every company it named
		batch     []sources.Job
		batched   = make(map[string]bool, streamBatchSize)
	)
	flush := func() {
		slugs := distinctCompanySlugs(batch)
		canon := r.resolveSlugAliases(ctx, e, slugs)
		companies = append(companies, resolveAll(canon, slugs)...)
		t.add(r.writeBoard(ctx, e, batch, canon))
		batch = batch[:0]
		clear(batched)
	}
	emit := func(j sources.Job) {
		mu.Lock()
		defer mu.Unlock()
		total++
		// The writers of a batch keep no order, so two states of one posting never share one.
		if batched[j.ExternalID] {
			flush()
		}
		// A self-closing source emits removed postings: close by identity instead of
		// upserting. The Store must implement Closer (the ingest dbStore does); a Store
		// without it simply drops the removal (e.g. a test fake that never sees them).
		if j.Removed {
			c, ok := r.Store.(Closer)
			if !ok {
				return
			}
			source, externalID := jobIdentity(e, j)
			if err := c.Close(ctx, source, externalID); err != nil {
				t.st.Skipped++
				if t.firstErr == nil {
					t.firstErr = err
				}
				return
			}
			// A close is not counted as ingested — Stats.Ingested is saved jobs only.
			return
		}
		listed = append(listed, j.ExternalID)
		batch = append(batch, j)
		batched[j.ExternalID] = true
		if len(batch) == streamBatchSize {
			flush()
		}
	}

	fetchCtx, cancelFetch := r.fetchContext(ctx)
	defer cancelFetch()
	err := ss.FetchStream(fetchCtx, e, emit)
	// Read before the writes below: they may outlast the fetch window, and that cuts nothing short.
	cut := fetchCtx.Err() != nil || (err != nil && limiterOutOfRun(err))
	flush()
	st := t.st
	var refreshedCompanies []string
	st.Refreshed, st.RefreshFailed, refreshedCompanies = r.refreshCovered(ctx, e, t.refreshIDs)
	if !boardReadWhatItListed(st) {
		companies = append(companies, refreshedCompanies...)
		slices.Sort(companies)
		st.UnprovenCompanies = slices.Compact(companies)
	}
	if st.Skipped > 0 {
		log.Printf("ingest: %s board %q (%s): skipped %d/%d jobs on save error (e.g. %v)",
			e.Provider, e.Board, e.Company, st.Skipped, total, t.firstErr)
	}
	if cut {
		st.Interrupted = 1
	}
	markInterrupted(ctx, &st)
	if err != nil {
		outcome := "interrupted by the run's end"
		if !cut {
			outcome = "failed"
			st.Failed = 1
		}
		log.Printf("ingest: %s board %q (%s) %s after %d saved: %v",
			e.Provider, e.Board, e.Company, outcome, st.Ingested, err)
		st.SkippedBoards = append(st.SkippedBoards, skippedBoard(e)...) // as ingestBoard does for a failed fetch
	}
	return st, listed
}

// completeListingFingerprint is the listingFingerprint of a board's crawl when that crawl read
// the whole listing, and "" — which leaves the quiet-board backoff's state untouched — when it
// cannot vouch for that: the board failed, the run's deadline interrupted it, the context ended,
// a posting it listed could not be read (Unreadable), was left for a later run (Deferred) or
// could not be saved (Skipped) — all are retried by the next crawl, which a quiet pause would
// postpone — or the source is self-closing and emits changes rather than its listing, or the source reads only a bounded search slice. Indeed is such a slice: a keyword search over
// the past day or so, which a 72h quiet pause would outlast and so drop postings published in it.
// A source that limits how long its postings may go unseen gets "" too: any quiet pause outlasts
// that limit, so the sweep would close a live catalogue for being unchanged.
func (r Runner) completeListingFingerprint(ctx context.Context, src sources.Source, listed []string, st Stats) string {
	if ctx.Err() != nil || st.Failed > 0 || st.Interrupted > 0 || st.Unreadable > 0 || st.Deferred > 0 || st.Skipped > 0 ||
		src == nil || sources.SelfCloses(src) || sources.ProbeCloses(src) || sources.LimitsUnseen(src) || src.Provider() == "indeed" {
		return ""
	}
	return listingFingerprint(listed)
}

// jobIdentity is the dedup key a posting persists under: the provider is the source, and the
// external id is namespaced by board so two companies on one platform cannot collide. Both
// the upsert (via normalizeJob) and the stream-driven close derive identity here, so a
// removal closes exactly the row a live emit would have upserted.
func jobIdentity(e sources.CompanyEntry, j sources.Job) (source, externalID string) {
	switch e.Provider {
	case "linkedin":
		// LinkedIn posting IDs are global; search keywords and regions only select
		// discovery slices and must not create another identity for the same job.
		if id := sources.LinkedInPostingID(j.URL); id != "" && id == j.ExternalID {
			return e.Provider, id
		}
		return e.Provider, ""
	case "cerulean":
		// The adapter verifies the globally unique slug against the canonical posting URL.
		return e.Provider, j.ExternalID
	case "indeed":
		// An Indeed job key is global the same way: one posting two keyword searches find is
		// one row.
		return e.Provider, sources.IndeedJobKey(j.ExternalID)
	}
	return e.Provider, externalid.Namespace(e.Board, j.ExternalID)
}

// statedSeniority is the level the platform states, or "" where only the posting's text can tell.
// Platforms file executives each in its own way ("executive" for any manager, "director" for a
// lead), so a head, a director, a VP or a chief officer is read from the title, and from the
// description where it states who is hired.
func statedSeniority(j sources.Job) string {
	title := classify.Parse(normalize.CleanTitle(normalize.DecodeText(j.Title))).Seniority
	if classify.IsExecutive(title) || classify.IsExecutive(j.Seniority) {
		return ""
	}
	return j.Seniority
}

// normalizeJob turns a raw posting into the Job aggregate through the factory: the
// platform becomes the source and the external id is namespaced by board (so two
// companies on one platform cannot collide), and job.New derives the slugs and the
// dictionary facets internally — so ingest, the moderator write path, and Telegram
// extraction all produce identical facets from the one door. It returns
// job.ErrInvalidDraft for a posting with no title/identity, and errPlaceholderPosting for a
// test posting, both of which the caller skips.
func normalizeJob(e sources.CompanyEntry, j sources.Job, canon companyCanonical, bodyFromCatalogue bool) (job.Job, error) {
	if placeholderTitle(normalize.DecodeText(j.Title)) {
		return job.Job{}, errPlaceholderPosting
	}
	source, externalID := jobIdentity(e, j)
	slug, name := canonicalCompany(canon, j.Company)
	if j.CompanyKey != "" {
		// The key, not the shared label, is the company; the registry may have re-keyed it.
		if slug, name = canonicalCompany(canon, j.CompanyKey); slug == "" {
			slug = normalize.CompanySlug(j.CompanyKey)
		}
	}
	// A moderator alias gives the posting the canon's display name when canonicalCompany allows
	// it; every other posting keeps the source's spelling.
	company := j.Company
	if name != "" {
		company = name
	}
	return job.New(job.Draft{
		// Empty unless the registry re-keys this employer, and empty is what Draft reads as
		// "keep what jobderive derived". Resolving here, at construction, is what makes the
		// slug saveOne gates on the same value it stores.
		CanonicalCompanySlug: slug,
		BodyFromCatalogue:    bodyFromCatalogue,
		Input: jobderive.Input{
			Source:             source,
			ExternalID:         externalID,
			Title:              j.Title,
			Company:            company,
			Location:           j.Location,
			Description:        j.Description,
			WorkMode:           j.WorkMode,
			Countries:          j.Countries,
			FallbackCountries:  j.FallbackCountries,
			Seniority:          statedSeniority(j),
			Category:           j.Category,
			EmploymentType:     j.EmploymentType,
			Engagement:         j.Engagement,
			Skills:             j.Skills,
			ExperienceYearsMin: j.ExperienceYearsMin,
			EducationLevel:     j.EducationLevel,
			EnglishLevel:       j.EnglishLevel,
			SalaryMin:          j.SalaryMin,
			SalaryMax:          j.SalaryMax,
			SalaryCurrency:     j.SalaryCurrency,
			SalaryPeriod:       j.SalaryPeriod,
			IsTechHint:         j.IsTechHint,
		},
		URL:                 j.URL,
		Remote:              j.Remote,
		PostedAt:            j.PostedAt,
		ApplicationDeadline: j.ApplicationDeadline,
		Team:                j.Team,
	})
}
