// Package linkimport imports one vacancy into the catalog from its page URL. Some
// postings live only as a single detail page that no board feed enumerates (a Teamtailor
// custom-domain site with an empty listing, a Breezy private-link posting), so a board
// entry cannot reach them — but a link to the page can.
//
// It is the on-demand counterpart to the board crawlers, and the shared engine behind
// both surfaces that offer it: cmd/resolve-url (an operator with a list of URLs) and the
// browser extension's "add this page" (a signed-in user standing on a vacancy we lack).
// Keeping it in one package keeps one definition of the import: the registry order, the
// canonical write path, the enrichment enqueue, and the search push.
package linkimport

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/ai/enrich"
	"github.com/strelov1/freehire/internal/dict/normalize"
	"github.com/strelov1/freehire/internal/ingest/atsboard"
	"github.com/strelov1/freehire/internal/ingest/boardcatalog"
	"github.com/strelov1/freehire/internal/ingest/linksource"
	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/job/job"
	"github.com/strelov1/freehire/internal/job/jobdedup"
	"github.com/strelov1/freehire/internal/job/jobderive"
	"github.com/strelov1/freehire/internal/job/jobview"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/search/search"
)

// Result identifies the posting an import wrote, under the destination's own catalog
// identity — so a later crawl of the same posting from its board dedups onto this row.
type Result struct {
	Source     string
	ExternalID string
	PublicSlug string
	// CompanySlug is the employer the posting was filed under, empty when the page named no
	// company. The intake asks the catalog about it to tell a genuinely new employer from one
	// we already carry under another ATS.
	CompanySlug string
	// Deduped reports that the catalog already carried this vacancy, so the row just written
	// was marked a duplicate of it and PublicSlug names the CANONICAL posting rather than the
	// row this import wrote. The row is written rather than skipped because it is what makes
	// the submitted URL resolvable at all: FindOpenJobByURL matches duplicates and answers
	// with the posting they duplicate.
	Deduped bool
}

// BoardResolver detects the ATS board embedded in a page whose host says nothing — a company
// careers site on its own domain. internal/ingest/boardresolve satisfies it. Optional: a nil one
// simply drops the vanity-domain fallback.
type BoardResolver interface {
	Resolve(ctx context.Context, rawURL string) (source, board, canonical string, ok bool)
}

// Importer resolves job URLs and writes what it parses. idx may be nil (no search engine
// configured), which skips the index push.
type Importer struct {
	pool *pgxpool.Pool
	q    *db.Queries
	idx  *search.Client
	reg  []linksource.Source
	// catalog is the board catalogue a board is read through, shared with reg's board
	// coverage so every board read hands the adapter the entry a crawl would.
	catalog linksource.BoardCatalog
	// ingest is the provider-keyed crawl registry, kept alongside reg because the
	// vanity-domain fallback reaches a board directly rather than through an adapter's Match.
	ingest   map[string]sources.Source
	boards   BoardResolver
	linkedin sources.Source
}

// New builds an Importer over the given database and HTTP transport. ingest is the
// provider-keyed ingest registry, which board coverage reuses to read a vacancy on any ATS
// that has a crawler but no single-page adapter; a nil registry disables that step and is
// what tests with a canned page pass. The resolver order itself lives in
// linksource.ImportRegistry, so it is stated once.
// sourceTypeOf is each source's `source_type` search attribute, resolved once from the
// adapter taxonomy (which needs no credential, so every host answers alike).
var sourceTypeOf = sources.SourceTypes(sources.Taxonomy())

// unseenWindows is how long each crawled source's postings may go unseen before search
// withholds them (search.Withheld), resolved once from the same adapter taxonomy.
var unseenWindows = search.UnseenWindows(sources.UnseenWindows(sources.Taxonomy(), search.UnseenWindow))

