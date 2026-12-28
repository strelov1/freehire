//go:build integration

// Integration tests for CloseRelayedPostingsOfClosedTwin: a relay posting (a Telegram post
// whose link is an ATS page) follows its native twin's evidence-based close, and nothing
// else's. The rule closes on evidence the RELAY does not own, so what it must refuse to
// follow matters as much as what it follows.
// Run with: go test -tags=integration ./internal/platform/db/
package db

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// seedTwinJob inserts one open job with the given url, posted now.
func seedTwinJob(t *testing.T, q *Queries, pool *pgxpool.Pool, source, externalID, url string) int64 {
	t.Helper()
	p := ingestParams(externalID, "Engineer")
	p.Source = source
	p.PublicSlug = source + "-" + externalID
	p.URL = url
	job, err := ingestUpsert(context.Background(), q, p)
	if err != nil {
		t.Fatalf("seed %s/%s: %v", source, externalID, err)
	}
	return job.ID
}

// closeTwin closes one job by raw SQL with the given reason, the way any other closer would
// have left it.
func closeTwin(t *testing.T, pool *pgxpool.Pool, id int64, reason string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`UPDATE jobs SET closed_at = now(), closed_reason = $2 WHERE id = $1`, id, reason); err != nil {
		t.Fatalf("close twin %d: %v", id, err)
	}
}

const (
	nativeURL = "https://jobs.ashbyhq.com/acme/62661b07-ac6b-4283-ae38-6c3255c47bd4"
	// carriedURL is what the Telegram post actually links to: the title slug was edited on
	// the board after the post, and tracking rides along, so the two urls differ even after
	// normalize_job_url. Only the posting id survives — which is what the twin is keyed by.
	carriedURL  = "https://jobs.ashbyhq.com/acme/62661b07-ac6b-4283-ae38-6c3255c47bd4/senior-platform-engineer?utm_source=telegram"
	siblingURL  = "https://t.me/jobs/7"
	siblingURL2 = "https://t.me/jobs/8"
)

// specOf spells one relay's close spec the way cmd/liveness's twinIdentity does.
func specOf(relayID int64, source, externalID, url string) string {
	return fmt.Sprintf("%d|%s|%s|%s", relayID, source, externalID, url)
}

