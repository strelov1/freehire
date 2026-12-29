package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/strelov1/freehire/internal/ingest/applyform"
	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/job/jobview"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/pgerr"
	"github.com/strelov1/freehire/internal/search/search"
	"github.com/strelov1/freehire/internal/search/searchdrain"
)

// searchIndexer adapts the search client to searchdrain.Indexer: it builds each job's
// document from its persisted row (search.FromJob) and pushes the wave as one Meili task.
// It also attaches the job-reality signal and widens the canon's geography with its role
// cluster's, as cmd/embed's semantic indexer does.
type searchIndexer struct {
	client *search.Client
	q      *db.Queries
	// mirror copies each applied wave to facetd; nil when FACETD_URL is unset.
	mirror   *facetdMirror
	rollback *rollbackWrites
}

// docBuilder turns persisted rows into search documents. The indexing wave and the facetd
// retry pass share it, so a document facetd gets later is built exactly as Meilisearch's was.
type docBuilder struct {
	q *db.Queries
}

// clusterKey identifies one role cluster, which is how the job-reality counts are grouped.
type clusterKey struct {
	companySlug     string
	roleFingerprint string
}

// sourceTypeOf is each source's `source_type` document attribute, resolved once from the
// adapter taxonomy (which needs no credential, so every host answers alike).
var sourceTypeOf = sources.SourceTypes(sources.Taxonomy())

// unseenWindows is how long each crawled source's postings may go unseen before search
// withholds them (search.Withheld), resolved once from the same adapter taxonomy.
var unseenWindows = search.UnseenWindows(sources.UnseenWindows(sources.Taxonomy(), search.UnseenWindow))

func (ix searchIndexer) IndexBatch(ctx context.Context, jobs []db.Job) (searchdrain.Wait, error) {
	docs, withheld, err := docBuilder{ix.q}.build(ctx, jobs)
	if err != nil {
		return nil, err
	}
	return ix.writeJobs(ctx, docs, withheld)
}

func (ix searchIndexer) writeJobs(ctx context.Context, docs []search.JobDocument, withheld []int64) (searchdrain.Wait, error) {
	w := search.FacetdWrite{Upserts: docs, Delete: withheld}
	return ix.rollback.submit(ix.client, ix.mirror, w, func(client *search.Client) (searchdrain.Wait, error) {
		return submitJobs(ctx, client, docs, withheld)
	})
}

func submitJobs(ctx context.Context, client *search.Client, docs []search.JobDocument, withheld []int64) (searchdrain.Wait, error) {
	// A withheld job may still have a document from before search withheld it. It is marked closed,
	// because a deletion task costs minutes on this index whatever it is given. Not through
	// search_delete_outbox: that queue treats an open canonical job as reopened and puts it
	// straight back on this one.
	//
	// The marks go before the documents: an idle engine starts on the first task at once, the marks
	// take it 16-31 s and all parts of a wave arrive within 4 s, so it merges those into one pass
	// over the index. With the documents first, part one had a pass of its own, which cost the first
	// wave of a run 18-24 minutes (2026-12-25). Refused marks do not hold the documents back: search
	// gets them now, and the wave is retried whole.
	hide := client.Async()
	refused := hide.CloseJobs(ctx, withheld)
	index := client.Async()
	if err := index.IndexJobs(ctx, docs); err != nil {
		return nil, err
	}
	if refused != nil {
		return nil, hideErr(refused)
	}
	return func(ctx context.Context) error {
		if err := index.Wait(ctx); err != nil {
			return err
		}
		if err := hide.Wait(ctx); err != nil {
			return hideErr(err)
		}
		return nil
	}, nil
}

// readErr leaves a wave to its lease after a failed read of rows its documents need. A damaged row
// keeps back only the jobs that need it.
func readErr(what string, err error) error {
	skip := searchdrain.ErrSkipWave
	if pgerr.IsDataCorrupted(err) {
		skip = searchdrain.ErrSplitWave
	}
	return fmt.Errorf("%w: %s for wave: %w", skip, what, err)
}

func hideErr(err error) error {
	return fmt.Errorf("%w: hide withheld jobs: %w", searchdrain.ErrSkipWave, err)
}

