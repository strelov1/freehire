package jobdedup

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/pgconv"
)

// promotePass names PromoteCopies' row in marker_pass_cursors. Its value is the RFC 3339 instant the
// last run covered up to.
const promotePass = "promote-copies"

const (
	// promotePage is about how many entries of the change feed one statement reads, which bounds how many
	// rows it keeps locked: 1,376 closings had 626 copies to move on 2026-12-25.
	promotePage = 2000
	// promoteOverlap is how far a run reaches back before the cursor. It covers a closing whose
	// transaction committed after the run that read past its time, and a group that run left busy.
	// Reading a closing again costs two index probes: its copies have a new original by then.
	promoteOverlap = time.Hour
	// promoteFirstBand is how far back the first run looks, when there is no cursor yet.
	promoteFirstBand = 7 * 24 * time.Hour
)

// PromoteStore is what PromoteCopies needs of the database.
type PromoteStore interface {
	GetMarkerPassCursor(ctx context.Context, pass string) (string, error)
	SetMarkerPassCursor(ctx context.Context, arg db.SetMarkerPassCursorParams) error
	PromoteCopiesOfClosedJobs(ctx context.Context, arg db.PromoteCopiesOfClosedJobsParams) (db.PromoteCopiesOfClosedJobsRow, error)
}

// PromoteStats is what one run of PromoteCopies did.
type PromoteStats struct {
	Since    time.Time // where the run began to read
	Promoted int64     // copies that became the original of their group
	Moved    int64     // copies whose marker changed, the promoted ones included
	Busy     int64     // copies left as they were: another transaction held one of their group
}

// PromoteCopies gives the open copies of every posting closed since the last run a new original
// (db.PromoteCopiesOfClosedJobs), one page of the change feed at a time up to now. A page with a busy copy
// is read once more at the end: the next run reads only an hour back, which a run that catches up on days
// has left behind. The cursor moves after each page and waits before the first busy one, so whatever cuts
// a run short, a page that fails included, the next run goes on from there.
func PromoteCopies(ctx context.Context, q PromoteStore, now time.Time) (PromoteStats, error) {
	// Postgres keeps microseconds: the end it reports back would stay below a finer now for ever.
	now = now.Truncate(time.Microsecond)
	covered, err := promoteCursor(ctx, q)
	if err != nil {
		return PromoteStats{}, err
	}
	from := now.Add(-promoteFirstBand)
	if !covered.IsZero() {
		from = covered.Add(-promoteOverlap)
	}
	st := PromoteStats{Since: from}
	type busyPage struct {
		page   db.PromoteCopiesOfClosedJobsParams
		copies int64
	}
	var busy []busyPage
	for from.Before(now) {
		page := db.PromoteCopiesOfClosedJobsParams{
			Since: pgconv.Instant(from), Until: pgconv.Instant(now), MaxEntries: promotePage,
		}
		r, err := promoteOnePage(ctx, q, page, &st)
		if err != nil {
			return st, err
		}
		if r.Moved < r.Found {
			busy = append(busy, busyPage{page, r.Found - r.Moved})
		}
		from = r.CoveredTo.Time
		if len(busy) == 0 && from.After(covered) { // inside the overlap it would move the cursor back
			if err := savePromoteCursor(ctx, q, from); err != nil {
				return st, err
			}
		}
	}
	if len(busy) == 0 {
		return st, nil
	}
	for _, b := range busy {
		if _, err := promoteOnePage(ctx, q, b.page, &st); err != nil {
			return st, err
		}
		st.Busy -= b.copies // this read has counted those still busy
	}
	return st, savePromoteCursor(ctx, q, now)
}

func promoteOnePage(ctx context.Context, q PromoteStore, page db.PromoteCopiesOfClosedJobsParams, st *PromoteStats) (db.PromoteCopiesOfClosedJobsRow, error) {
	r, err := q.PromoteCopiesOfClosedJobs(ctx, page)
	if err != nil {
		return r, fmt.Errorf("closings since %s: %w", page.Since.Time.UTC().Format(time.RFC3339), err)
	}
	st.Promoted += r.Promoted
	st.Moved += r.Moved
	st.Busy += r.Found - r.Moved
	return r, nil
}

// promoteCursor reads how far the last run got; zero when none has run.
func promoteCursor(ctx context.Context, q PromoteStore) (time.Time, error) {
	stored, err := q.GetMarkerPassCursor(ctx, promotePass)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("read cursor: %w", err)
	}
	covered, err := time.Parse(time.RFC3339Nano, stored)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse cursor: %w", err)
	}
	return covered, nil
}

func savePromoteCursor(ctx context.Context, q PromoteStore, covered time.Time) error {
	err := q.SetMarkerPassCursor(ctx, db.SetMarkerPassCursorParams{
		Pass: promotePass, AfterCompany: covered.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		return fmt.Errorf("save cursor: %w", err)
	}
	return nil
}
