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

// One source's two listings are never folded together, and a closed row is no canonical:
// when the preferred copy closes, the open copy from the other source is listed again.
func TestLinkDuplicateEventsSkipsSameSourceAndClosed(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	start := time.Now().Add(30 * 24 * time.Hour).Truncate(time.Second)

	mlhA := mustUpsertEvent(t, q, eventParams("mlh", "a", "hack day", "hackathon", 20, start))
	mlhB := mustUpsertEvent(t, q, eventParams("mlh", "b", "hack day", "hackathon", 20, start))
	if n, err := q.LinkDuplicateEvents(ctx); err != nil || n != 0 {
		t.Fatalf("linked %d (%v); same-source listings must stay apart", n, err)
	}

	devpost := mustUpsertEvent(t, q, eventParams("devpost", "1", "hack day", "hackathon", 10, start))
	if n, err := q.LinkDuplicateEvents(ctx); err != nil || n != 2 {
		t.Fatalf("linked %d (%v), want both mlh copies on devpost", n, err)
	}
	if _, err := pool.Exec(ctx, "UPDATE events SET closed_at = now() WHERE id = $1", devpost); err != nil {
		t.Fatal(err)
	}
	if _, err := q.LinkDuplicateEvents(ctx); err != nil {
		t.Fatal(err)
	}
	rows, err := q.ListEvents(ctx, ListEventsParams{
		Kinds: []string{}, Formats: []string{}, Countries: []string{}, Themes: []string{}, Lim: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].ID != mlhA || rows[1].ID != mlhB {
		t.Fatalf("list after the canonical closed: %d rows, want both open mlh listings", len(rows))
	}
}

// Deadline order takes the earlier of two closes still ahead, and puts an event with no
// date ahead at all (one already running) last.
func TestListEventsDeadlineOrder(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	now := time.Now().Truncate(time.Second)
	at := func(d time.Duration) pgtype.Timestamptz { return pgtype.Timestamptz{Time: now.Add(d), Valid: true} }
	const day = 24 * time.Hour

	both := eventParams("a", "both", "both", "conference", 10, now.Add(60*day))
	both.CfpEndsAt, both.RegistrationEndsAt = at(2*day), at(10*day)
	middle := eventParams("a", "middle", "middle", "conference", 10, now.Add(60*day))
	middle.RegistrationEndsAt = at(3 * day)
	running := eventParams("a", "running", "running", "hackathon", 10, now.Add(-day))
	running.EndsAt = at(day)
	ids := []int64{mustUpsertEvent(t, q, running), mustUpsertEvent(t, q, middle), mustUpsertEvent(t, q, both)}

	rows, err := q.ListEvents(ctx, ListEventsParams{
		Kinds: []string{}, Formats: []string{}, Countries: []string{}, Themes: []string{}, Sort: "deadline", Lim: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[0].ID != ids[2] || rows[1].ID != ids[1] || rows[2].ID != ids[0] {
		t.Fatalf("deadline order wrong: got %d rows", len(rows))
	}
}

// A canonical is never itself folded: copies on days 0, 3 and 6 fold the day-3 copy onto
// day 0 and leave day 6 listed, rather than hiding it behind the hidden day-3 copy.
func TestLinkDuplicateEventsNeverChains(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	start := time.Now().Add(30 * 24 * time.Hour).Truncate(time.Second)
	const day = 24 * time.Hour

	devpost := mustUpsertEvent(t, q, eventParams("devpost", "1", "chain", "hackathon", 10, start))
	mustUpsertEvent(t, q, eventParams("mlh", "a", "chain", "hackathon", 20, start.Add(3*day)))
	devfolio := mustUpsertEvent(t, q, eventParams("devfolio", "x", "chain", "hackathon", 30, start.Add(6*day)))
	if n, err := q.LinkDuplicateEvents(ctx); err != nil || n != 1 {
		t.Fatalf("linked %d (%v), want only the mlh copy", n, err)
	}
	rows, err := q.ListEvents(ctx, ListEventsParams{
		Kinds: []string{}, Formats: []string{}, Countries: []string{}, Themes: []string{}, Lim: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].ID != devpost || rows[1].ID != devfolio {
		t.Fatalf("list: %d rows, want devpost and devfolio", len(rows))
	}
}