func New(pool *pgxpool.Pool, q *db.Queries, idx *search.Client, c linksource.Client, ingest map[string]sources.Source, boards BoardResolver) *Importer {
	catalog := boardcatalog.NewQueriesRepository(q)
	return &Importer{
		pool:     pool,
		q:        q,
		idx:      idx,
		reg:      linksource.ImportRegistry(c, ingest, catalog),
		catalog:  catalog,
		ingest:   ingest,
		boards:   boards,
		linkedin: sources.NewLinkedIn(c),
	}
}

// Board is an ATS board a caller has already resolved for the link it is importing. The intake
// resolves one on every link before importing it, and it can name a board no URL parse would
// reach — a storefront on the company's own domain whose posting id gives away the greenhouse
// board behind it. A zero Board simply means "unknown".
type Board struct {
	Source string
	Board  string
	// Region is the board's data residency (atsboard.Region), empty for the default one. A
	// link on the company's own domain does not carry it.
	Region string
}

func (b Board) known() bool { return b.Source != "" && b.Board != "" }

// Import resolves raw through the registry and writes the vacancy it parses — see Resolve
// for the resolution sequence and Write for the persistence. A non-nil error is a transient
// fetch/parse failure or a write failure.
func (im *Importer) Import(ctx context.Context, raw string, known Board) (Result, bool, error) {
	if linkedInURL(raw) {
		prepared, err := im.PrepareLinkedIn(ctx, raw)
		if err != nil {
			return Result{}, false, err
		}
		return im.WriteLinkedIn(ctx, prepared)
	}
	resolved, ok, err := im.Resolve(ctx, raw, known)
	if err != nil || !ok {
		return Result{}, ok, err
	}
	return im.Write(ctx, resolved)
}

// Resolve runs Import's resolution sequence — host-scoped adapters and board coverage
// first, the caller's already-known board next, a vanity-domain board fetch, and the
// generic JSON-LD fallback last — WITHOUT writing anything. ok=false means the page is not
// a single vacancy we can read (no adapter matched, or the page carries no posting).
//
// This is the seam a caller needs when a generic-fallback match must be treated
// differently from a recognized-ATS match (see internal/ingest/jdresolve, which writes a
// recognized match as a normal public job via Write, but a generic match — an unverified
// third-party scrape — as a private job instead). Import itself does not make that
// distinction: it always writes through Write, so a caller that needs to branch on
// resolved.Source before deciding how to persist must call Resolve directly.
//
// known is the board the caller already resolved, and it only ever overrides the generic
// resolver — the host-scoped adapters and board coverage already resolve a board's own
// identity, and cost less. Generic reads any page with a JobPosting block and reports it
// under (weblink, <the URL>): correct when nothing better is known, but a second row for a
// posting we crawl under (greenhouse, <board>:<id>) when a board IS known. Preferring the
// board there is what keeps a storefront link from duplicating the posting it points at.
func (im *Importer) Resolve(ctx context.Context, raw string, known Board) (linksource.Resolved, bool, error) {
	if linkedInURL(raw) {
		prepared, err := im.PrepareLinkedIn(ctx, raw)
		if err != nil {
			return linksource.Resolved{}, false, err
		}
		if prepared.Native != nil {
			return linksource.Resolved{Source: prepared.Native.Entry.Provider, Job: prepared.Native.Job, Board: &prepared.Native.Entry, EmployerWebsite: prepared.Native.EmployerWebsite}, true, nil
		}
		if prepared.Posting.ApplyMethod == sources.ApplyOnSite {
			return linksource.Resolved{Source: "linkedin", Job: prepared.Posting}, true, nil
		}
		return linksource.Resolved{}, false, nil
	}
	resolved, err := linksource.ResolveLinks(ctx, im.reg, []string{raw})
	if err != nil {
		return linksource.Resolved{}, false, err
	}
	if len(resolved) > 0 && resolved[0].Source == linksource.GenericSource && linkedInURL(resolved[0].Job.URL) {
		// A shortener may land on LinkedIn after the input-host gate. Its JSON-LD
		// says nothing about application ownership; retain the link for triage.
		return linksource.Resolved{}, false, fmt.Errorf("LinkedIn redirect requires verified application ownership")
	}
	if len(resolved) == 0 || resolved[0].Source == linksource.GenericSource {
		if r, ok := im.resolveOnKnownBoard(ctx, raw, known); ok {
			// A board the catalogue does not hold yet names no employer; the page's markup may.
			if r.Job.Company == "" && len(resolved) > 0 {
				r.Job.Company = resolved[0].Job.Company
			}
			return r, true, nil
		}
	}
	if len(resolved) == 0 {
		if r, ok := im.resolveVanityDomain(ctx, raw); ok {
			return r, true, nil
		}
		return linksource.Resolved{}, false, nil
	}
	return resolved[0], true, nil
}

