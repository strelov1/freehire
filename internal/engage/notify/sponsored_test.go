package notify

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/strelov1/freehire/internal/engage/sponsored"
	"github.com/strelov1/freehire/internal/job/jobview"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/search/search"
)

type serving map[int64]int64

func (s serving) ListServingSponsoredCampaigns(_ context.Context, a db.ListServingSponsoredCampaignsParams) ([]db.ListServingSponsoredCampaignsRow, error) {
	var rows []db.ListServingSponsoredCampaignsRow
	for _, id := range a.JobIds {
		if c, ok := s[id]; ok {
			rows = append(rows, db.ListServingSponsoredCampaignsRow{JobID: id, CampaignID: c, CpcCents: 10})
		}
	}
	return rows, nil
}

type sink struct {
	rows []db.UpsertSponsoredDailyParams
}

func (s *sink) UpsertSponsoredDaily(_ context.Context, a db.UpsertSponsoredDailyParams) error {
	s.rows = append(s.rows, a)
	return nil
}

var adKey = []byte("k")

func emailStore(query string) *fakeStore {
	return &fakeStore{
		claimed: []db.ClaimSubscriptionMatchesRow{{SubscriptionID: 1, JobID: 10}},
		delivery: map[int64]db.GetSubscriptionForDeliveryRow{
			1: {ID: 1, UserID: 42, Channel: ChannelEmail, SavedSearchName: "Go", SavedSearchQuery: query,
				AccountEmail: "a@example.test"},
		},
		digestJobs:         map[int64]db.GetJobsForDigestRow{10: {ID: 10, Title: "A", PublicSlug: "a"}},
		nextNotificationID: 7,
	}
}

// skilled gives subscriber 42 held and avoided profile skills.
func skilled(s *fakeStore, held, excluded []string) *fakeStore {
	s.heldSkills = map[int64][]string{42: held}
	s.excludedSkills = map[int64][]string{42: excluded}
	return s
}

func adHit(id int64) search.JobDocument {
	return search.JobDocument{ID: id, Job: jobview.Job{Title: "Sponsored role", Company: "Acme", PublicSlug: fmt.Sprintf("s-%d", id)}}
}