// build returns the documents of the jobs search shows and the ids of those it withholds.
func (b docBuilder) build(ctx context.Context, jobs []db.Job) ([]search.JobDocument, []int64, error) {
	ix := b
	// A job search withholds (no resolved category, no posting body, or a source that
	// stopped showing it; search.Withheld) never enters the index; cmd/reindex's
	// splitJobs applies the same predicate. IndexBatch hides one already indexed. It
	// goes first, so that a damaged row its document would need cannot keep it shown.
	now := time.Now()
	var withheld []int64
	shown := make([]db.Job, 0, len(jobs))
	for _, job := range jobs {
		if search.Withheld(job, now, unseenWindows) {
			withheld = append(withheld, job.ID)
		} else {
			shown = append(shown, job)
		}
	}
	if jobs = shown; len(jobs) == 0 {
		return nil, withheld, nil
	}

	// Resolve role-cluster counts (and geography for clusters with more than one open row)
	// in two queries scoped to the whole wave, not one round trip per job.
	slugs := make([]string, 0, len(jobs))
	prints := make([]string, 0, len(jobs))
	seen := map[clusterKey]struct{}{}
	for _, job := range jobs {
		if !job.RoleFingerprint.Valid || job.RoleFingerprint.String == "" {
			continue
		}
		key := clusterKey{job.CompanySlug, job.RoleFingerprint.String}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		slugs = append(slugs, job.CompanySlug)
		prints = append(prints, job.RoleFingerprint.String)
	}
	counts := map[clusterKey]db.RoleClusterCountsForRow{}
	if len(slugs) > 0 {
		rows, err := ix.q.RoleClusterCountsFor(ctx, db.RoleClusterCountsForParams{
			CompanySlugs:     slugs,
			RoleFingerprints: prints,
		})
		if err != nil {
			log.Printf("search-drain: role-cluster counts for wave: %v", err)
		} else {
			for _, r := range rows {
				counts[clusterKey{r.CompanySlug, r.RoleFingerprint}] = r
			}
		}
	}

	// Geography is asked for EVERY job in the wave, keyed by id. There is no cheap
	// pre-filter for a row that represents nobody, and skipping the merge is destructive
	// (the push replaces the stored union). Such a row answers with its own geography, so
	// merging it is a no-op.
	geoIDs := make([]int64, 0, len(jobs))
	for _, job := range jobs {
		geoIDs = append(geoIDs, job.ID)
	}
	geo := map[int64]db.DuplicateClosureGeoForRow{}
	if len(geoIDs) > 0 {
		rows, err := ix.q.DuplicateClosureGeoFor(ctx, db.DuplicateClosureGeoForParams{
			OwnerIds:    geoIDs,
			Aggregators: sources.TaxonomyAggregatorProviders(),
		})
		if err != nil {
			// Not a degradation this wave may absorb, unlike the counts above. The push is
			// a field-level update, so a document built without the closure union
			// OVERWRITES the widened values already indexed with the canon's own (see
			// search.JobDocument.MergeClosureGeography). Skip the wave; the lease expires
			// and a later run reads the geography again.
			return nil, nil, readErr("duplicate-closure geography", err)
		}
		for _, r := range rows {
			geo[r.OwnerID] = r
		}
	}

	// The application forms' question counts. A first-time document would go without one
	// until something queued it again, so a failed read skips the wave like the read
	// above, and the lease brings it back.
	questions, err := applyform.QuestionCounts(ctx, ix.q, geoIDs)
	if err != nil {
		return nil, nil, readErr("apply-form question counts", err)
	}

	// Which jobs a paid campaign serves right now. Same skip as above: a document built
	// without it would drop a live ad until something queued the job again.
	serving, err := search.ServingCampaigns(ctx, ix.q, geoIDs, now)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: sponsored campaigns for wave: %w", searchdrain.ErrSkipWave, err)
	}

	docs := make([]search.JobDocument, 0, len(jobs))
	for _, job := range jobs {
		doc, err := search.FromJob(job, sourceTypeOf(job.Source))
		if err != nil {
			return nil, nil, fmt.Errorf("build document (job %d): %w", job.ID, err)
		}
		doc.AttachApplyQuestions(questions)
		doc.AttachSponsored(serving)
		repost, mass := int64(1), int64(1)
		if job.RoleFingerprint.Valid && job.RoleFingerprint.String != "" {
			if c, ok := counts[clusterKey{job.CompanySlug, job.RoleFingerprint.String}]; ok {
				repost, mass = c.RepostCount, c.MassCount
			}
		}
		reality := jobview.ClassifyReality(job, now, int(repost), int(mass))
		doc.Reality = &reality
		if g, ok := geo[job.ID]; ok {
			doc.MergeClosureGeography(jobview.ClosureGeo{Countries: g.Countries, Regions: g.Regions, Cities: g.Cities, Metros: g.Metros})
		}
		docs = append(docs, doc)
	}
	return docs, withheld, nil
}

// facetDeleter rechecks current state before changing index visibility. Missing
// and private rows are removed; closed and duplicate rows retain their content.
type facetDeleter struct {
	client   *search.Client
	q        *db.Queries
	mirror   *facetdMirror // nil when FACETD_URL is unset
	rollback *rollbackWrites
}

func (d facetDeleter) DeleteBatch(ctx context.Context, jobIDs []int64) (searchdrain.Wait, error) {
	rows, err := d.q.PrepareSearchDeletions(ctx, jobIDs)
	if err != nil {
		return nil, fmt.Errorf("%w: prepare removals: %w", searchdrain.ErrSkipWave, err)
	}
	var closed, duplicates, removed []int64
	for _, row := range rows {
		if row.HardDelete {
			removed = append(removed, row.JobID)
		} else {
			if row.IsClosed {
				closed = append(closed, row.JobID)
			}
			if row.IsDuplicate {
				duplicates = append(duplicates, row.JobID)
			}
		}
	}
	return d.writeRemovals(ctx, closed, duplicates, removed)
}

func (d facetDeleter) writeRemovals(ctx context.Context, closed, duplicates, removed []int64) (searchdrain.Wait, error) {
	w := search.FacetdWrite{Close: closed, Duplicate: duplicates, Delete: removed}
	return d.rollback.submit(d.client, d.mirror, w, func(client *search.Client) (searchdrain.Wait, error) {
		return submitRemovals(ctx, client, closed, duplicates, removed)
	})
}

func submitRemovals(ctx context.Context, client *search.Client, closed, duplicates, removed []int64) (searchdrain.Wait, error) {
	mark, remove := client.Async(), client.Async()
	if err := mark.CloseJobs(ctx, closed); err != nil {
		return nil, markErr(err)
	}
	if err := mark.MarkDuplicateJobs(ctx, duplicates); err != nil {
		return nil, markErr(err)
	}
	if err := remove.DeleteJobs(ctx, removed); err != nil {
		return nil, err
	}
	return func(ctx context.Context) error {
		if err := mark.Wait(ctx); err != nil {
			return markErr(err)
		}
		if err := remove.Wait(ctx); err != nil {
			return err
		}
		return nil
	}, nil
}

func markErr(err error) error {
	return fmt.Errorf("%w: update visibility markers: %w", searchdrain.ErrSkipWave, err)
}
