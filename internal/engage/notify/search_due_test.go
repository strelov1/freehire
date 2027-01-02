package notify

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/search/search"
)

func TestSearchDue(t *testing.T) {
	now := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) pgtype.Timestamptz { return ts(now.Add(-d)) }
	at := func(h int) pgtype.Time {
		return pgtype.Time{Microseconds: int64(h) * int64(time.Hour/time.Microsecond), Valid: true}
	}
	interval := func(sent, searched pgtype.Timestamptz) db.ListActiveSubscriptionsRow {
		return db.ListActiveSubscriptionsRow{DigestFrequency: FrequencyInterval, DigestIntervalHours: 1, LastDigestSentAt: sent, LastSearchedAt: searched}
	}
	daily := func(digestHour int, sent, searched pgtype.Timestamptz) db.ListActiveSubscriptionsRow {
		return db.ListActiveSubscriptionsRow{DigestFrequency: FrequencyDaily, DigestTime: at(digestHour), LastDigestSentAt: sent, LastSearchedAt: searched}
	}
	quiet := interval(ago(2*time.Hour), ago(2*time.Hour))
	quiet.QuietHoursStart, quiet.QuietHoursEnd = at(11), at(13)

	cases := []struct {
		name string
		subs []db.ListActiveSubscriptionsRow
		want bool
	}{
		{"never searched", []db.ListActiveSubscriptionsRow{interval(ago(time.Minute), pgtype.Timestamptz{})}, true},
		{"one of the person's subscriptions never searched",
			[]db.ListActiveSubscriptionsRow{interval(ago(time.Minute), ago(time.Minute)), interval(pgtype.Timestamptz{}, pgtype.Timestamptz{})}, true},
		{"instant searches every pass",
			[]db.ListActiveSubscriptionsRow{{DigestFrequency: FrequencyInstant, LastSearchedAt: ago(time.Minute)}}, true},
		{"interval not elapsed: the message could not go out", []db.ListActiveSubscriptionsRow{interval(ago(30*time.Minute), ago(30*time.Minute))}, false},
		{"interval elapsed, not searched since", []db.ListActiveSubscriptionsRow{interval(ago(65*time.Minute), ago(65*time.Minute))}, true},
		{"interval elapsed, searched since and found nothing", []db.ListActiveSubscriptionsRow{interval(ago(3*time.Hour), ago(10*time.Minute))}, false},
		{"interval elapsed, an interval since the empty search", []db.ListActiveSubscriptionsRow{interval(ago(3*time.Hour), ago(61*time.Minute))}, true},
		{"never sent, searched recently", []db.ListActiveSubscriptionsRow{interval(pgtype.Timestamptz{}, ago(10*time.Minute))}, false},
		{"the newest send across the person decides",
			[]db.ListActiveSubscriptionsRow{interval(ago(5*time.Hour), ago(2*time.Hour)), interval(ago(20*time.Minute), ago(2*time.Hour))}, false},
		{"quiet hours defer the message, so the search", []db.ListActiveSubscriptionsRow{quiet}, false},
		{"daily due", []db.ListActiveSubscriptionsRow{daily(9, ago(27*time.Hour), ago(27*time.Hour))}, true},
		{"daily already sent today", []db.ListActiveSubscriptionsRow{daily(9, ago(2*time.Hour), ago(2*time.Hour))}, false},
		{"daily not yet its hour", []db.ListActiveSubscriptionsRow{daily(15, ago(21*time.Hour), ago(21*time.Hour))}, false},
		{"daily due, searched within the hour", []db.ListActiveSubscriptionsRow{daily(9, ago(27*time.Hour), ago(20*time.Minute))}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := searchDue(now, c.subs); got != c.want {
				t.Errorf("searchDue = %v, want %v", got, c.want)
			}
		})
	}
}

