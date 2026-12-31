//go:build integration

package linkimport

import (
	"context"
	"testing"

	"github.com/strelov1/freehire/internal/ai/enrich"
	"github.com/strelov1/freehire/internal/ingest/boardcatalog"
	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/job/job"
	"github.com/strelov1/freehire/internal/job/jobderive"
	"github.com/strelov1/freehire/internal/platform/db"
)

func TestWriteNativeTransfersContentAndCrawlOwnershipAtomically(t *testing.T) {
	pool := startPostgres(t)
	ctx, q := context.Background(), db.New(pool)
	origin, err := job.New(job.Draft{Input: jobderive.Input{Source: "linkedin", ExternalID: "software engineer:4472812273", Title: "Senior Java Software Engineer", Company: "Gist Limited", Description: "Description discovered on LinkedIn."}, URL: "https://www.linkedin.com/jobs/view/4472812273/"})
	if err != nil {
		t.Fatal(err)
	}
	created, err := q.UpsertJob(ctx, origin.Fields().UpsertParams())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE jobs SET enrichment='{\"summary\":\"Old discovery enrichment\"}', enriched_at=now(), enrichment_version=$2 WHERE id=$1", created.ID, enrich.Version); err != nil {
		t.Fatal(err)
	}
	previous, err := q.GetJob(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := q.RequeueSearchOutbox(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
	var oldQueue int64
	if err := pool.QueryRow(ctx, "UPDATE search_outbox SET claimed_at=now(), attempts=8,failed_at=now(),last_error='old lease' WHERE job_id=$1 RETURNING id", created.ID).Scan(&oldQueue); err != nil {
		t.Fatal(err)
	}
	var oldEnrichmentID int64
	if err := pool.QueryRow(ctx, "INSERT INTO enrichment_outbox(job_id,target_version,attempts,claimed_at,failed_at,last_error) VALUES($1,$2,8,now(),now(),'old discovery failure') RETURNING id", created.ID, enrich.Version).Scan(&oldEnrichmentID); err != nil {
		t.Fatal(err)
	}
	const host = "gistworld.mua.hrdepartment.com"
	minimum, maximum := 90000, 120000
	native := NativeDestination{Entry: sources.CompanyEntry{Provider: "hrsmart", Board: host, Company: "Gist Limited"}, Job: sources.Job{ExternalID: host + ":3735", URL: "https://" + host + "/hrsmart/ats/Posting/view/3735", Title: previous.Title, Company: previous.Company, Description: "The native ATS supplied the current Java role.", Location: "Basingstoke, United Kingdom"}}
	native.Job.SalaryMin, native.Job.SalaryMax = &minimum, &maximum
	native.Job.SalaryCurrency, native.Job.SalaryPeriod = "GBP", "year"
	native.Job.Location = "Remote"
	native.Job.Countries, native.Job.EmploymentType = []string{"gb"}, "full_time"
	im := New(pool, q, nil, nil, sources.All(nil), nil)
	result, err := im.WriteNative(ctx, &previous, native)
	if err != nil {
		t.Fatal(err)
	}
	current, err := q.GetJobBySlug(ctx, previous.PublicSlug)
	if err != nil || current.ID != previous.ID || current.Source != "hrsmart" || current.ExternalID != native.Job.ExternalID || current.URL != native.Job.URL || current.Description != native.Job.Description || result.PublicSlug != previous.PublicSlug {
		t.Fatalf("native ownership/content = %+v, result %+v, %v", current, result, err)
	}
	if !current.SalaryMinSource.Valid || current.SalaryMinSource.Int32 != int32(minimum) || !current.SalaryMaxSource.Valid || current.SalaryMaxSource.Int32 != int32(maximum) || current.SalaryCurrencySource != "GBP" || current.SalaryPeriodSource != "year" || current.EmploymentType != "full_time" || len(current.Countries) != 1 || current.Countries[0] != "gb" {
		t.Fatalf("native structured salary/geography/employment was lost: %+v", current)
	}
	if current.EnrichedAt.Valid || current.EnrichmentVersion != 0 || string(current.Enrichment) != "{}" {
		t.Fatalf("native transfer retained discovery enrichment: %s v%d", current.Enrichment, current.EnrichmentVersion)
	}
	if entry, found, err := boardcatalog.NewQueriesRepository(q).Entry(ctx, "hrsmart", host); err != nil || !found || entry.Company != previous.Company {
		t.Fatalf("native board missing: %+v, %v, %v", entry, found, err)
	}
	if schedule, err := q.GetIngestSchedule(ctx, "hrsmart"); err != nil || !schedule.Enabled || !schedule.Managed {
		t.Fatalf("native owner has no automatic crawl schedule: %+v, %v", schedule, err)
	}
	var newQueue int64
	var retryable bool
	if err := pool.QueryRow(ctx, "SELECT id,attempts=0 AND failed_at IS NULL AND last_error='' FROM search_outbox WHERE job_id=$1", current.ID).Scan(&newQueue, &retryable); err != nil || oldQueue == newQueue || !retryable {
		t.Fatalf("new source was not queued safely: old=%d new=%d retryable=%v, %v", oldQueue, newQueue, retryable, err)
	}
	var freshEnrichmentID int64
	if err := pool.QueryRow(ctx, "SELECT id,attempts=0 AND claimed_at IS NULL AND failed_at IS NULL FROM enrichment_outbox WHERE job_id=$1", current.ID).Scan(&freshEnrichmentID, &retryable); err != nil || !retryable || freshEnrichmentID == oldEnrichmentID {
		t.Fatalf("native content reused a failed or stale enrichment lease: old=%d new=%d retryable=%v err=%v", oldEnrichmentID, freshEnrichmentID, retryable, err)
	}
}

func TestWriteNativeFilesAMergedCompanyUnderThePageItMovedTo(t *testing.T) {
	pool := startPostgres(t)
	ctx, q := t.Context(), db.New(pool)
	if _, err := pool.Exec(ctx, `INSERT INTO company_slug_aliases (alias_slug, canonical_slug, folded_key, reason)
		VALUES ('gist', 'gist-uk', 'gist', 'spelling')`); err != nil {
		t.Fatal(err)
	}
	const host = "gistworld.mua.hrdepartment.com"
	res, err := New(pool, q, nil, nil, sources.All(nil), nil).WriteNative(ctx, nil, NativeDestination{
		Entry: sources.CompanyEntry{Provider: "hrsmart", Board: host, Company: "Gist Limited"},
		Job:   sources.Job{ExternalID: host + ":1", URL: "https://" + host + "/hrsmart/ats/Posting/view/1", Title: "Java Engineer", Company: "Gist Limited", Description: "A role."},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.CompanySlug != "gist-uk" {
		t.Errorf("filed under %q, want gist-uk", res.CompanySlug)
	}
}
