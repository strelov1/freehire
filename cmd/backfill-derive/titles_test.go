package main

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/strelov1/freehire/internal/job/jobderive"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/worker"
)

// blocksPerJob spreads the fake heap so a handful of jobs spans several pages of titles.
const blocksPerJob = titleBlocks/2 + 1

func (f *fakeStore) CountJobBlocks(context.Context) (int64, error) {
	return int64(len(f.jobs)) * blocksPerJob, nil
}

func (f *fakeStore) ListLiveJobTitlesInBlocks(_ context.Context, arg db.ListLiveJobTitlesInBlocksParams) ([]db.ListLiveJobTitlesInBlocksRow, error) {
	var out []db.ListLiveJobTitlesInBlocksRow
	for i, j := range f.jobs {
		block := int64(i) * blocksPerJob
		live := !j.ClosedAt.Valid || !j.ClosedAt.Time.Before(arg.ClosedSince.Time)
		if block >= arg.FromBlock && block < arg.ToBlock && live {
			out = append(out, db.ListLiveJobTitlesInBlocksRow{ID: j.ID, Title: j.Title, Seniority: j.Seniority, Category: j.Category})
		}
	}
	return out, nil
}

func (f *fakeStore) ListJobsByIDs(_ context.Context, ids []int64) ([]db.Job, error) {
	var out []db.Job
	for _, j := range f.jobs {
		if slices.Contains(ids, j.ID) {
			if f.corrupt[j.ID] {
				return nil, corruptedRow()
			}
			out = append(out, j)
		}
	}
	return out, nil
}

func TestTitlesOnly_RederivesOnlyRowsWhoseTitleMoves(t *testing.T) {
	stale := func(id int64) db.Job { // stored before the rules knew its title
		j := seedDerived(derivableJob(id))
		j.Category, j.Skills = "", nil
		return j
	}
	inStep := seedDerived(derivableJob(2)) // its title is right; its skills are the full pass's business
	inStep.Skills = nil
	closed := stale(3)
	closed.ClosedAt = pgtype.Timestamptz{Time: time.Now().AddDate(0, 0, -30), Valid: true}
	jobs := []db.Job{stale(1), inStep, closed, stale(4), stale(5)}
	window := scanWindow{closedSince: time.Now().AddDate(0, 0, -7), titlesOnly: true}

	store := &fakeStore{jobs: jobs}
	run, err := backfillWindow(t.Context(), store, 2, window, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := visitedIDs(store); !slices.Equal(got, []int64{1, 4, 5}) || run.Scanned != 3 || run.ResumeID != 0 {
		t.Fatalf("wrote %v, run %+v; want rows 1, 4 and 5 and a finished pass", got, run)
	}
	for _, u := range store.updates {
		if u.Category == "" || len(u.Skills) == 0 {
			t.Errorf("row %d: category %q, skills %v; want the full derivation", u.ID, u.Category, u.Skills)
		}
	}

	window.fromID = 4
	resumed := &fakeStore{jobs: jobs}
	if _, err := backfillWindow(t.Context(), resumed, 1, window, 0, nil); err != nil {
		t.Fatal(err)
	}
	if got := visitedIDs(resumed); !slices.Equal(got, []int64{4, 5}) {
		t.Errorf("a pass resumed from 4 wrote %v, want [4 5]", got)
	}
}

func TestTitlesOnly_SkipsACorruptedRow(t *testing.T) {
	store := &fakeStore{jobs: []db.Job{derivableJob(1), derivableJob(2), derivableJob(3)}, corrupt: map[int64]bool{2: true}}
	run, err := backfillWindow(t.Context(), store, 1, scanWindow{titlesOnly: true}, 0, nil)
	if err != nil || run.ResumeID != 0 {
		t.Fatalf("run %+v, %v; want a finished pass", run, err)
	}
	if got := visitedIDs(store); !slices.Equal(got, []int64{1, 3}) {
		t.Errorf("wrote %v, want the readable rows 1 and 3", got)
	}
}

// titleMoves must read a title exactly as the derivation does, or the pass skips stale rows.
func TestTitleMoves_AgreesWithTheDerivation(t *testing.T) {
	for _, title := range []string{"Senior Go Developer", "Account\u00adant", "Head of Sales", "Barista", "x"} {
		d := jobderive.Derive(jobderive.Input{Title: title})
		if titleMoves(title, d.Seniority, d.Category) {
			t.Errorf("%q moves off its own derivation (%q, %q)", title, d.Seniority, d.Category)
		}
		if !titleMoves(title, d.Seniority, "stale") || !titleMoves(title, "stale", d.Category) {
			t.Errorf("%q: a stale level or category went unnoticed", title)
		}
	}
}

// jobs_read hides a vacancy its employer deleted; a page of nothing else must not end the scan.
func TestTitleReader_PassesOverAPageOfDeletedRows(t *testing.T) {
	store := &fakeStore{jobs: []db.Job{derivableJob(3)}}
	r := titleReader{store: store, ids: []int64{1, 2, 3}}
	rows, lastID, _, err := worker.ResilientPage(t.Context(), r, 0, 2)
	if err != nil || len(rows) != 1 || lastID != 3 {
		t.Fatalf("page = %d rows up to %d, %v; want row 3", len(rows), lastID, err)
	}
}

type brokenTitles struct{ fakeStore }

func (*brokenTitles) ListLiveJobTitlesInBlocks(context.Context, db.ListLiveJobTitlesInBlocksParams) ([]db.ListLiveJobTitlesInBlocksRow, error) {
	return nil, errors.New("connection reset")
}

func TestTitlesOnly_AFailedTitleScanIsNotADonePass(t *testing.T) {
	store := &brokenTitles{fakeStore{jobs: []db.Job{derivableJob(1)}}}
	run, err := backfillWindow(t.Context(), store, 1, scanWindow{titlesOnly: true}, 0, nil)
	if err == nil || len(store.updates) != 0 {
		t.Fatalf("run %+v, err %v; want the scan's error and no writes", run, err)
	}
}