// A webhook is its own person: each webhook subscription is scheduled by its own
// last send, so an older due one is still searched when a sibling of the same
// user was sent recently.
func TestDueSubscriptions_WebhookIsItsOwnPerson(t *testing.T) {
	now := time.Date(2026, 11, 5, 10, 0, 0, 0, time.UTC)
	at := func(h int) pgtype.Time {
		return pgtype.Time{Microseconds: int64(h) * int64(time.Hour/time.Microsecond), Valid: true}
	}
	utc := pgtype.Text{String: "UTC", Valid: true}
	webhook := func(id int64, sent, searched time.Time) db.ListActiveSubscriptionsRow {
		return db.ListActiveSubscriptionsRow{
			ID: id, UserID: 1, Channel: ChannelWebhook,
			DigestFrequency: FrequencyDaily, DigestTime: at(9), Timezone: utc,
			LastDigestSentAt: ts(sent), LastSearchedAt: ts(searched),
		}
	}
	subs := []db.ListActiveSubscriptionsRow{
		webhook(1, now.Add(-time.Hour), now.Add(-time.Hour)),
		webhook(2, now.Add(-48*time.Hour), now.Add(-48*time.Hour)),
	}

	got := dueSubscriptions(now, subs)
	want := map[int64]bool{2: true}
	if !maps.Equal(got, want) {
		t.Errorf("due = %v, want %v", got, want)
	}
}

// A pass stamps what it searched, so the next pass five minutes later — before the
// person's interval has elapsed — does not search the same query again.
func TestMatch_SkipsAQuerySearchedThisInterval(t *testing.T) {
	now := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	store := &fakeStore{active: []db.ListActiveSubscriptionsRow{
		{ID: 1, UserID: 1, Channel: ChannelEmail, Query: "skills=go", StartAt: ts(now.Add(-48 * time.Hour)),
			DigestFrequency: FrequencyInterval, DigestIntervalHours: 1, LastDigestSentAt: ts(now.Add(-time.Minute))},
	}}
	searcher := &fakeSearcher{}
	r := New(store, searcher, &fakeNotifier{}, DefaultConfig())
	r.now = func() time.Time { return now }

	stats, err := r.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stats.Queries != 1 || len(store.searched) != 1 || !store.active[0].LastSearchedAt.Time.Equal(now) {
		t.Fatalf("first pass: queries=%d stamps=%v", stats.Queries, store.searched)
	}

	now = now.Add(5 * time.Minute)
	stats, err = r.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(searcher.calls) != 1 || stats.SkippedQueries != 1 {
		t.Errorf("second pass: search calls=%d skipped=%d, want 1 and 1", len(searcher.calls), stats.SkippedQueries)
	}
}

// A query searched after a gap pages back to its previous search, so an hour that
// matched more than one page loses nothing. It stops there, or at the bound, and records
// nothing its last page holds beyond that point.
func TestMatch_PagesBackToThePreviousSearch(t *testing.T) {
	now := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	type page struct{ offset, limit int }
	cases := []struct {
		name     string
		every    time.Duration // between two of the 12,000 postings
		want     []page
		recorded int
	}{
		// The hour since the last search and the hour of matchLag before it hold 2,401 postings.
		{"previous search", 3 * time.Second, []page{{0, 200}, {200, 1000}, {1200, 1000}, {2200, 1000}}, 2401},
		{"bound", 100 * time.Millisecond, []page{
			{0, 200}, {200, 1000}, {1200, 1000}, {2200, 1000}, {3200, 1000}, {4200, 1000},
			{5200, 1000}, {6200, 1000}, {7200, 1000}, {8200, 1000}, {9200, 800},
		}, maxMatchHits},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{active: []db.ListActiveSubscriptionsRow{
				{ID: 1, UserID: 1, Channel: ChannelEmail, Query: "skills=go", StartAt: ts(now.Add(-48 * time.Hour)),
					DigestFrequency: FrequencyInterval, DigestIntervalHours: 1,
					LastDigestSentAt: ts(now.Add(-time.Hour)), LastSearchedAt: ts(now.Add(-time.Hour))},
			}}
			searcher := &indexSearcher{}
			for i := range 12_000 {
				searcher.hits = append(searcher.hits, hit(int64(i+1), now.Add(-time.Duration(i)*tc.every)))
			}
			r := New(store, searcher, &fakeNotifier{}, DefaultConfig())
			r.now = func() time.Time { return now }

			stats, err := r.Run(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			var got []page
			for _, c := range searcher.calls {
				got = append(got, page{c.Offset, c.Limit})
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("pages read = %v, want %v", got, tc.want)
			}
			if len(store.recorded) != tc.recorded || stats.Matched != tc.recorded || stats.Searches != len(got) {
				t.Errorf("recorded=%d matched=%d searches=%d, want %d hits recorded in %d searches",
					len(store.recorded), stats.Matched, stats.Searches, tc.recorded, len(got))
			}
		})
	}
}

