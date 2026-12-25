package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/application/agentview"
	"github.com/strelov1/freehire/internal/application/viewlog"
	"github.com/strelov1/freehire/internal/platform/db"
)

// agentLogRetention is how long a day's agent-view file is kept after the run that
// applied it — the retention nginx's own logs have.
const agentLogRetention = 14 * 24 * time.Hour

// processAgent applies every finished, not-yet-applied day of the agent-view log and
// removes applied files past retention. It shares the nginx pass's content signature and
// applyFile, so a re-run applies nothing twice.
func processAgent(ctx context.Context, pool *pgxpool.Pool, dir string, now time.Time) (nFiles, nViews int, err error) {
	files, err := agentview.ListFiles(dir, now)
	if err != nil {
		return 0, 0, err
	}
	// A failing file is reported and kept; the days are independent, so later ones still apply.
	var errs []error
	for _, f := range files {
		applied, err := applyAgentDay(ctx, pool, f.Path)
		switch {
		case errors.Is(err, errAlreadyApplied):
		case err != nil:
			errs = append(errs, fmt.Errorf("%s: %w", filepath.Base(f.Path), err))
			continue
		default:
			nFiles++
			nViews += applied
		}
		if now.Sub(f.Day) > agentLogRetention {
			if err := os.Remove(f.Path); err != nil {
				log.Printf("rollup-views: remove %s: %v", filepath.Base(f.Path), err)
			}
		}
	}
	return nFiles, nViews, errors.Join(errs...)
}

// applyAgentDay applies one day file unless a run already has.
func applyAgentDay(ctx context.Context, pool *pgxpool.Pool, path string) (int, error) {
	sig, err := signature(viewlog.LogFile{Path: path})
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
	counts, err := aggregateAgentFile(path)
	if err != nil {
		return 0, err
	}
	return applyFile(ctx, pool, sig, filepath.Base(path), buildAgentRows(counts))
}

// aggregateAgentFile reads one day file. A file whose every line is unreadable fails the run
// rather than counting nothing in silence (the trap viewlog/AGENTS.md names for nginx).
func aggregateAgentFile(path string) (map[time.Time]map[int64]int, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	counts, stats, err := agentview.Aggregate(f)
	if err != nil {
		return nil, err
	}
	if stats.Lines > 0 && stats.Bad == stats.Lines {
		return nil, fmt.Errorf("none of %d lines could be read", stats.Lines)
	}
	if stats.Bad > 0 {
		log.Printf("rollup-views: %s: skipped %d unreadable line(s) of %d", filepath.Base(path), stats.Bad, stats.Lines)
	}
	return counts, nil
}

// buildAgentRows flattens counts into rows, in compareRows order.
func buildAgentRows(counts map[time.Time]map[int64]int) []viewRow {
	var rows []viewRow
	for day, perJob := range counts {
		for id, n := range perJob {
			rows = append(rows, viewRow{
				jobID: id,
				day:   pgtype.Date{Time: day, Valid: true},
				agent: int32(n), //nolint:gosec // one day's agents of one posting
			})
		}
	}
	slices.SortFunc(rows, compareRows)
	return rows
}