// closeTwins is the twin close as cmd/liveness runs it: both statements in one transaction,
// jobs locked first, activity second.
func closeTwins(t *testing.T, pool *pgxpool.Pool, q *Queries, specs []string) int64 {
	t.Helper()
	tx, err := pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	qtx := q.WithTx(tx)
	pairs, err := qtx.LockRelayedPostingsOfClosedTwin(context.Background(), specs)
	if err != nil {
		t.Fatalf("lock: %v", err)
	}
	if len(pairs) == 0 {
		return 0
	}
	var args CloseRelayedPostingsOfClosedTwinParams
	for _, pair := range pairs {
		args.RelayIds = append(args.RelayIds, pair.RelayID)
		args.TwinIds = append(args.TwinIds, pair.TwinID)
	}
	n, err := qtx.CloseRelayedPostingsOfClosedTwin(context.Background(), args)
	if err != nil {
		t.Fatalf("close: %v", err)
	}
	if err := tx.Commit(context.Background()); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestCloseRelayedPostingsOfClosedTwin(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	truncate(t, pool)

	native := seedTwinJob(t, q, pool, "ashby", "acme:62661b07-ac6b-4283-ae38-6c3255c47bd4", nativeURL)
	relay := seedTwinJob(t, q, pool, "telegram", "chan/1/0", carriedURL)
	closeTwin(t, pool, native, "unseen")

	// Twins closed by a GUESS or a catalogue decision are not evidence the vacancy is gone.
	// Each gets its own relay so one refusal cannot hide behind another's.
	guessed := seedTwinJob(t, q, pool, "lever", "acme:11111111-1111-1111-1111-111111111111", "https://jobs.lever.co/acme/11111111-1111-1111-1111-111111111111")
	guessedRelay := seedTwinJob(t, q, pool, "telegram", "chan/2/0", "https://jobs.lever.co/acme/11111111-1111-1111-1111-111111111111/")
	closeTwin(t, pool, guessed, "expired")

	// A twin still open proves nothing either way: the relay keeps its own closers.
	seedTwinJob(t, q, pool, "greenhouse", "acme:42", "https://job-boards.greenhouse.io/acme/jobs/42")
	liveRelay := seedTwinJob(t, q, pool, "telegram", "chan/3/0", "https://job-boards.eu.greenhouse.io/acme/jobs/42")

	// A spec naming a twin that was never ingested closes nothing.
	ghostURL := "https://jobs.ashbyhq.com/acme/99999999-9999-4999-8999-999999999999"
	ghostRelay := seedTwinJob(t, q, pool, "telegram", "chan/6/0", ghostURL)

	// Two vacancies from one Telegram post share one url. A relay row is never a twin: one
	// sibling closed by a moderator, or probe_expired, must not close the other as twin_closed.
	sibModerated := seedTwinJob(t, q, pool, "telegram", "chan/7/1", siblingURL)
	sibModeratedOpen := seedTwinJob(t, q, pool, "telegram", "chan/7/2", siblingURL)
	closeTwin(t, pool, sibModerated, "moderated")
	sibExpired := seedTwinJob(t, q, pool, "telegram", "chan/8/1", siblingURL2)
	sibExpiredOpen := seedTwinJob(t, q, pool, "telegram", "chan/8/2", siblingURL2)
	closeTwin(t, pool, sibExpired, "probe_expired")

	// …but a relay whose url was rewritten between the select and the lock (a concurrent
	// re-extraction of the post stored a t.me link for several vacancies) is left alone: the
	// spec names the url the identity was resolved from, and the lock rechecks the row's.
	rewritten := seedTwinJob(t, q, pool, "telegram", "chan/9/0", nativeURL)
	if _, err := pool.Exec(ctx, `UPDATE jobs SET url = 'https://t.me/jobs/9' WHERE id = $1`, rewritten); err != nil {
		t.Fatal(err)
	}

	// A closed relay is never rewritten, whatever its reason was.
	done := seedTwinJob(t, q, pool, "telegram", "chan/5/0", carriedURL)
	closeTwin(t, pool, done, "expired")
	doneClosedAt := "2020-01-01T00:00:00Z" //nolint:goconst // a pinned timestamp for one assertion
	if _, err := pool.Exec(ctx, `UPDATE jobs SET closed_at = $2 WHERE id = $1`, done, doneClosedAt); err != nil {
		t.Fatal(err)
	}

	specs := []string{
		specOf(relay, "ashby", "acme:62661b07-ac6b-4283-ae38-6c3255c47bd4", carriedURL),
		specOf(guessedRelay, "lever", "acme:11111111-1111-1111-1111-111111111111", "https://jobs.lever.co/acme/11111111-1111-1111-1111-111111111111/"),
		specOf(liveRelay, "greenhouse", "acme:42", "https://job-boards.eu.greenhouse.io/acme/jobs/42"),
		specOf(ghostRelay, "ashby", "acme:99999999-9999-4999-8999-999999999999", ghostURL),
		specOf(done, "ashby", "acme:62661b07-ac6b-4283-ae38-6c3255c47bd4", carriedURL),
		// Sibling relays: the spec names the OTHER relay as the "twin", as a url-keyed lookup
		// would have. It must not close: a telegram row is not a native twin.
		specOf(sibModeratedOpen, "telegram", "chan/7/1", siblingURL),
		specOf(sibExpiredOpen, "telegram", "chan/8/1", siblingURL2),
		specOf(rewritten, "ashby", "acme:62661b07-ac6b-4283-ae38-6c3255c47bd4", nativeURL),
	}
	if n := closeTwins(t, pool, q, specs); n != 1 {
		t.Fatalf("closed %d relayed postings, want 1", n)
	}
	if got := closeReason(t, pool, relay); got != "twin_closed" {
		t.Errorf("relay closed_reason = %q, want %q", got, "twin_closed")
	}
	for name, id := range map[string]int64{
		"relay of a twin closed by the age guess": guessedRelay,
		"relay of a twin still open":              liveRelay,
		"relay whose twin was never ingested":     ghostRelay,
		"sibling of a moderated telegram row":     sibModeratedOpen,
		"sibling of a probe_expired telegram row": sibExpiredOpen,
		"relay whose url was rewritten":           rewritten,
	} {
		if isClosed(t, pool, id) {
			t.Errorf("%s must stay open", name)
		}
	}
	// A closed relay's own record is never overwritten.
	if got := closeReason(t, pool, done); got != "expired" {
		t.Errorf("an already-closed relay's reason was rewritten to %q", got)
	}
	var gotAt time.Time
	if err := pool.QueryRow(ctx, `SELECT closed_at FROM jobs WHERE id = $1`, done).Scan(&gotAt); err != nil || !gotAt.Equal(time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("an already-closed relay's closed_at was rewritten: %v (%v)", gotAt, err)
	}
	// Idempotent.
	if n := closeTwins(t, pool, q, specs); n != 0 {
		t.Fatalf("second run closed %d, want 0", n)
	}
	// The rewritten relay was not queued for search removal either.
	var queued int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM search_delete_outbox WHERE job_id = $1`, rewritten).Scan(&queued); err != nil || queued != 0 {
		t.Errorf("a relay left open was queued for search removal: %d (%v)", queued, err)
	}
}

// Any of the evidence closers qualifies a twin; each one is listed once so a reason dropped
// from the statement's list is caught by name rather than by a count that still passes.
func TestCloseRelayedPostingsOfClosedTwinFollowsEveryEvidenceCloser(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	truncate(t, pool)

	var specs []string
	relays := map[string]int64{}
	for _, reason := range []string{"unseen", "feed_removed", "probe_expired", "employer_closed", "moderated", "employer_deleted"} {
		native := seedTwinJob(t, q, pool, "ashby", "acme:"+reason, "https://jobs.ashbyhq.com/acme/"+reason)
		relay := seedTwinJob(t, q, pool, "telegram", "chan/"+reason+"/0", "https://jobs.ashbyhq.com/acme/"+reason)
		closeTwin(t, pool, native, reason)
		specs = append(specs, specOf(relay, "ashby", "acme:"+reason, "https://jobs.ashbyhq.com/acme/"+reason))
		relays[reason] = relay
	}
	if n := closeTwins(t, pool, q, specs); n != 6 {
		t.Fatalf("closed %d relayed postings, want 6 (one per evidence closer)", n)
	}
	for twin, relay := range relays {
		want := "twin_closed"
		if twin == "employer_deleted" {
			want = twin // removed for good, so its relay's page must go as well
		}
		if got := closeReason(t, pool, relay); got != want {
			t.Errorf("relay of a twin closed as %s: closed_reason = %q, want %q", twin, got, want)
		}
	}
}

func TestCloseRelayedPostingsOfClosedTwinWithNoSpecsClosesNothing(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	truncate(t, pool)

	native := seedTwinJob(t, q, pool, "ashby", "acme:1", nativeURL)
	relay := seedTwinJob(t, q, pool, "telegram", "chan/1/0", carriedURL)
	closeTwin(t, pool, native, "unseen")

	// An empty relay list must select nothing rather than everything (ANY() on an empty
	// array is false; an empty unnest has no rows).
	if n := closeTwins(t, pool, q, nil); n != 0 || isClosed(t, pool, relay) {
		t.Errorf("an empty spec list closed %d jobs; it must close nothing", n)
	}
}

// SelectOpenUnsignalledPostings feeds the twin pass: every open, public row of the named
// sources, and nothing else.
func TestSelectOpenUnsignalledPostings(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	ctx := context.Background()
	truncate(t, pool)

	open := seedTwinJob(t, q, pool, "telegram", "chan/1/0", carriedURL)
	closed := seedTwinJob(t, q, pool, "telegram", "chan/2/0", carriedURL)
	closeTwin(t, pool, closed, "unseen")
	private := seedTwinJob(t, q, pool, "telegram", "chan/3/0", carriedURL)
	if _, err := pool.Exec(ctx, `UPDATE jobs SET is_private = true WHERE id = $1`, private); err != nil {
		t.Fatal(err)
	}
	other := seedTwinJob(t, q, pool, "ashby", "acme:1", nativeURL)

	rows, err := q.SelectOpenUnsignalledPostings(ctx, []string{"telegram"})
	if err != nil {
		t.Fatalf("select: %v", err)
	}
	if len(rows) != 1 || rows[0].ID != open || rows[0].URL != carriedURL {
		t.Errorf("select = %+v, want exactly the open public telegram row %d", rows, open)
	}
	if rows, err := q.SelectOpenUnsignalledPostings(ctx, []string{"telegram", "ashby"}); err != nil || len(rows) != 2 || rows[0].ID+rows[1].ID != open+other {
		t.Errorf("select with two sources = %d rows (%v), want 2", len(rows), err)
	}
	if rows, err := q.SelectOpenUnsignalledPostings(ctx, nil); err != nil || len(rows) != 0 {
		t.Errorf("select with no sources = %d rows (%v), want 0", len(rows), err)
	}
}

func TestTwinReopenedAfterRelayLockStaysOpen(t *testing.T) {
	pool := startPostgres(t)
	q := New(pool)
	truncate(t, pool)
	ctx := context.Background()
	native := seedTwinJob(t, q, pool, "ashby", "acme:1", nativeURL)
	relay := seedTwinJob(t, q, pool, "telegram", "chan/1/0", carriedURL)
	closeTwin(t, pool, native, "unseen")

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	qtx := q.WithTx(tx)
	spec := fmt.Sprintf("%d|ashby|acme:1|%s", relay, carriedURL)
	pairs, err := qtx.LockRelayedPostingsOfClosedTwin(ctx, []string{spec})
	if err != nil || len(pairs) != 1 {
		t.Fatalf("locked %v, err %v, want one pair", pairs, err)
	}
	if _, err := pool.Exec(ctx, "UPDATE jobs SET closed_at = NULL, closed_reason = '' WHERE id = $1", native); err != nil {
		t.Fatal(err)
	}
	n, err := qtx.CloseRelayedPostingsOfClosedTwin(ctx, CloseRelayedPostingsOfClosedTwinParams{
		RelayIds: []int64{pairs[0].RelayID},
		TwinIds:  []int64{pairs[0].TwinID},
	})
	if err != nil || n != 0 {
		t.Fatalf("closed %d, err %v, want the relay left open", n, err)
	}
}