func runWithAds(t *testing.T, store *fakeStore, s *fakeSearcher, key []byte, imp *sponsored.Impressions) *fakeNotifier {
	t.Helper()
	n := &fakeNotifier{}
	r := New(store, s, n, DefaultConfig()).WithSponsored(serving{50: 500}, key, imp)
	if _, err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestEmailDigestCarriesOneSponsoredJob(t *testing.T) {
	sk := &sink{}
	imp := sponsored.NewImpressions(sk)
	s := &fakeSearcher{results: []search.SearchResult{{Hits: []search.JobDocument{adHit(50)}}}}
	n := runWithAds(t, emailStore("q=go&remote=remote"), s, adKey, imp)

	if len(n.sent) != 1 || n.sent[0].Sponsored == nil {
		t.Fatalf("digest = %+v", n.sent)
	}
	slot := n.sent[0].Sponsored
	if slot.Job.Title != "Sponsored role" || slot.CampaignID != 500 || !strings.HasPrefix(slot.Path, sponsored.ClickPath) {
		t.Errorf("slot = %+v", slot)
	}
	c, err := sponsored.VerifyToken(adKey, strings.TrimPrefix(slot.Path, sponsored.ClickPath), time.Now())
	if err != nil || c.Placement != sponsored.PlacementEmail || c.JobID != 50 || c.CampaignID != 500 {
		t.Errorf("claims = %+v, %v", c, err)
	}
	p := s.calls[0]
	if p.Query != "go" || p.Limit != 2 || p.Sort[0] != "sponsored_cpc:desc" || !strings.Contains(fmt.Sprint(p.Filter), "sponsored = true") {
		t.Errorf("params = %+v", p)
	}
	_ = imp.Flush(context.Background())
	if len(sk.rows) != 1 || sk.rows[0].CampaignID != 500 || sk.rows[0].Impressions != 1 {
		t.Errorf("impressions = %+v", sk.rows)
	}
}

func TestEmailDigestWithoutSponsored(t *testing.T) {
	hit := &fakeSearcher{results: []search.SearchResult{{Hits: []search.JobDocument{adHit(50)}}}}
	h := adHit(50)
	h.Skills = []string{"php", "java"}
	skillHit := func() *fakeSearcher {
		return &fakeSearcher{results: []search.SearchResult{{Hits: []search.JobDocument{h}}}}
	}
	cases := []struct {
		name  string
		store *fakeStore
		s     *fakeSearcher
		key   []byte
	}{
		{"no key", emailStore("q=go"), hit, nil},
		{"search fails", emailStore("q=go"), &fakeSearcher{err: errors.New("down")}, adKey},
		{"nothing matches", emailStore("q=go"), &fakeSearcher{}, adKey},
		{"unfiltered alert", emailStore(""), hit, adKey},
		{"avoided skill", skilled(emailStore("q=go"), nil, []string{"php"}), skillHit(), adKey},
		{"below the skill match", skilled(emailStore("q=go&min_skill_match=80"), []string{"go"}, nil), skillHit(), adKey},
		{"hit no longer serving", emailStore("q=go"), &fakeSearcher{results: []search.SearchResult{{Hits: []search.JobDocument{adHit(99)}}}}, adKey},
	}
	for _, c := range cases {
		n := runWithAds(t, c.store, c.s, c.key, nil)
		// The mail still goes out, plain.
		if len(n.sent) != 1 || n.sent[0].Sponsored != nil {
			t.Errorf("%s: sent=%+v", c.name, n.sent)
		}
	}
}

func TestOtherChannelsGetNoSponsored(t *testing.T) {
	store := emailStore("q=go")
	d := store.delivery[1]
	d.Channel, d.TelegramChatID = ChannelTelegram, pgtype.Int8{Int64: 5, Valid: true}
	store.delivery[1] = d
	s := &fakeSearcher{results: []search.SearchResult{{Hits: []search.JobDocument{adHit(50)}}}}
	n := runWithAds(t, store, s, adKey, nil)
	if len(n.sent) != 1 || n.sent[0].Sponsored != nil || len(s.calls) != 0 {
		t.Errorf("sent=%+v calls=%d", n.sent, len(s.calls))
	}
}

// A sponsored posting that matches the alert's own query is also one of its cards. The
// email must not show it twice, so the slot takes the next pick, or stays empty.
func TestEmailDigestDoesNotRepeatASponsoredJob(t *testing.T) {
	base := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name string
		hits []search.JobDocument
		want string // the sponsored slot's job slug, empty for no slot
	}{
		{"only pick is a listed card", nil, ""},
		{"next pick fills the slot", []search.JobDocument{adHit(51)}, "s-51"},
	} {
		store := emailStore("q=go&remote=remote")
		// The match stage records job 50 for subscription 1: it is an open posting matching the query.
		store.active = []db.ListActiveSubscriptionsRow{{ID: 1, UserID: 42, Channel: ChannelEmail, Query: "q=go&remote=remote", StartAt: ts(base)}}
		store.claimed = []db.ClaimSubscriptionMatchesRow{{SubscriptionID: 1, JobID: 50}}
		store.digestJobs = map[int64]db.GetJobsForDigestRow{50: {ID: 50, Title: "Sponsored role", Company: "Acme", PublicSlug: "s-50"}}
		// Call 1 is the match stage's search; call 2 is sponsored.Find's (the fake answers per call).
		s := &fakeSearcher{results: []search.SearchResult{
			{Hits: []search.JobDocument{hitWithSkills(50, base.Add(time.Hour), "go")}},
			{Hits: append([]search.JobDocument{adHit(50)}, c.hits...)},
		}}
		r := New(store, s, &fakeNotifier{}, DefaultConfig()).WithSponsored(serving{50: 500, 51: 501}, adKey, nil)
		r.now = func() time.Time { return base.Add(2 * time.Hour) }
		n := &fakeNotifier{}
		r.notifier = n
		if _, err := r.Run(context.Background()); err != nil {
			t.Fatal(err)
		}
		if len(n.sent) != 1 || len(n.sent[0].Jobs) != 1 || n.sent[0].Jobs[0].Slug != "s-50" {
			t.Fatalf("%s: sent = %+v", c.name, n.sent)
		}
		var got string
		if slot := n.sent[0].Sponsored; slot != nil {
			got = slot.Job.Slug
		}
		if got != c.want {
			t.Errorf("%s: sponsored slot = %q, want %q", c.name, got, c.want)
		}
		if p := s.calls[1]; p.Limit != 2 {
			t.Errorf("%s: sponsored lookup limit = %d, want 2", c.name, p.Limit)
		}
	}
}

type looseSemanticsSearcher struct {
	hits  []search.JobDocument
	calls []search.SearchParams
}

func (s *looseSemanticsSearcher) Search(_ context.Context, p search.SearchParams) (search.SearchResult, error) {
	s.calls = append(s.calls, p)
	if !p.AllWords || !p.Prefix {
		return search.SearchResult{Hits: s.hits}, nil
	}
	return search.SearchResult{}, nil
}

func TestEmailDigestSponsoredLookupKeepsSavedQuerySemantics(t *testing.T) {
	s := &looseSemanticsSearcher{hits: []search.JobDocument{adHit(50)}}
	n := &fakeNotifier{}
	r := New(emailStore("q=account+manager+berlin&remote=remote&q_prefix=true"), s, n, DefaultConfig()).
		WithSponsored(serving{50: 500}, adKey, nil)
	if _, err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(s.calls) != 1 {
		t.Fatalf("searches = %d, want 1", len(s.calls))
	}
	p := s.calls[0]
	if p.Query != "account manager berlin" || !p.AllWords || !p.Prefix {
		t.Errorf("sponsored search = %+v, want all words and prefix", p)
	}
	if len(n.sent) != 1 || n.sent[0].Sponsored != nil {
		t.Errorf("sent = %+v, want one plain digest", n.sent)
	}
}

// A watchlist alert is scoped to its owner's companies; the sponsored lookup does not
// apply that scope, so it gets no slot at all.
func TestWatchlistAlertGetsNoSponsoredSlot(t *testing.T) {
	s := &fakeSearcher{results: []search.SearchResult{{Hits: []search.JobDocument{adHit(50)}}}}
	n := runWithAds(t, emailStore("watchlist=true&q=go"), s, adKey, nil)
	if len(n.sent) != 1 || n.sent[0].Sponsored != nil {
		t.Fatalf("sent = %+v", n.sent)
	}
}
