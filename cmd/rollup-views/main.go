// Command rollup-views is the standalone view-count aggregation worker. It counts job
// views off the request path from nginx access logs, so a serving request never writes a
// counter.
//
// Each run looks at the rotated (non-live) access-log files; for every file not yet applied
// (tracked by a signature of its content in processed_view_logs) it counts unique daily visitors
// per job, from the SSR page GET /jobs/<slug> (bot-filtered) and the API read
// GET /api/v1/jobs/<slug> (not), and adds the per-(day, job) uniques to job_daily_views and to
// the job's total in job_view_counts. The day comes from each line's timestamp, so a file
// spanning midnight is bucketed correctly and a day split across two files sums right.
//
// Each file is applied in one transaction with its processed mark (applyFile), so a re-run is
// idempotent and no reader meets a file half applied. Every run checks every file logrotate
// keeps, so a day that a run missed or failed on is made up by the next one. With no log dir
// (local/dev) it is a clean no-op.
// Run-once-and-exit, scheduled daily, non-zero exit on failure.
//
// A second pass reads internal/application/agentview's day files under AGENT_VIEW_LOG_DIR
// (postings served to agents) into job_daily_views.agent_uniques and the same total.
//
// Last, with MEILI_MASTER_KEY set, it writes the new totals straight into the search index
// (pushViewCounts), not through search-drain: they only back the "Most viewed" sort, so only a
// job whose count crossed into a new step (viewStep) is written.
package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"hash"
	"hash/fnv"
	"io"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/application/viewlog"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/worker"
	"github.com/strelov1/freehire/internal/search/search"
)

func main() { worker.Main(run) }

func run() int {
	ctx, cfg, pool, cleanup, err := worker.Bootstrap(context.Background())
	if err != nil {
		log.Printf("database: %v", err)
		return 1
	}
	defer cleanup()

	filled, err := fillViewCounts(ctx, pool)
	if err != nil {
		log.Printf("fill view counts: %v", err)
		return 1
	}
	if filled > 0 {
		log.Printf("rollup-views: filled the view totals of %d job(s) from the daily rows", filled)
	}

	dir := cmp.Or(os.Getenv("VIEW_LOG_DIR"), "/var/log/nginx")
	base := cmp.Or(os.Getenv("VIEW_LOG_BASE"), "access.log")

	// A failed nginx pass still fails the run, but only after the agent pass: it fails the
	// same way on every run, and returning here would hold the agent days back.
	exit := 0
	files, err := viewlog.RotatedFiles(dir, base)
	switch {
	case err != nil:
		log.Printf("list logs in %s: %v", dir, err)
		exit = 1
	case len(files) == 0:
		log.Printf("rollup-views: no rotated logs to process in %s", dir)
	default:
		done := worker.Stage("nginx logs")
		nFiles, nViews, err := process(ctx, pool, files)
		done()
		reportFiles(nFiles, nViews)
		if err != nil {
			log.Printf("process: %v", err)
			exit = 1
		} else {
			log.Printf("rollup-views: processed %d file(s), applied %d view(s)", nFiles, nViews)
		}
	}

	// The agent pass is independent of nginx. Unset means the log is not configured.
	if agentDir := os.Getenv("AGENT_VIEW_LOG_DIR"); agentDir != "" {
		done := worker.Stage("agent logs")
		nFiles, nViews, err := processAgent(ctx, pool, agentDir, time.Now())
		done()
		reportFiles(nFiles, nViews)
		if err != nil {
			log.Printf("agent views: %v", err)
			exit = 1
		} else {
			log.Printf("rollup-views: agent views: processed %d file(s), applied %d view(s)", nFiles, nViews)
		}
	}

	// A mirror outage must not hold back either database pass.
	writers, err := search.NewJobWriters(ctx, cfg.MeiliURL, cfg.MeiliKey)
	if err != nil {
		log.Printf("rollup-views: %v", err)
		return 1
	}
	// Runs even after a failed pass: the files that did commit moved totals too.
	// shortcut: a failed or cut-short push (pushBudget) is not retried; those documents keep their old figure until
	// the job is viewed again or the drain rewrites it. Persist the pending ids if the
	// "Most viewed" sort ever needs to be exact.
	if len(viewDeltas) > 0 && cfg.MeiliKey != "" {
		done := worker.Stage("search view counts")
		n, skipped, err := pushViewCounts(ctx, db.New(pool), writers, viewDeltas, time.Now().Add(pushBudget))
		done()
		if err != nil {
			log.Printf("search view counts: wrote %d, then failed (%d jobs touched): %v", n, len(viewDeltas), err)
			exit = 1
		} else {
			log.Printf("rollup-views: wrote view_count of %d of %d touched job(s) to the search index, %d left past the %v budget", n, len(viewDeltas), skipped, pushBudget)
		}
	}
	return exit
}

// reportFiles reports this pass in files, the unit both figures share: every file read,
// and all of them as changed only if the pass applied any view. Reading logs and applying
// nothing is the case worth seeing.
func reportFiles(nFiles, nViews int) {
	changed := 0
	if nViews > 0 {
		changed = nFiles
	}
	worker.ReportWork(int64(nFiles), int64(changed))
}