// oneSecondQueries is n due subscriptions with a query each, and an index that answers
// every one with two hits after a second.
func oneSecondQueries(n int) (*fakeStore, *indexSearcher) {
	now := time.Now()
	store := &fakeStore{}
	for i := range n {
		id := int64(i + 1)
		store.active = append(store.active, db.ListActiveSubscriptionsRow{
			ID: id, UserID: id, Channel: ChannelEmail, Query: fmt.Sprintf("q=go%d", id), StartAt: ts(now.Add(-time.Hour))})
	}
	return store, &indexSearcher{hits: []search.JobDocument{hit(1, now), hit(2, now)}, took: time.Second}
}

// Queries are searched side by side; the counts and the stamps still add up.
func TestMatch_SearchesSeveralQueriesAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const queries = 5 * matchWorkers
		store, searcher := oneSecondQueries(queries)
		start := time.Now()

		stats, err := New(store, searcher, &fakeNotifier{}, DefaultConfig()).Run(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if took := time.Since(start); took != 5*time.Second {
			t.Errorf("%d one-second searches took %s, want 5s with %d at once", queries, took, matchWorkers)
		}
		if stats.Searches != queries || stats.Matched != 2*queries || len(store.recorded) != 2*queries {
			t.Errorf("searches=%d matched=%d recorded=%d, want %d, %d and %d",
				stats.Searches, stats.Matched, len(store.recorded), queries, 2*queries, 2*queries)
		}
		if len(store.searched) != 1 || len(store.searched[0].Ids) != queries {
			t.Errorf("stamped = %+v, want all %d subscriptions at once", store.searched, queries)
		}
	})
}

// A stopped pass stamps the searches it finished and starts no more: the next pass runs the rest.
func TestMatch_AStoppedPassStampsWhatItFinished(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store, searcher := oneSecondQueries(5 * matchWorkers)
		ctx, stop := context.WithTimeout(t.Context(), 2500*time.Millisecond)
		defer stop()

		stats, err := New(store, searcher, &fakeNotifier{}, DefaultConfig()).Run(ctx)
		if err != nil || stats.FailedQueries != 0 {
			t.Fatalf("err=%v failed=%d, want a stop and not a failure", err, stats.FailedQueries)
		}
		if len(store.searched) != 1 || len(store.searched[0].Ids) != 2*matchWorkers {
			t.Errorf("stamped = %+v, want the %d subscriptions searched in the first two seconds", store.searched, 2*matchWorkers)
		}
		if len(searcher.calls) != 3*matchWorkers {
			t.Errorf("searches = %d, want %d: none may start after the stop", len(searcher.calls), 3*matchWorkers)
		}
	})
}

// The index leaves out a field it does not know without an error, so a wrong name here
// would read as a posting without a date and record nothing.
func TestMatchAttributesNameTheFieldsMatchingReads(t *testing.T) {
	raw, err := json.Marshal(hitWithSkills(7, time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC), "go"))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	maps.DeleteFunc(fields, func(name string, _ json.RawMessage) bool { return !slices.Contains(matchAttributes, name) })
	raw, err = json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	var got search.JobDocument
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if _, dated := hitCreatedAt(got); got.ID != 7 || !dated || !slices.Equal(got.Skills, []string{"go"}) {
		t.Errorf("a hit with only %v carries id=%d created_at=%v skills=%v", matchAttributes, got.ID, got.CreatedAt, got.Skills)
	}
}