// resolveOnKnownBoard reads the posting from the board the caller named, so it is stored under
// the identity a crawl of that board would give it. A board we cannot crawl (no ingest adapter)
// or a posting absent from it leaves the caller's own resolution in place.
func (im *Importer) resolveOnKnownBoard(ctx context.Context, raw string, known Board) (linksource.Resolved, bool) {
	if !known.known() || im.ingest == nil {
		return linksource.Resolved{}, false
	}
	job, ok, err := linksource.ResolveOnBoard(ctx, im.ingest, im.catalog, known.Source, known.Board, known.Region, raw)
	if err != nil {
		log.Printf("linkimport: known board %s/%s for %s: %v", known.Source, known.Board, raw, err)
		return linksource.Resolved{}, false
	}
	if !ok {
		return linksource.Resolved{}, false
	}
	return linksource.Resolved{Source: known.Source, Job: job}, true
}

// resolveVanityDomain is the last thing tried before a link is given up on: a company careers
// page on its OWN domain, whose host tells us nothing but whose markup links to the ATS board
// behind it. Fetching the page reveals (source, board), and from there it is an ordinary board
// read.
//
// It cannot be a link-source adapter, because an adapter is chosen by Match — a pure, offline
// predicate — and ResolveLinks commits to the single adapter Find returns. So the page fetch
// is orchestrated here, after every offline resolver has passed.
func (im *Importer) resolveVanityDomain(ctx context.Context, raw string) (linksource.Resolved, bool) {
	if im.boards == nil || im.ingest == nil {
		return linksource.Resolved{}, false
	}
	source, board, canonical, ok := im.boards.Resolve(ctx, raw)
	if !ok {
		return linksource.Resolved{}, false
	}
	job, ok, err := linksource.ResolveOnBoard(ctx, im.ingest, im.catalog, source, board, atsboard.Region(canonical), raw)
	if err != nil {
		log.Printf("linkimport: board %s/%s for vanity link %s: %v", source, board, raw, err)
		return linksource.Resolved{}, false
	}
	if !ok {
		return linksource.Resolved{}, false
	}
	return linksource.Resolved{Source: source, Job: job}, true
}