// process applies the files no run has applied yet. It returns how many it applied and the total
// views added.
//
// Newest first, as RotatedFiles lists them: social-digest waits for yesterday, not for a gap. The
// files behind it are read only to find them applied, about five minutes for two weeks of logs.
func process(ctx context.Context, pool *pgxpool.Pool, files []viewlog.LogFile) (nFiles, nViews int, err error) {
	// A failing file is reported and left; the days are independent, so the others still apply.
	var errs []error
	for _, f := range files {
		if ctx.Err() != nil { // stopped: do not read the rest for nothing
			return nFiles, nViews, errors.Join(append(errs, ctx.Err())...)
		}
		applied, err := applyNew(ctx, pool, f, func(sig int64) ([]viewRow, error) {
			return readFile(ctx, pool, f, sig)
		})
		switch {
		case errors.Is(err, errAlreadyApplied):
		case err != nil:
			errs = append(errs, fmt.Errorf("%s: %w", filepath.Base(f.Path), err))
		default:
			nFiles++
			nViews += applied
		}
	}
	return nFiles, nViews, errors.Join(errs...)
}

// applyNew applies a file unless a run already has, which it reports as errAlreadyApplied. read
// turns the file into rows, given the signature it was checked under.
func applyNew(ctx context.Context, pool *pgxpool.Pool, f viewlog.LogFile, read func(sig int64) ([]viewRow, error)) (int, error) {
	sig, err := signature(f)
	if err != nil {
		return 0, err
	}
	done, err := db.New(pool).IsViewLogFileProcessed(ctx, sig)
	if err != nil {
		return 0, err
	}
	if done {
		return 0, errAlreadyApplied
	}
	rows, err := read(sig)
	if err != nil {
		return 0, err
	}
	return applyFile(ctx, pool, sig, filepath.Base(f.Path), rows)
}

// signature identifies a file by its decompressed content (FNV-64), so it stays the same across
// logrotate's rename and gzip. Reading a file just for this is far cheaper than aggregating it,
// and most files a run looks at are already applied.
func signature(f viewlog.LogFile) (int64, error) {
	rc, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer func() { _ = rc.Close() }()
	h := fnv.New64a()
	if _, err := io.Copy(h, rc); err != nil {
		return 0, err
	}
	return signed(h), nil
}

// signed is the hash as the bigint column holds it.
func signed(h hash.Hash64) int64 {
	return int64(h.Sum64()) //nolint:gosec // a key, only ever compared
}

// readFile aggregates a rotated file's views into the rows applyFile takes. It hashes the content
// again: a log rotation since the signature was taken puts another day under the same name, and
// that day must not be applied as this one.
func readFile(ctx context.Context, pool *pgxpool.Pool, f viewlog.LogFile, sig int64) ([]viewRow, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	h := fnv.New64a()
	counts, err := viewlog.Aggregate(io.TeeReader(rc, h))
	if err != nil {
		return nil, err
	}
	if signed(h) != sig {
		return nil, errors.New("the logs were rotated during the run")
	}
	ids, err := resolveSlugs(ctx, pool, counts)
	if err != nil {
		return nil, err
	}
	return buildRows(counts, ids)
}

// buildRows flattens a file's counts, in compareRows order. Slugs that resolve to no job are
// dropped.
func buildRows(counts map[string]map[string]viewlog.Counts, ids map[string]int64) ([]viewRow, error) {
	var rows []viewRow
	for day, perSlug := range counts {
		d, err := time.Parse("2006-01-02", day)
		if err != nil {
			return nil, err
		}
		for slug, c := range perSlug {
			id, ok := ids[slug]
			if !ok {
				continue
			}
			rows = append(rows, viewRow{
				jobID: id,
				day:   pgtype.Date{Time: d, Valid: true},
				total: int32(c.Total), //nolint:gosec // one day's visitors of one posting
				page:  int32(c.Page),  //nolint:gosec // no more than Total
			})
		}
	}
	slices.SortFunc(rows, compareRows)
	return rows, nil
}

// resolveBatch is how many slugs one lookup resolves.
const resolveBatch = 50_000

// resolveSlugs maps every slug appearing in counts to its job id.
//
// The plan is the point. An index scan fetches the row behind every slug on its own, one random
// read each: 101 minutes for a day's 4M slugs (2026-12-22). A bitmap scan sorts a batch's pages
// and reads them ahead: 1.8 s against 4.8 s for the same 2,228 slugs on production. Slugs taken
// in order also share the pages of the index.
func resolveSlugs(ctx context.Context, pool *pgxpool.Pool, counts map[string]map[string]viewlog.Counts) (map[string]int64, error) {
	set := make(map[string]struct{})
	for _, perSlug := range counts {
		for slug := range perSlug {
			set[slug] = struct{}{}
		}
	}
	ids := make(map[string]int64, len(set))
	for batch := range slices.Chunk(slices.Sorted(maps.Keys(set)), resolveBatch) {
		rows, err := worker.WithLocal(ctx, pool, "enable_indexscan = off", func(ctx context.Context, q *db.Queries) ([]db.ResolveSlugsToJobIDsRow, error) {
			return q.ResolveSlugsToJobIDs(ctx, batch)
		})
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			ids[r.PublicSlug] = r.ID
		}
	}
	return ids, nil
}
