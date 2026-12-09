//go:build integration

package main

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/strelov1/freehire/internal/ai/enrich"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

func TestInvalidatedClaimCannotOverwritePromotedJobEnrichment(t *testing.T) {
	for _, overlap := range []bool{false, true} {
		name := "after_commit"
		if overlap {
			name = "during_transfer"
		}
		t.Run(name, func(t *testing.T) {
			pool := testdb.Pool(t)
			ctx := context.Background()
			q := db.New(pool)
			original, err := q.UpsertJob(ctx, db.UpsertJobParams{Source: "linkedin", ExternalID: "search:123", URL: "https://www.linkedin.com/jobs/view/123/", Title: "Go Engineer", Company: "Acme", PublicSlug: "enrichment-source-handoff", CompanySlug: "acme", Description: "Build Go services.", IsTech: pgtype.Bool{Bool: true, Valid: true}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := q.EnqueueJobEnrichment(ctx, db.EnqueueJobEnrichmentParams{JobID: original.ID, TargetVersion: int32(enrich.Version)}); err != nil {
				t.Fatal(err)
			}
			var oldID int64
			if err := pool.QueryRow(ctx, "SELECT id FROM enrichment_outbox WHERE job_id=$1", original.ID).Scan(&oldID); err != nil {
				t.Fatal(err)
			}
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			qtx := q.WithTx(tx)
			if _, err := qtx.PromoteJobSource(ctx, db.PromoteJobSourceParams{JobID: original.ID, ExpectedSource: "linkedin", ExpectedExternalID: "search:123", ExpectedUrl: "https://www.linkedin.com/jobs/view/123/", Source: "hrsmart", ExternalID: "acme.hrdepartment.com:123", URL: "https://acme.hrdepartment.com/hrsmart/ats/Posting/view/123"}); err != nil {
				t.Fatal(err)
			}
			if _, err := qtx.EnqueueJobEnrichment(ctx, db.EnqueueJobEnrichmentParams{JobID: original.ID, TargetVersion: int32(enrich.Version)}); err != nil {
				t.Fatal(err)
			}
			var freshID int64
			if err := tx.QueryRow(ctx, "SELECT id FROM enrichment_outbox WHERE job_id=$1", original.ID).Scan(&freshID); err != nil {
				t.Fatal(err)
			}
			store := newDBStore(pool, false)
			if !overlap {
				if err := tx.Commit(ctx); err != nil {
					t.Fatal(err)
				}
			}
			completionCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			done := make(chan error, 1)
			go func() {
				done <- store.Complete(completionCtx, enrich.Claimed{OutboxID: oldID, JobID: original.ID, TargetVersion: enrich.Version}, json.RawMessage(`{"summary":"Stale LinkedIn response"}`))
			}()
			if overlap {
				deadline := time.After(5 * time.Second)
				ticker := time.NewTicker(10 * time.Millisecond)
				defer ticker.Stop()
				for {
					var blocked bool
					if err := pool.QueryRow(completionCtx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock' AND $1::bigint = ANY(pg_blocking_pids(pid)))`, int64(tx.Conn().PgConn().PID())).Scan(&blocked); err != nil {
						t.Fatal(err)
					}
					if blocked {
						break
					}
					select {
					case err := <-done:
						t.Fatalf("completion did not wait for ownership transfer: %v", err)
					case <-deadline:
						t.Fatal("completion never waited for ownership transfer")
					case <-ticker.C:
					}
				}
				if err := tx.Commit(ctx); err != nil {
					t.Fatal(err)
				}
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			current, err := q.GetJob(ctx, original.ID)
			if err != nil || current.EnrichedAt.Valid || string(current.Enrichment) != "{}" {
				t.Fatalf("stale completion restored old enrichment: %s, %v", current.Enrichment, err)
			}
			if freshID == oldID {
				t.Fatal("ownership transfer reused its old enrichment lease")
			}
			if err := store.Complete(ctx, enrich.Claimed{OutboxID: freshID, JobID: original.ID, TargetVersion: enrich.Version}, json.RawMessage(`{"summary":"Current native ATS response"}`)); err != nil {
				t.Fatal(err)
			}
			current, err = q.GetJob(ctx, original.ID)
			if err != nil || !current.EnrichedAt.Valid {
				t.Fatalf("fresh native enrichment did not complete: %+v, %v", current, err)
			}
		})
	}
}

// TestReapDeletesIneligibleEntriesUpToItsBound drives the chunk loop through the real query: it
// stops at maxRows, and a later run takes the rest.
func TestReapDeletesIneligibleEntriesUpToItsBound(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	q := db.New(pool)
	for i, slug := range []string{"reap-a", "reap-b", "reap-c", "reap-live"} {
		j, err := q.UpsertJob(ctx, db.UpsertJobParams{Source: "test", ExternalID: slug, URL: "https://example.com/" + slug, Title: "Go Engineer", Company: "Acme", PublicSlug: slug, CompanySlug: "acme", Description: "Build Go services.", IsTech: pgtype.Bool{Bool: true, Valid: true}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := q.EnqueueJobEnrichment(ctx, db.EnqueueJobEnrichmentParams{JobID: j.ID, TargetVersion: int32(enrich.Version)}); err != nil {
			t.Fatal(err)
		}
		if i < 3 {
			if _, err := pool.Exec(ctx, "UPDATE jobs SET closed_at = now() WHERE id = $1", j.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	store := newDBStore(pool, false)
	if n, err := store.Reap(ctx, 2); err != nil || n != 2 {
		t.Fatalf("first reap = %d, %v; want 2", n, err)
	}
	if n, err := store.Reap(ctx, 10); err != nil || n != 1 {
		t.Fatalf("second reap = %d, %v; want the remaining 1", n, err)
	}
	var left int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM enrichment_outbox").Scan(&left); err != nil || left != 1 {
		t.Fatalf("entries left = %d, %v; want the live job's 1", left, err)
	}
}

// A live claim survives the reap: the reap runs beside the drain, so it can reach a row the
// drain has just claimed for a job that became eligible again. Unclaimed and long-stale
// claims of an ineligible job are still reaped.
func TestReapSkipsLiveClaims(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	q := db.New(pool)
	var ids []int64
	// claim is the claim's age in seconds; -1 means unclaimed.
	for i, claim := range []int{-1, 0, 7200} {
		slug := "claim-" + string(rune('a'+i))
		j, err := q.UpsertJob(ctx, db.UpsertJobParams{Source: "test", ExternalID: slug, URL: "https://example.com/" + slug, Title: "Go Engineer", Company: "Acme", PublicSlug: slug, CompanySlug: "acme", Description: "Build.", IsTech: pgtype.Bool{Bool: true, Valid: true}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := q.EnqueueJobEnrichment(ctx, db.EnqueueJobEnrichmentParams{JobID: j.ID, TargetVersion: int32(enrich.Version)}); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, "UPDATE enrichment_outbox SET claimed_at = CASE WHEN $2::int < 0 THEN NULL ELSE now() - make_interval(secs => $2::int) END WHERE job_id=$1", j.ID, claim); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, "UPDATE jobs SET closed_at = now() WHERE id=$1", j.ID); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, j.ID)
	}
	if n, err := newDBStore(pool, false).Reap(ctx, 100); err != nil || n != 2 {
		t.Fatalf("reaped %d, %v; want 2", n, err)
	}
	var left int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM enrichment_outbox WHERE job_id=$1", ids[1]).Scan(&left); err != nil || left != 1 {
		t.Fatalf("live claim reaped: %d, %v", left, err)
	}
}

// Jobs the title dictionary left without a category go first: the model's answer is the only
// category they get. A fresher categorized job waits, and an uncategorized job the model has
// already answered for (enriched_at set, column still empty) gets no priority.
func TestClaimTakesUncategorizedJobsFirst(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	q := db.New(pool)
	ids := map[string]int64{}
	for _, c := range []struct {
		slug, category string
		ageHours       int
		enriched       bool
	}{
		{"cat-fresh", "backend", 1, false},
		{"uncat-old", "", 48, false},
		{"uncat-done", "", 2, true},
	} {
		j, err := q.UpsertJob(ctx, db.UpsertJobParams{Source: "test", ExternalID: c.slug, URL: "https://example.com/" + c.slug, Title: "Engineer", Company: "Acme", PublicSlug: c.slug, CompanySlug: "acme", Description: "Build things.", IsTech: pgtype.Bool{Bool: true, Valid: true}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `UPDATE jobs SET category = $2, posted_at = now() - make_interval(hours => $3),
			enriched_at = CASE WHEN $4 THEN now() END WHERE id = $1`, j.ID, c.category, c.ageHours, c.enriched); err != nil {
			t.Fatal(err)
		}
		if _, err := q.EnqueueJobEnrichment(ctx, db.EnqueueJobEnrichmentParams{JobID: j.ID, TargetVersion: int32(enrich.Version)}); err != nil {
			t.Fatal(err)
		}
		ids[c.slug] = j.ID
	}

	store := newDBStore(pool, false)
	got, err := store.Claim(ctx, 1, 300)
	if err != nil || len(got) != 1 || got[0].JobID != ids["uncat-old"] {
		t.Fatalf("first claim = %+v, %v; want only uncat-old", got, err)
	}
	// Batch size 1 each: UPDATE ... RETURNING does not promise the inner ORDER BY's row order.
	for _, want := range []string{"cat-fresh", "uncat-done"} {
		got, err = store.Claim(ctx, 1, 300)
		if err != nil || len(got) != 1 || got[0].JobID != ids[want] {
			t.Fatalf("claim = %+v, %v; want only %s", got, err, want)
		}
	}
}

// The enqueue's top pass reads only what was written since the last run, and the catalogue
// pass resumes where it stopped instead of restarting from the newest id every run.
func TestEnqueueResumesFromItsCursors(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	q := db.New(pool)
	insert := func(slug string) int64 {
		j, err := q.UpsertJob(ctx, db.UpsertJobParams{Source: "test", ExternalID: slug, URL: "https://example.com/" + slug, Title: "Go Engineer", Company: "Acme", PublicSlug: slug, CompanySlug: "acme", Description: "Build Go services.", IsTech: pgtype.Bool{Bool: true, Valid: true}})
		if err != nil {
			t.Fatal(err)
		}
		return j.ID
	}
	queued := func() int {
		var n int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM enrichment_outbox").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	old := insert("enq-old")
	store := newDBStore(pool, false)
	if _, err := store.Enqueue(ctx, enrich.Version); err != nil || queued() != 1 {
		t.Fatalf("first enqueue: queued %d, %v; want the one job", queued(), err)
	}
	top, err := store.cursor(ctx, enqueueTopCursor)
	if err != nil || top != old {
		t.Fatalf("top cursor = %d, %v; want %d", top, err, old)
	}

	// The old entry is drained; a new posting arrives. The top pass queues the new one without
	// the catalogue: the pass cursor wrapped to the top, so the slice re-queues the old one too.
	if _, err := pool.Exec(ctx, "DELETE FROM enrichment_outbox"); err != nil {
		t.Fatal(err)
	}
	fresh := insert("enq-new")
	if _, err := store.Enqueue(ctx, enrich.Version); err != nil {
		t.Fatal(err)
	}
	var ids []int64
	rows, err := pool.Query(ctx, "SELECT job_id FROM enrichment_outbox ORDER BY job_id")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if len(ids) != 2 || ids[0] != old || ids[1] != fresh {
		t.Fatalf("queued %v; want old %d and new %d", ids, old, fresh)
	}
	if top, _ := store.cursor(ctx, enqueueTopCursor); top != fresh {
		t.Errorf("top cursor = %d; want %d", top, fresh)
	}
}