// draftFrom maps a resolved vacancy onto the aggregate's draft. The destination
// adapter's posted date rides the draft rather than being written over the mapped
// params, so the derived columns fingerprint the posted_at that is actually stored.
func draftFrom(r linksource.Resolved) job.Draft {
	// A posting under a shared neutral label keeps its board's own company slug (Job.CompanyKey).
	var slug string
	if r.Job.CompanyKey != "" {
		slug = normalize.CompanySlug(r.Job.CompanyKey)
	}
	return job.Draft{
		CanonicalCompanySlug: slug,
		Input: jobderive.Input{
			Source:             r.Source,
			ExternalID:         r.Job.ExternalID,
			Title:              r.Job.Title,
			Company:            r.Job.Company,
			Location:           r.Job.Location,
			Description:        r.Job.Description,
			WorkMode:           r.Job.WorkMode,
			Countries:          r.Job.Countries,
			FallbackCountries:  r.Job.FallbackCountries,
			Seniority:          sources.StatedSeniority(r.Job),
			Category:           r.Job.Category,
			EmploymentType:     r.Job.EmploymentType,
			Engagement:         r.Job.Engagement,
			Skills:             r.Job.Skills,
			ExperienceYearsMin: r.Job.ExperienceYearsMin,
			EducationLevel:     r.Job.EducationLevel,
			EnglishLevel:       r.Job.EnglishLevel,
			SalaryMin:          r.Job.SalaryMin,
			SalaryMax:          r.Job.SalaryMax,
			SalaryCurrency:     r.Job.SalaryCurrency,
			SalaryPeriod:       r.Job.SalaryPeriod,
			IsTechHint:         r.Job.IsTechHint,
		},
		URL:                 r.Job.URL,
		Remote:              r.Job.Remote,
		PostedAt:            r.Job.PostedAt,
		ApplicationDeadline: r.Job.ApplicationDeadline,
		// A URL import shares the board crawl's identity, so an empty team would overwrite the crawled one.
		Team: r.Job.Team,
	}
}

