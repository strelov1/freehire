package jobdedup

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/pgconv"
)

// fakePromoteStore answers like the statement: a page ends at the feed's entry number MaxEntries, or at
// `until` when fewer are left. entryEvery is the time between two entries; failAt makes the nth read
// (from 1) fail, and a read in busyAt finds two copies more than it moves.
type fakePromoteStore struct {
	cursor     string
	saved      []string
	read       []time.Time // where each page began
	entryEvery time.Duration
	failAt     int
	busyAt     map[int]bool
}

func (f *fakePromoteStore) GetMarkerPassCursor(context.Context, string) (string, error) {
	if f.cursor == "" {
		return "", pgx.ErrNoRows
	}
	return f.cursor, nil
}

func (f *fakePromoteStore) SetMarkerPassCursor(_ context.Context, arg db.SetMarkerPassCursorParams) error {
	f.cursor = arg.AfterCompany
	f.saved = append(f.saved, arg.AfterCompany)
	return nil
}

func (f *fakePromoteStore) PromoteCopiesOfClosedJobs(_ context.Context, arg db.PromoteCopiesOfClosedJobsParams) (db.PromoteCopiesOfClosedJobsRow, error) {
	f.read = append(f.read, arg.Since.Time)
	if len(f.read) == f.failAt {
		return db.PromoteCopiesOfClosedJobsRow{}, errors.New("statement timeout")
	}
	if len(f.read) > 100 {
		return db.PromoteCopiesOfClosedJobsRow{}, errors.New("the run does not end")
	}
	end := arg.Since.Time.Add(time.Duration(arg.MaxEntries) * f.entryEvery)
	if end.After(arg.Until.Time) {
		end = arg.Until.Time
	}
	found := int64(3)
	if f.busyAt[len(f.read)] {
		found += 2
	}
	return db.PromoteCopiesOfClosedJobsRow{
		Found: found, Promoted: 1, Moved: 3, CoveredTo: pgconv.Instant(end.Truncate(time.Microsecond)), // as Postgres keeps it
	}, nil
}

// promoteNow carries nanoseconds, as time.Now does.
var promoteNow = time.Date(2026, 12, 25, 18, 5, 0, 123456789, time.UTC)

const promoteNowSaved = "2026-12-25T18:05:00.123456Z"

func TestPromoteCopiesFirstRunReadsTheFirstBandToTheEnd(t *testing.T) {
	f := &fakePromoteStore{entryEvery: 100 * time.Second} // a page is 2.3 days
	st, err := PromoteCopies(context.Background(), f, promoteNow)
	if err != nil {
		t.Fatal(err)
	}
	if want := promoteNow.Truncate(time.Microsecond).Add(-promoteFirstBand); !f.read[0].Equal(want) || !st.Since.Equal(want) {
		t.Errorf("began at %s and reported %s, want %s", f.read[0], st.Since, want)
	}
	if len(f.read) != 4 || st.Promoted != 4 || st.Moved != 12 {
		t.Errorf("%d pages, stats %+v, want 4 pages with 4 promoted and 12 moved", len(f.read), st)
	}
	if f.cursor != promoteNowSaved {
		t.Errorf("cursor = %q, want the end of the run %q", f.cursor, promoteNowSaved)
	}
}

func TestPromoteCopiesReadsBackPastTheCursorWithoutMovingItBack(t *testing.T) {
	covered := promoteNow.Add(-15 * time.Minute).Truncate(time.Microsecond)
	f := &fakePromoteStore{cursor: covered.Format(time.RFC3339Nano), entryEvery: time.Second} // a page is 33 min
	if _, err := PromoteCopies(context.Background(), f, promoteNow); err != nil {
		t.Fatal(err)
	}
	if want := covered.Add(-promoteOverlap); !f.read[0].Equal(want) {
		t.Errorf("began at %s, want an overlap before the cursor, %s", f.read[0], want)
	}
	// The first page ends 27 minutes before the cursor.
	for _, s := range f.saved {
		if at, err := time.Parse(time.RFC3339Nano, s); err != nil || !at.After(covered) {
			t.Errorf("saved cursor %q, want only instants after %s", s, covered)
		}
	}
	if f.cursor != promoteNowSaved {
		t.Errorf("cursor = %q, want %q", f.cursor, promoteNowSaved)
	}
}