// The index answers a query of several words with postings that lack some of them once it
// runs out of full matches; a digest must not carry those, whichever page they are on.
func TestMatch_AsksForPostingsWithEveryWord(t *testing.T) {
	now := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	store := &fakeStore{active: []db.ListActiveSubscriptionsRow{
		{ID: 1, UserID: 1, Query: "q=account+manager", StartAt: ts(now.Add(-48 * time.Hour)), LastSearchedAt: ts(now.Add(-24 * time.Hour))},
	}}
	searcher := &indexSearcher{hits: []search.JobDocument{hit(1, now), hit(2, now), hit(3, now)}}
	cfg := DefaultConfig()
	cfg.MatchLimit = 2
	r := New(store, searcher, &fakeNotifier{}, cfg)
	r.now = func() time.Time { return now }

	if _, err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(searcher.calls) != 2 {
		t.Fatalf("search calls=%d, want two pages", len(searcher.calls))
	}
	for i, call := range searcher.calls {
		if !call.AllWords {
			t.Errorf("page %d was asked for without AllWords", i+1)
		}
	}
}

// A never-searched group reads one page, as every search did before paging.
func TestMatch_FirstSearchReadsOnePage(t *testing.T) {
	now := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	store := &fakeStore{active: []db.ListActiveSubscriptionsRow{
		{ID: 1, UserID: 1, Channel: ChannelEmail, Query: "skills=go", StartAt: ts(now.Add(-48 * time.Hour)), DigestFrequency: FrequencyInterval, DigestIntervalHours: 1},
	}}
	searcher := &fakeSearcher{results: []search.SearchResult{
		{Hits: []search.JobDocument{hit(1, now), hit(2, now)}},
		{Hits: []search.JobDocument{hit(3, now), hit(4, now)}},
	}}
	cfg := DefaultConfig()
	cfg.MatchLimit = 2
	r := New(store, searcher, &fakeNotifier{}, cfg)
	r.now = func() time.Time { return now }

	if _, err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(searcher.calls) != 1 {
		t.Errorf("search calls=%d, want 1", len(searcher.calls))
	}
}

// A dictionary fix can give a posting a new level weeks after it appeared, and it then matches
// alerts it never matched before. A running alert does not take it for news; one that was never
// searched, or was away longer, still reads back to its own cutoff.
func TestMatch_RunningAlertSkipsPostingsLongOlderThanItsLastSearch(t *testing.T) {
	now := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	sub := func(id int64, searched pgtype.Timestamptz) db.ListActiveSubscriptionsRow {
		return db.ListActiveSubscriptionsRow{ID: id, UserID: id, Channel: ChannelEmail, Query: "seniority=director",
			StartAt: ts(now.Add(-90 * day)), DigestFrequency: FrequencyInstant, LastSearchedAt: searched}
	}
	store := &fakeStore{active: []db.ListActiveSubscriptionsRow{
		sub(1, ts(now.Add(-time.Hour))),
		sub(2, pgtype.Timestamptz{}),
		sub(3, ts(now.Add(-10*day))),
	}}
	searcher := &indexSearcher{hits: []search.JobDocument{hit(1, now), hit(2, now.Add(-6*day)), hit(3, now.Add(-8*day))}}
	r := New(store, searcher, &fakeNotifier{}, DefaultConfig())
	r.now = func() time.Time { return now }

	if _, err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := map[int64][]int64{}
	for _, m := range store.recorded {
		got[m.sub] = append(got[m.sub], m.job)
	}
	want := map[int64][]int64{1: {1, 2}, 2: {1, 2, 3}, 3: {1, 2, 3}}
	if !maps.EqualFunc(got, want, slices.Equal) {
		t.Errorf("recorded = %v, want %v", got, want)
	}
}

// A saved query the search cannot parse fails every pass and never delivers, so
// the pass pauses its subscriptions and does not search it; the rest run as usual.
func TestMatch_PausesASubscriptionWhoseQueryCannotRun(t *testing.T) {
	now := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	broken := "q=go+OR+rust+OR+java+OR+python+OR+ruby+OR+php"
	store := &fakeStore{active: []db.ListActiveSubscriptionsRow{
		{ID: 1, UserID: 1, Channel: ChannelEmail, Query: broken, StartAt: ts(now)},
		{ID: 2, UserID: 2, Channel: ChannelTelegram, Query: broken, StartAt: ts(now)},
		{ID: 3, UserID: 3, Channel: ChannelEmail, Query: "skills=go", StartAt: ts(now)},
	}}
	searcher := &fakeSearcher{}
	r := New(store, searcher, &fakeNotifier{}, DefaultConfig())
	r.now = func() time.Time { return now }

	stats, err := r.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(store.paused) != 2 || stats.Paused != 2 {
		t.Errorf("paused=%v stats.Paused=%d, want subscriptions 1 and 2", store.paused, stats.Paused)
	}
	if len(searcher.calls) != 1 || stats.FailedQueries != 0 {
		t.Errorf("search calls=%d failed=%d, want only the runnable query searched", len(searcher.calls), stats.FailedQueries)
	}
}

