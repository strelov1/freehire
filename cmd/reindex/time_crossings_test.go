package main

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/search/search"
)

type crossingsFake struct {
	cursor   string
	getErr   error
	enqErr   error
	enqueued []db.EnqueueSearchAgeCrossingsParams
	// Once these chunks run out, the next call returns enqErr or an empty chunk.
	ageChunks []db.EnqueueSearchAgeCrossingsRow
	// unseenLast is the cursor each unseen call returns in turn (0 ends the walk).
	unseenLast []int64
	unseenErr  error
	unseen     []db.EnqueueSearchUnseenCrossingsParams
	savedTo    string
}

func (f *crossingsFake) GetMarkerPassCursor(context.Context, string) (string, error) {
	return f.cursor, f.getErr
}

func (f *crossingsFake) SetMarkerPassCursor(_ context.Context, arg db.SetMarkerPassCursorParams) error {
	f.savedTo = arg.AfterCompany
	return nil
}

func (f *crossingsFake) EnqueueSearchAgeCrossings(_ context.Context, arg db.EnqueueSearchAgeCrossingsParams) (db.EnqueueSearchAgeCrossingsRow, error) {
	f.enqueued = append(f.enqueued, arg)
	if len(f.ageChunks) == 0 {
		return db.EnqueueSearchAgeCrossingsRow{}, f.enqErr
	}
	row := f.ageChunks[0]
	f.ageChunks = f.ageChunks[1:]
	return row, nil
}

func (f *crossingsFake) EnqueueSearchUnseenCrossings(_ context.Context, arg db.EnqueueSearchUnseenCrossingsParams) (db.EnqueueSearchUnseenCrossingsRow, error) {
	f.unseen = append(f.unseen, arg)
	if f.unseenErr != nil {
		return db.EnqueueSearchUnseenCrossingsRow{}, f.unseenErr
	}
	var last int64
	if len(f.unseenLast) > 0 {
		last, f.unseenLast = f.unseenLast[0], f.unseenLast[1:]
	}
	return db.EnqueueSearchUnseenCrossingsRow{LastID: last, Enqueued: 2}, nil
}

func TestEnqueueTimeCrossings(t *testing.T) {
	now := time.Date(2026, 11, 5, 20, 0, 0, 0, time.UTC)
	ctx := context.Background()

	t.Run("first run looks back one day and saves now", func(t *testing.T) {
		f := &crossingsFake{getErr: pgx.ErrNoRows}
		if err := enqueueTimeCrossings(ctx, f, now); err != nil {
			t.Fatal(err)
		}
		if got := f.enqueued[0].Since.Time; !got.Equal(now.Add(-24 * time.Hour)) {
			t.Errorf("since = %v", got)
		}
		if f.savedTo != now.Format(time.RFC3339Nano) {
			t.Errorf("cursor saved as %q", f.savedTo)
		}
		if len(f.unseen[0].Sources) == 0 || len(f.unseen[0].Sources) != len(f.unseen[0].UnseenSeconds) {
			t.Errorf("unseen windows not passed pairwise: %d sources, %d windows",
				len(f.unseen[0].Sources), len(f.unseen[0].UnseenSeconds))
		}
	})

	t.Run("next run reaches back an overlap into the last one's window", func(t *testing.T) {
		last := now.Add(-8 * time.Hour)
		f := &crossingsFake{cursor: last.Format(time.RFC3339Nano)}
		if err := enqueueTimeCrossings(ctx, f, now); err != nil {
			t.Fatal(err)
		}
		if got, want := f.enqueued[0].Since.Time, last.Add(-timeCrossingsOverlap); !got.Equal(want) {
			t.Errorf("since = %v, want %v", got, want)
		}
	})

	t.Run("a failed enqueue keeps the cursor", func(t *testing.T) {
		f := &crossingsFake{cursor: now.Add(-time.Hour).Format(time.RFC3339Nano), enqErr: errors.New("boom")}
		if err := enqueueTimeCrossings(ctx, f, now); err == nil {
			t.Fatal("want error")
		}
		if f.savedTo != "" {
			t.Errorf("cursor moved to %q after a failure", f.savedTo)
		}
	})

	t.Run("a failed age chunk retries the whole window past an already queued chunk", func(t *testing.T) {
		last := now.Add(-8 * time.Hour)
		failed := errors.New("second chunk failed")
		f := &crossingsFake{
			cursor:    last.Format(time.RFC3339Nano),
			ageChunks: []db.EnqueueSearchAgeCrossingsRow{{LastID: 1500, Enqueued: 1}},
			enqErr:    failed,
		}
		if err := enqueueTimeCrossings(ctx, f, now); !errors.Is(err, failed) {
			t.Fatalf("got %v, want the age chunk failure", err)
		}
		if f.savedTo != "" || len(f.unseen) != 0 {
			t.Fatalf("after failure: cursor = %q, unseen calls = %d", f.savedTo, len(f.unseen))
		}

		f.enqErr = nil
		f.ageChunks = []db.EnqueueSearchAgeCrossingsRow{{LastID: 1500}, {LastID: 78000, Enqueued: 1}}
		if err := enqueueTimeCrossings(ctx, f, now); err != nil {
			t.Fatal(err)
		}
		var after []int64
		for _, a := range f.enqueued {
			after = append(after, a.AfterID)
			if a.ChunkSize != ageCrossingsChunk || a.OldDays != 90 || a.StaleDays != 15 ||
				!a.Since.Time.Equal(last.Add(-timeCrossingsOverlap)) || !a.Until.Time.Equal(now) {
				t.Errorf("unexpected age chunk: %+v", a)
			}
		}
		if want := []int64{0, 1500, 0, 1500, 78000}; !reflect.DeepEqual(after, want) {
			t.Errorf("chunks started after %v, want %v", after, want)
		}
		if f.savedTo != now.Format(time.RFC3339Nano) || len(f.unseen) != 1 || f.unseen[0].AfterID != 0 {
			t.Errorf("after retry: cursor = %q, unseen calls = %d", f.savedTo, len(f.unseen))
		}
	})

	t.Run("the unseen half walks job_activity chunk by chunk to the end", func(t *testing.T) {
		f := &crossingsFake{getErr: pgx.ErrNoRows, unseenLast: []int64{40, 95, 0}}
		if err := enqueueTimeCrossings(ctx, f, now); err != nil {
			t.Fatal(err)
		}
		var after []int64
		for _, u := range f.unseen {
			after = append(after, u.AfterID)
			if !u.Since.Time.Equal(f.enqueued[0].Since.Time) || !u.Until.Time.Equal(now) {
				t.Errorf("unseen chunk window (%v, %v] differs from the age pass", u.Since.Time, u.Until.Time)
			}
		}
		if len(after) != 3 || after[0] != 0 || after[1] != 40 || after[2] != 95 {
			t.Errorf("chunks started after %v, want [0 40 95]", after)
		}
		if f.savedTo == "" {
			t.Error("cursor not saved after a complete walk")
		}
	})

	t.Run("a failed unseen chunk keeps the cursor", func(t *testing.T) {
		f := &crossingsFake{cursor: now.Add(-time.Hour).Format(time.RFC3339Nano), unseenErr: errors.New("boom")}
		if err := enqueueTimeCrossings(ctx, f, now); err == nil {
			t.Fatal("want error")
		}
		if f.savedTo != "" {
			t.Errorf("cursor moved to %q after a failure", f.savedTo)
		}
	})

	t.Run("an unreadable cursor fails rather than guessing", func(t *testing.T) {
		f := &crossingsFake{cursor: "not-a-time"}
		if err := enqueueTimeCrossings(ctx, f, now); err == nil || len(f.enqueued) != 0 {
			t.Fatal("want an error and no enqueue")
		}
	})
}

