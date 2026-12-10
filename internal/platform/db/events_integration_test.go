//go:build integration

package db

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

func eventParams(source, id, title, kind string, rank int16, start time.Time) UpsertEventParams {
	return UpsertEventParams{
		Source: source, ExternalID: id, Slug: source + "-" + id, Kind: kind, Title: title,
		URL: "https://example.com/" + id, StartsAt: pgtype.Timestamptz{Time: start, Valid: true},
		Format: "online", Themes: []string{}, NormTitle: title, SourceRank: rank,
	}
}

func mustUpsertEvent(t *testing.T, q *Queries, p UpsertEventParams) int64 {
	t.Helper()
	row, err := q.UpsertEvent(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	return row.ID
}

// The same event listed by two sources folds onto the better-ranked one; a namesake
// months apart, or of another kind, stays its own event; the list hides the folded copy.
func TestLinkDuplicateEventsFoldsAcrossSources(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	start := time.Now().Add(30 * 24 * time.Hour).Truncate(time.Second)

	devpost := mustUpsertEvent(t, q, eventParams("devpost", "1", "hackmit", "hackathon", 10, start))
	mlh := mustUpsertEvent(t, q, eventParams("mlh", "a", "hackmit", "hackathon", 20, start.Add(24*time.Hour)))
	later := mustUpsertEvent(t, q, eventParams("mlh", "b", "hackmit", "hackathon", 20, start.Add(120*24*time.Hour)))
	conf := mustUpsertEvent(t, q, eventParams("confstech", "x", "hackmit", "conference", 10, start))

	n, err := q.LinkDuplicateEvents(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("linked %d rows, want 1", n)
	}
	var dup pgtype.Int8
	if err := pool.QueryRow(ctx, "SELECT duplicate_of FROM events WHERE id = $1", mlh).Scan(&dup); err != nil {
		t.Fatal(err)
	}
	if !dup.Valid || dup.Int64 != devpost {
		t.Fatalf("mlh copy points at %v, want %d", dup, devpost)
	}
	if n, _ := q.LinkDuplicateEvents(ctx); n != 0 {
		t.Errorf("a second pass rewrote %d rows; it must be a no-op", n)
	}

	rows, err := q.ListEvents(ctx, ListEventsParams{
		Kinds: []string{}, Formats: []string{}, Countries: []string{}, Themes: []string{}, Lim: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	got := map[int64]bool{}
	for _, r := range rows {
		got[r.ID] = true
	}
	if len(rows) != 3 || !got[devpost] || !got[later] || !got[conf] || got[mlh] {
		t.Fatalf("list: %v, want devpost, the later namesake and the conference", got)
	}
}

// An ended event closes by date; a re-sighting of an unseen-closed event reopens it.
func TestEventCloseAndReopen(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()

	past := eventParams("devpost", "old", "old", "hackathon", 10, time.Now().Add(-72*time.Hour))
	mustUpsertEvent(t, q, past)
	if n, err := q.CloseEndedEvents(ctx); err != nil || n != 1 {
		t.Fatalf("closed %d (%v), want the ended event", n, err)
	}

	soon := eventParams("devpost", "soon", "soon", "hackathon", 10, time.Now().Add(72*time.Hour))
	mustUpsertEvent(t, q, soon)
	n, err := q.CloseUnseenEvents(ctx, CloseUnseenEventsParams{
		Source: "devpost", SeenBefore: pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true},
	})
	if err != nil || n != 1 {
		t.Fatalf("closed unseen %d (%v), want 1", n, err)
	}
	row, err := q.UpsertEvent(ctx, soon)
	if err != nil || row.Inserted {
		t.Fatalf("re-sighting: %+v %v", row, err)
	}
	e, err := q.GetEventBySlug(ctx, soon.Slug)
	if err != nil || e.ClosedAt.Valid {
		t.Fatalf("a re-sighted event must reopen: %+v %v", e.ClosedAt, err)
	}
}
