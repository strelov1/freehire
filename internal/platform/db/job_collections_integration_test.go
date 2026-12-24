//go:build integration

// Integration tests for jobs.collections, the copy of the company's curated-collection set that a
// posting carries: it is taken when the posting is inserted, and cmd/import-collections brings the
// open postings that differ in line. Both are SQL behavior, so they run against a real Postgres.
// Run with: go test -tags=integration ./internal/platform/db/
package db

import (
	"context"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func insertCompanyWithCollections(t *testing.T, pool *pgxpool.Pool, slug, name string, collections []string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO companies (slug, name, collections) VALUES ($1, $2, $3)`,
		slug, name, collections); err != nil {
		t.Fatalf("insert company %q: %v", slug, err)
	}
}

// insertJobForCompany seeds an ordinary, SEARCHABLE posting: public, with a body and
// a resolved category. Public and bodied are not decoration — RefreshCompanyFacets scopes
// its counts to what the job search index will hold, so a row missing either would be
// counted by no company. Tests that want an unsearchable row ask for one by name.
func insertJobForCompany(t *testing.T, pool *pgxpool.Pool, externalID, companySlug string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO jobs (source, external_id, url, title, public_slug, company_slug,
		                   description, category)
		 VALUES ('test', $1, 'http://example.test', 'A job', 'job-' || $1, $2,
		         'We are hiring.', 'backend')`,
		externalID, companySlug); err != nil {
		t.Fatalf("insert job %q: %v", externalID, err)
	}
}