func TestMatchPausesLegacyInvalidVisaFiltersInsteadOfWideningThem(t *testing.T) {
	now := time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC)
	store := &fakeStore{active: []db.ListActiveSubscriptionsRow{
		{ID: 1, UserID: 1, Channel: ChannelEmail, Query: "work_mode=remote&visa_sponsorship=1", StartAt: ts(now)},
		{ID: 2, UserID: 2, Channel: ChannelTelegram, Query: "work_mode=remote&visa_sponsorship=yes", StartAt: ts(now)},
		{ID: 3, UserID: 3, Channel: ChannelEmail, Query: "work_mode=remote&visa_sponsorship=false", StartAt: ts(now)},
		{ID: 4, UserID: 4, Channel: ChannelEmail, Query: "work_mode=remote&visa_sponsorship=%20TRUE", StartAt: ts(now)},
		{ID: 5, UserID: 5, Channel: ChannelEmail, Query: "work_mode=remote&visa_sponsorship=", StartAt: ts(now)},
	}}
	searcher := &fakeSearcher{}
	r := New(store, searcher, &fakeNotifier{}, DefaultConfig())
	r.now = func() time.Time { return now }
	stats, err := r.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(store.paused) != 2 || stats.Paused != 2 {
		t.Fatalf("paused=%v stats.Paused=%d, want legacy subscriptions 1 and 2 paused", store.paused, stats.Paused)
	}
	for _, id := range store.paused {
		if id != 1 && id != 2 {
			t.Errorf("paused valid visa subscription %d", id)
		}
	}
	if len(searcher.calls) != 3 || stats.FailedQueries != 0 {
		t.Errorf("search calls=%d failed=%d, want only valid or absent boolean queries searched", len(searcher.calls), stats.FailedQueries)
	}
}

// A query whose search failed must keep its previous last_searched_at: the next
// successful pass pages back to it, so nothing found during the outage is lost.
func TestMatch_FailedQueryIsNotStampedSearched(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	last := base.Add(-2 * time.Hour)
	store := &fakeStore{active: []db.ListActiveSubscriptionsRow{{ID: 1, Query: "q=go", StartAt: ts(base), LastSearchedAt: ts(last)}}}
	r := New(store, &fakeSearcher{err: errors.New("meilisearch: connection refused")}, &fakeNotifier{}, DefaultConfig())
	r.now = func() time.Time { return base }
	stats, err := r.Run(context.Background())
	if err != nil || stats.FailedQueries != 1 {
		t.Fatalf("stats = %+v, %v", stats, err)
	}
	if len(store.searched) != 0 {
		t.Fatalf("a failed query was stamped searched: %+v", store.searched)
	}
}

type pauseFails struct{ *fakeStore }

func (p pauseFails) DeactivateSubscriptions(context.Context, db.DeactivateSubscriptionsParams) (int64, error) {
	return 0, errors.New("db down")
}

// When the pause write fails, the unrunnable query is still left out of this pass:
// searching it would record matches from a silently widened filter.
func TestMatch_AFailedPauseStillSkipsTheSearch(t *testing.T) {
	now := time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC)
	inner := &fakeStore{active: []db.ListActiveSubscriptionsRow{{ID: 1, UserID: 1, Channel: ChannelEmail, Query: "work_mode=remote&visa_sponsorship=1", StartAt: ts(now)}}}
	s := &fakeSearcher{}
	r := New(pauseFails{inner}, s, &fakeNotifier{}, DefaultConfig())
	r.now = func() time.Time { return now }
	stats, err := r.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stats.Queries != 0 || len(s.calls) != 0 {
		t.Fatalf("the unrunnable query was searched: queries=%d calls=%d params=%+v", stats.Queries, len(s.calls), s.calls)
	}
}