// The next run reads an hour back only, so a run that catches up on days has to come back itself to the
// groups it found busy.
func TestPromoteCopiesReadsABusyPageAgainAtTheEnd(t *testing.T) {
	// Four pages; the first two are busy, and the second of them still is when it is read again.
	f := &fakePromoteStore{entryEvery: 100 * time.Second, busyAt: map[int]bool{1: true, 2: true, 6: true}}
	st, err := PromoteCopies(context.Background(), f, promoteNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.read) != 6 || !f.read[4].Equal(f.read[0]) || !f.read[5].Equal(f.read[1]) {
		t.Fatalf("read pages from %v, want four and then the first two again", f.read)
	}
	if st.Moved != 18 || st.Busy != 2 {
		t.Errorf("stats %+v, want 18 moved and the 2 copies still busy at the end", st)
	}
	if f.cursor != promoteNowSaved {
		t.Errorf("cursor = %q, want the end of the run %q", f.cursor, promoteNowSaved)
	}
}

func TestPromoteCopiesStopsAtAFailedPage(t *testing.T) {
	covered := promoteNow.Add(-2 * time.Hour).Truncate(time.Microsecond)
	f := &fakePromoteStore{cursor: covered.Format(time.RFC3339Nano), entryEvery: time.Second, failAt: 4}
	st, err := PromoteCopies(context.Background(), f, promoteNow)
	if err == nil {
		t.Fatal("a failed page went unreported")
	}
	if len(f.read) != 4 || st.Moved != 9 {
		t.Errorf("read %d pages and moved %d, want it to stop at the 4th with the work of 3", len(f.read), st.Moved)
	}
	// The next run has to read the failed page again.
	if want := f.read[3].Format(time.RFC3339Nano); f.cursor != want {
		t.Errorf("cursor = %q, want the start of the failed page %q", f.cursor, want)
	}
}

// A run cut short after a busy page has to come back to that page, whether it stopped before or while
// reading it again.
func TestPromoteCopiesCutShortStartsAgainAtItsFirstBusyPage(t *testing.T) {
	covered := promoteNow.Add(-2 * time.Hour).Truncate(time.Microsecond)
	for name, failAt := range map[string]int{"a later page fails": 5, "the busy page fails when read again": 7} {
		t.Run(name, func(t *testing.T) {
			// Six pages; the third, the first to reach past the cursor's place, is busy.
			f := &fakePromoteStore{
				cursor: covered.Format(time.RFC3339Nano), entryEvery: time.Second,
				busyAt: map[int]bool{3: true}, failAt: failAt,
			}
			st, err := PromoteCopies(context.Background(), f, promoteNow)
			if err == nil || len(f.read) != failAt {
				t.Fatalf("err = %v after %d pages, want the failure of page %d", err, len(f.read), failAt)
			}
			if st.Busy != 2 {
				t.Errorf("busy = %d, want the 2 copies left behind", st.Busy)
			}
			if want := f.read[2].Format(time.RFC3339Nano); f.cursor != want {
				t.Errorf("cursor = %q, want the start of the busy page %q", f.cursor, want)
			}
		})
	}
}

func TestPromoteCopiesRefusesAnUnreadableCursor(t *testing.T) {
	f := &fakePromoteStore{cursor: "co-mensch", entryEvery: time.Second}
	if _, err := PromoteCopies(context.Background(), f, promoteNow); err == nil || len(f.read) != 0 {
		t.Errorf("err = %v after %d pages, want a refusal before any", err, len(f.read))
	}
}