// insertUnsearchableJob seeds a posting the job search index drops, so it must not
// reach a company's counts or facets either. `flaw` picks which exclusion to trip:
// "private" or "no-body".
func insertUnsearchableJob(t *testing.T, pool *pgxpool.Pool, externalID, companySlug, flaw string) {
	t.Helper()
	body, category, private := "We are hiring.", "backend", false
	switch flaw {
	case "private":
		private = true
	case "no-body":
		body = ""
	default:
		t.Fatalf("insertUnsearchableJob: unknown flaw %q", flaw)
	}
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO jobs (source, external_id, url, title, public_slug, company_slug,
		                   description, category, is_private, enrichment)
		 VALUES ('test', $1, 'http://example.test', 'A job', 'job-' || $1, $2,
		         $3, $4, $5, '{"category":"other"}'::jsonb)`,
		externalID, companySlug, body, category, private); err != nil {
		t.Fatalf("insert unsearchable job %q: %v", externalID, err)
	}
}

func jobCollections(t *testing.T, pool *pgxpool.Pool, externalID string) []string {
	t.Helper()
	var got []string
	if err := pool.QueryRow(context.Background(),
		`SELECT collections FROM jobs WHERE external_id = $1`, externalID).Scan(&got); err != nil {
		t.Fatalf("read job collections %q: %v", externalID, err)
	}
	return got
}

func retagCompany(t *testing.T, pool *pgxpool.Pool, slug string, collections ...string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`UPDATE companies SET collections = COALESCE($2::text[], '{}') WHERE slug = $1`, slug, collections); err != nil {
		t.Fatalf("tag company %q: %v", slug, err)
	}
}

func TestANewPostingTakesTheTagsOfItsCompany(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	truncate(t, pool)
	insertCompanyWithCollections(t, pool, "stripe", "Stripe", []string{"yc", "bigtech"})
	want := func(when, externalID string, collections ...string) {
		t.Helper()
		if got := jobCollections(t, pool, externalID); !slices.Equal(got, collections) {
			t.Errorf("%s: %s carries %v, want %v", when, externalID, got, collections)
		}
	}

	crawled := ingestParams("stripe:1", "Backend Engineer")
	crawled.Company, crawled.CompanySlug = "Stripe", "stripe"
	if _, err := ingestUpsert(ctx, q, crawled); err != nil {
		t.Fatal(err)
	}
	want("crawled", "stripe:1", "yc", "bigtech")
	if _, err := ingestUpsert(ctx, q, ingestParams("acme:1", "Backend Engineer")); err != nil {
		t.Fatal(err)
	}
	want("crawled from a company nobody tagged", "acme:1")
	moderator := insertUser(t, pool, "moderator@example.test")
	manual := manualParams("https://example.test/stripe", "Backend Engineer", moderator, moderator)
	manual.Company, manual.CompanySlug = "Stripe", "stripe"
	if _, err := q.UpsertManualJob(ctx, manual); err != nil {
		t.Fatal(err)
	}
	want("added by a moderator", manual.ExternalID, "yc", "bigtech")

	// A later crawl leaves the set alone: only the pass that also tells search may change it.
	retagCompany(t, pool, "stripe", "yc")
	crawled.Title = "Senior Backend Engineer"
	if _, err := ingestUpsert(ctx, q, crawled); err != nil {
		t.Fatal(err)
	}
	want("crawled again", "stripe:1", "yc", "bigtech")
}

func TestCopyCompanyCollectionsToJobs(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	truncate(t, pool)
	names := func(sql string, args ...any) []string {
		t.Helper()
		rows, err := pool.Query(ctx, sql, args...)
		if err != nil {
			t.Fatal(err)
		}
		got, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	insertCompanyWithCollections(t, pool, "stripe", "Stripe", []string{"yc", "bigtech"})
	insertCompanyWithCollections(t, pool, "globex", "Globex", []string{})
	insertCompanyWithCollections(t, pool, "initech", "Initech", []string{"yc"})
	insertJobForCompany(t, pool, "globex-1", "globex")
	insertJobForCompany(t, pool, "initech-1", "initech")
	insertJobForCompany(t, pool, "stripe-1", "stripe")
	insertJobForCompany(t, pool, "stripe-copy", "stripe")
	insertJobForCompany(t, pool, "stripe-late", "stripe")
	insertJobForCompany(t, pool, "stripe-closed", "stripe")
	insertUnsearchableJob(t, pool, "stripe-private", "stripe", "private")
	insertJobForCompany(t, pool, "merged-1", "initech-inc")
	for _, stmt := range []string{
		`UPDATE jobs SET collections = '{yc}' WHERE external_id IN ('globex-1', 'initech-1')`,
		`UPDATE jobs SET duplicate_of_role = (SELECT id FROM jobs WHERE external_id = 'stripe-1') WHERE external_id = 'stripe-copy'`,
		`UPDATE jobs SET closed_at = now() WHERE external_id = 'stripe-closed'`,
		// A drain wave has already claimed stripe-1, so it read the posting without the new set.
		`DELETE FROM search_outbox`,
		`INSERT INTO search_outbox (job_id, claimed_at) SELECT id, now() FROM jobs WHERE external_id = 'stripe-1'`,
	} {
		if _, err := pool.Exec(ctx, stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	var claimed int64
	if err := pool.QueryRow(ctx, `SELECT id FROM search_outbox`).Scan(&claimed); err != nil {
		t.Fatal(err)
	}
	// A merge moves a posting to a tagged company and tells search nothing.
	if _, err := q.RekeyCompanySlugChunk(ctx, RekeyCompanySlugChunkParams{
		AliasSlug: "initech-inc", CanonicalSlug: "initech", ChunkSize: 10,
	}); err != nil {
		t.Fatal(err)
	}

	ids, err := q.ListJobsWithOutdatedCollections(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := names(`SELECT j.external_id FROM unnest($1::bigint[]) WITH ORDINALITY u(id, n) JOIN jobs j USING (id) ORDER BY n`, ids)
	if want := []string{"globex-1", "stripe-1", "stripe-copy", "stripe-late", "merged-1"}; !slices.Equal(got, want) {
		t.Fatalf("outdated postings: %v, want %v", got, want)
	}

	// One of them closes between the read and the update.
	if _, err := pool.Exec(ctx, `UPDATE jobs SET closed_at = now() WHERE external_id = 'stripe-late'`); err != nil {
		t.Fatal(err)
	}
	const lastWrite = `SELECT max(updated_at)::text FROM jobs`
	before := names(lastWrite)
	if n, err := q.CopyCompanyCollectionsToJobs(ctx, ids); err != nil || n != 4 {
		t.Fatalf("updated %d postings (%v), want 4", n, err)
	}
	for externalID, want := range map[string][]string{
		"stripe-1": {"yc", "bigtech"}, "stripe-copy": {"yc", "bigtech"}, "globex-1": {}, "initech-1": {"yc"}, "merged-1": {"yc"},
		"stripe-late": {}, "stripe-closed": {}, "stripe-private": {},
	} {
		if got := jobCollections(t, pool, externalID); !slices.Equal(got, want) {
			t.Errorf("%s carries %v, want %v", externalID, got, want)
		}
	}
	if after := names(lastWrite); !slices.Equal(after, before) {
		t.Errorf("updated_at moved from %v to %v: the sitemap would announce every tagged page as changed", before, after)
	}

	// Search is told about every changed posting it lists. The copy is not one of them.
	const queued = `SELECT j.external_id FROM search_outbox o JOIN jobs j ON j.id = o.job_id ORDER BY 1`
	if got, want := names(queued), []string{"globex-1", "merged-1", "stripe-1"}; !slices.Equal(got, want) {
		t.Errorf("queued for search: %v, want %v", got, want)
	}
	// The wave in flight completes the entry it claimed. The posting's new one must survive that.
	if err := q.DeleteSearchOutboxEntries(ctx, []int64{claimed}); err != nil {
		t.Fatal(err)
	}
	if got := names(queued); len(got) != 3 {
		t.Errorf("queued once the claimed entry is completed: %v, want all three", got)
	}

	if ids, err = q.ListJobsWithOutdatedCollections(ctx); err != nil || len(ids) != 0 {
		t.Errorf("%d postings still outdated (%v)", len(ids), err)
	}
}