type expirerFake struct {
	at  []time.Time
	err error
}

func (f *expirerFake) ExpireFresh(_ context.Context, now time.Time) (int64, error) {
	f.at = append(f.at, now)
	return 7, f.err
}

type facetdFake struct {
	writes []search.FacetdWrite
	err    error
}

func (f *facetdFake) Write(_ context.Context, w search.FacetdWrite) error {
	f.writes = append(f.writes, w)
	return f.err
}

// A failure of one engine must not cost the other its edit, and neither may pass for success.
func TestExpireFreshTellsBothEngines(t *testing.T) {
	now := time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC)
	down := errors.New("engine down")
	for name, tc := range map[string]struct {
		meiliErr, facetdErr error
		want                error
	}{
		"both up":     {},
		"meili down":  {meiliErr: down, want: down},
		"facetd down": {facetdErr: down, want: down},
	} {
		t.Run(name, func(t *testing.T) {
			meili, facetd := &expirerFake{err: tc.meiliErr}, &facetdFake{err: tc.facetdErr}
			if err := expireFresh(context.Background(), meili, facetd, now); !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
			if len(meili.at) != 1 || !meili.at[0].Equal(now) {
				t.Errorf("meilisearch asked at %v, want once at %v", meili.at, now)
			}
			if len(facetd.writes) != 1 || !reflect.DeepEqual(facetd.writes[0], search.FreshExpiry(now)) {
				t.Errorf("facetd got %+v, want one %+v", facetd.writes, search.FreshExpiry(now))
			}
		})
	}
}

func TestExpiryWriterConfig(t *testing.T) {
	t.Setenv("FREEHIRE_SEARCHDB", "")
	t.Setenv("FREEHIRE_SEARCHDB_ROLLBACK", "")
	ctx := t.Context()
	noop, err := expiryWriter(ctx, "", "", "")
	if err != nil || noop(ctx) != nil {
		t.Fatal("expiry without a configured search backend must stay optional")
	}
	if _, err := expiryWriter(ctx, "http://localhost:7700", "key", "http://localhost:8095"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FREEHIRE_SEARCHDB", "1")
	if _, err := expiryWriter(ctx, "http://localhost:17802", "", ""); err == nil {
		t.Fatal("missing SearchDB key")
	}
	t.Setenv("FREEHIRE_SEARCHDB_ROLLBACK", "1")
	t.Setenv("MEILI_ROLLBACK_URL", "")
	if _, err := expiryWriter(ctx, "http://localhost:17802", "key", ""); err == nil {
		t.Fatal("missing rollback endpoint")
	}
}