// Write persists one resolved job through the Job aggregate factory and the canonical
// UpsertJob, enqueuing it for enrichment in the same transaction — the same write path as
// ingest and tg-extract, so facets, slugs and the enrichment outbox stay consistent.
// Exported so a caller that resolved via Resolve can write on its own terms (see Resolve).
func (im *Importer) Write(ctx context.Context, r linksource.Resolved) (Result, bool, error) {
	if r.Source == linksource.GenericSource && linkedInURL(r.Job.URL) {
		return Result{}, false, fmt.Errorf("LinkedIn posting cannot be published through generic JSON-LD")
	}
	if r.Board != nil {
		if r.Source != r.Board.Provider {
			return Result{}, false, fmt.Errorf("native destination source does not match its verified board")
		}
		res, err := im.WriteNative(ctx, nil, NativeDestination{Entry: *r.Board, Job: r.Job, EmployerWebsite: r.EmployerWebsite})
		return res, err == nil, err
	}
	j, err := job.New(draftFrom(r))
	if err != nil {
		return Result{}, false, err
	}

	tx, err := im.pool.Begin(ctx)
	if err != nil {
		return Result{}, false, err
	}
	defer tx.Rollback(ctx)
	qtx := im.q.WithTx(tx)
	f := j.Fields()
	if err := f.ResolveCompany(ctx, qtx); err != nil {
		return Result{}, false, err
	}
	params := f.UpsertParams()
	res, err := job.Upsert(ctx, tx, params)
	if err != nil {
		return Result{}, false, err
	}
	// The upsert returns narrow columns; the complete row (the stored slug, which an existing
	// row keeps, and the liveness stamps the search-document rules read) comes back through
	// the jobs_read view, as it stood when the write returned.
	saved, err := qtx.GetJob(ctx, res.ID)
	if err != nil {
		return Result{}, false, err
	}
	// Asked AFTER the upsert, because the answer depends on the written row's id. Only a
	// URL-keyed generic import can shadow a posting we already crawled: a board identity
	// is deduplicated by UpsertJob's ON CONFLICT (source, external_id) before it gets here.
	canon, deduped := db.CanonicalJobForRoleRow{}, false
	if params.Source == linksource.GenericSource {
		canon, deduped = jobdedup.CanonicalForRole(ctx, qtx, params, saved.ID)
	}
	if deduped {
		if _, err := qtx.MarkJobDuplicateOfRole(ctx, db.MarkJobDuplicateOfRoleParams{
			ID:              saved.ID,
			DuplicateOfRole: pgtype.Int8{Int64: canon.ID, Valid: true},
		}); err != nil {
			return Result{}, false, err
		}
	} else {
		// A duplicate never reaches search, so enriching it pays an LLM for an invisible row.
		if _, err := qtx.EnqueueJobEnrichment(ctx, db.EnqueueJobEnrichmentParams{
			TargetVersion: int32(enrich.Version),
			JobID:         saved.ID,
		}); err != nil {
			return Result{}, false, err
		}
		// The push below is best-effort, and a drain wave that read this posting while search
		// still withheld it hides the pushed document when it ends. This entry outlives that wave.
		if err := qtx.RequeueSearchOutbox(ctx, saved.ID); err != nil {
			return Result{}, false, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Result{}, false, err
	}
	// MarkJobDuplicateOfRole already queued a visibility update in the transaction.
	// Let the drain recheck current state instead of submitting a second mutation.
	if !deduped {
		im.index(ctx, saved)
	}

	out := Result{
		Source:      saved.Source,
		ExternalID:  saved.ExternalID,
		PublicSlug:  saved.PublicSlug,
		CompanySlug: saved.CompanySlug,
		Deduped:     deduped,
	}
	if deduped {
		out.PublicSlug = canon.PublicSlug
	}
	return out, true, nil
}

// index pushes a just-written open job to the live search index, best-effort — same doc
// build as cmd/ingest, so the company page and /jobs search show it immediately instead of
// waiting for the next drain. Unlike ingest it does NOT gate on Inserted/Changed: an
// import is an explicit act on one URL, so a re-import must (re)index an already-present
// posting rather than silently no-op on an unchanged hash. The Meili upsert is idempotent.
// A build or push failure is logged and swallowed: the queue entry Write left brings the
// posting to the index with a later drain. A non-canonical repost, a closed job, or one
// search withholds (search.Withheld: no posting body, or a source that stopped showing it)
// is never made searchable, matching cmd/reindex/cmd/search-drain.
func (im *Importer) index(ctx context.Context, saved db.Job) {
	if im.idx == nil || saved.DuplicateOf.Valid || saved.ClosedAt.Valid ||
		search.Withheld(saved, time.Now(), unseenWindows) {
		return
	}
	// The job-reality signal needs this role's cluster counts; a lookup failure degrades
	// to a unique role (counts 1) rather than skipping the push.
	repost, mass := int64(1), int64(1)
	if c, err := im.q.RoleClusterCount(ctx, db.RoleClusterCountParams{
		CompanySlug:     saved.CompanySlug,
		RoleFingerprint: saved.RoleFingerprint,
	}); err == nil {
		repost, mass = c.RepostCount, c.MassCount
	}
	doc, err := search.FromJob(saved, sourceTypeOf(saved.Source))
	if err != nil {
		log.Printf("linkimport: build index doc for job %d: %v", saved.ID, err)
		return
	}
	reality := jobview.ClassifyReality(saved, time.Now(), int(repost), int(mass))
	doc.Reality = &reality
	// Widen the row with the geography of everything it represents — the push is a
	// complete document replacement, so omitting this replaces the reindex's union with this
	// row's own narrow set. Asked unconditionally: there is no cheap "represents nobody"
	// test, and wanting one is what made the old gate default to asking anyway. The wave
	// query takes a slice, so a single row is a one-element one; an empty result means no
	// widening, which is exactly what a row representing nobody should get.
	rows, err := im.q.DuplicateClosureGeoFor(ctx, db.DuplicateClosureGeoForParams{
		OwnerIds:    []int64{saved.ID},
		Aggregators: sources.TaxonomyAggregatorProviders(),
	})
	if err != nil {
		log.Printf("linkimport: duplicate-closure geography for job %d: %v", saved.ID, err)
		return
	}
	for _, g := range rows {
		doc.MergeClosureGeography(jobview.ClosureGeo{Countries: g.Countries, Regions: g.Regions, Cities: g.Cities, Metros: g.Metros})
	}
	if err := im.idx.SubmitJobs(ctx, []search.JobDocument{doc}); err != nil {
		log.Printf("linkimport: index job %d: %v", saved.ID, err)
	}
}
