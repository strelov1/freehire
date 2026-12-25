//go:build integration

package main

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/application/viewlog"
)

// chunkFixture seeds six jobs and one rotated log over two days, and returns the jobs with the
// figures the log should leave. Job i has i page visitors and one API visitor on the first day, so
// `uniques` (i+1) and `page_uniques` (i) differ on every row: a write that conflated the two
// columns cannot pass. Jobs 2 and 4 are seen on a second day too, so a job spans two rows and a
// chunk boundary can fall between them. 29 views in all: 27 on the first day, 2 on the second.
type chunkWant struct{ uniques, page, viewCount int32 }

func chunkFixture(t *testing.T, pool *pgxpool.Pool) ([]viewlog.LogFile, []int64, []chunkWant) {
	t.Helper()
	const day1 = "21/Jul/2026:12:00:00 +0000"
	const day2 = "22/Jul/2026:12:00:00 +0000"
	var lines []string
	var ids []int64
	var want []chunkWant
	for i := 1; i <= 6; i++ {
		slug := fmt.Sprintf("job-%d", i)
		ids = append(ids, seedJob(t, pool, slug))
		for v := 0; v < i; v++ {
			lines = append(lines, logLine(fmt.Sprintf("10.0.%d.%d", i, v), "/jobs/"+slug, "human", day1))
		}
		lines = append(lines, logLine(fmt.Sprintf("10.1.%d.1", i), "/api/v1/jobs/"+slug, "curl", day1))
		w := chunkWant{uniques: int32(i + 1), page: int32(i), viewCount: int32(i + 1)}
		if i == 2 || i == 4 {
			lines = append(lines, logLine("10.2.0.1", "/jobs/"+slug, "human", day2))
			w.viewCount++
		}
		want = append(want, w)
	}
	dir := writeLog(t, "access.log.1", lines...)
	files, err := viewlog.RotatedFiles(dir, "access.log")
	if err != nil {
		t.Fatal(err)
	}
	return files, ids, want
}

func checkChunkTotals(t *testing.T, pool *pgxpool.Pool, ids []int64, want []chunkWant) {
	t.Helper()
	for i, id := range ids {
		var uniques, page int32
		if err := pool.QueryRow(context.Background(),
			"SELECT uniques, page_uniques FROM job_daily_views WHERE job_id = $1 AND day = DATE '2026-07-21'",
			id).Scan(&uniques, &page); err != nil {
			t.Fatalf("job %d: read job_daily_views: %v", i+1, err)
		}
		if uniques != want[i].uniques || page != want[i].page {
			t.Errorf("job %d: uniques/page_uniques = %d/%d, want %d/%d",
				i+1, uniques, page, want[i].uniques, want[i].page)
		}
		if v := viewCount(t, pool, id); v != want[i].viewCount {
			t.Errorf("job %d: view_count = %d, want %d", i+1, v, want[i].viewCount)
		}
	}
}

func withChunkRows(t *testing.T, n int) {
	t.Helper()
	prev := applyChunkRows
	applyChunkRows = n
	t.Cleanup(func() { applyChunkRows = prev })
}

// The first chunk boundary falls between the two days of job 2.
func TestProcessAppliesAFileInChunks(t *testing.T) {
	pool := startPostgres(t)
	ctx := context.Background()
	withChunkRows(t, 2)

	files, ids, want := chunkFixture(t, pool)
	nFiles, nViews, err := process(ctx, pool, files, false)
	if err != nil {
		t.Fatalf("process: %v", err)
	}
	if nFiles != 1 || nViews != 29 {
		t.Errorf("got %d files / %d views, want 1 / 29", nFiles, nViews)
	}
	checkChunkTotals(t, pool, ids, want)
}

// A file is applied whole or not at all: the digest reads the day as soon as its rows show.
func TestAFailedRunAppliesNothing(t *testing.T) {
	pool := startPostgres(t)
	ctx := context.Background()
	withChunkRows(t, 3)

	files, ids, want := chunkFixture(t, pool)

	// Job 5 sits in the third chunk: make its daily row unwritable for the first run.
	if _, err := pool.Exec(ctx, fmt.Sprintf(`
		CREATE FUNCTION fail_job_5() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			IF NEW.job_id = %d THEN RAISE EXCEPTION 'injected failure'; END IF;
			RETURN NEW;
		END $$;
		CREATE TRIGGER fail_job_5 BEFORE INSERT ON job_daily_views
			FOR EACH ROW EXECUTE FUNCTION fail_job_5();`, ids[4])); err != nil {
		t.Fatal(err)
	}
	if _, _, err := process(ctx, pool, files, false); err == nil || !strings.Contains(err.Error(), "injected failure") {
		t.Fatalf("first run err = %v, want the injected failure", err)
	}
	var left int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM job_daily_views)
		+ (SELECT count(*) FROM job_view_counts) + (SELECT count(*) FROM processed_view_logs)`).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Errorf("the failed run left %d rows, want none", left)
	}

	if _, err := pool.Exec(ctx, `DROP TRIGGER fail_job_5 ON job_daily_views`); err != nil {
		t.Fatal(err)
	}
	nFiles, nViews, err := process(ctx, pool, files, false)
	if err != nil {
		t.Fatalf("re-run: %v", err)
	}
	if nFiles != 1 || nViews != 29 {
		t.Errorf("re-run: %d files / %d views, want 1 / 29", nFiles, nViews)
	}
	checkChunkTotals(t, pool, ids, want)
}

// The switch from the version that added to jobs.view_count and committed a file in chunks, stopped
// after job 3 of this one: the first run totals what is there, then applies the rest.
func TestFirstRunTakesOverAHalfAppliedFile(t *testing.T) {
	pool := startPostgres(t)
	ctx := context.Background()
	files, ids, want := chunkFixture(t, pool)

	sig, err := signature(files[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`INSERT INTO job_daily_views (day, job_id, uniques, page_uniques) VALUES
			('2026-07-21', $1, 2, 1), ('2026-07-21', $2, 3, 2), ('2026-07-22', $2, 1, 1), ('2026-07-21', $3, 4, 3)`,
		`UPDATE jobs SET view_count = CASE id WHEN $1 THEN 2 WHEN $2 THEN 4 WHEN $3 THEN 4 END WHERE id IN ($1, $2, $3)`,
	} {
		if _, err := pool.Exec(ctx, sql, ids[0], ids[1], ids[2]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO view_log_cursors (signature, filename, job_id, day)
		VALUES ($1, 'access.log.1', $2, '2026-07-21')`, sig, ids[2]); err != nil {
		t.Fatal(err)
	}

	if n, err := fillViewCounts(ctx, pool); err != nil || n != 3 {
		t.Fatalf("fillViewCounts = %d, %v; want 3 jobs", n, err)
	}
	nFiles, nViews, err := process(ctx, pool, files, false)
	if err != nil {
		t.Fatalf("process: %v", err)
	}
	if nFiles != 1 || nViews != 29-10 {
		t.Errorf("got %d files / %d views, want 1 / 19 (jobs 1-3 had 10)", nFiles, nViews)
	}
	checkChunkTotals(t, pool, ids, want)

	// Every later run finds the table filled and must not add the daily rows again.
	if n, err := fillViewCounts(ctx, pool); err != nil || n != 0 {
		t.Fatalf("second fillViewCounts = %d, %v; want 0", n, err)
	}
	checkChunkTotals(t, pool, ids, want)
}
