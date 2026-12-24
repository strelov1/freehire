package notify

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/strelov1/freehire/internal/platform/db"
)

// dueStore is n people owed one email digest each: subscription i is person i's.
func dueStore(n int) *fakeStore {
	store := &fakeStore{
		delivery:   map[int64]db.GetSubscriptionForDeliveryRow{},
		digestJobs: map[int64]db.GetJobsForDigestRow{},
	}
	for id := int64(1); id <= int64(n); id++ {
		store.claimed = append(store.claimed, db.ClaimSubscriptionMatchesRow{SubscriptionID: id, JobID: 100 + id, UserID: id, Channel: ChannelEmail})
		store.delivery[id] = db.GetSubscriptionForDeliveryRow{ID: id, UserID: id, Channel: ChannelEmail, AccountEmail: "a@example.test"}
		store.digestJobs[100+id] = db.GetJobsForDigestRow{ID: 100 + id}
	}
	return store
}

// mixedStore is dueStore(n) at ten in the morning, when everybody but the first few is owed the
// daily digest of nine o'clock. Those get an alert more often.
func mixedStore(n, frequent int) *fakeStore {
	store := dueStore(n)
	for id, info := range store.delivery {
		info.DigestFrequency = FrequencyInterval
		if id > int64(frequent) {
			info.DigestFrequency, info.DigestTime = FrequencyDaily, pgTime(9, 0)
		}
		store.delivery[id] = info
	}
	return store
}

func tenInTheMorning() time.Time { return time.Date(2026, 8, 14, 10, 0, 0, 0, time.UTC) }

// claimsOf sizes a pass so one claim leases n subscriptions.
func claimsOf(n int) Config {
	cfg := DefaultConfig()
	cfg.SnapshotCap, cfg.ClaimBatch = 2, int32(2*n) //nolint:gosec // a handful
	return cfg
}

// notifierFunc answers a send by the message, so a test can fail some people and not others.
type notifierFunc func(channel string, m Message) error

func (f notifierFunc) Send(_ context.Context, channel, _ string, m Message) error {
	return f(channel, m)
}

// A pass used to lease one batch and stop, so it mailed about 400 people however many were due,
// and some waited over two days (prod, 2026-12-23).
func TestDeliver_ServesEveryDuePersonInOnePass(t *testing.T) {
	store := dueStore(5)
	stats, err := New(store, &fakeSearcher{}, &fakeNotifier{}, claimsOf(2)).Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stats.Delivered != 5 || len(store.notified) != 5 {
		t.Errorf("delivered=%d notified=%d, want all 5", stats.Delivered, len(store.notified))
	}
	for _, p := range store.claimParams {
		if n := len(p.SubscriptionIds); n > 2 || p.BatchSize < p.PerSubscription*int32(n) { //nolint:gosec // a handful
			t.Errorf("claim of %d subscriptions with a batch of %d, want at most 2 and room for all their matches", n, p.BatchSize)
		}
	}
}

// Two claims never share a person: the second half would be a second mail, or for a daily
// digest nothing until tomorrow.
func TestDeliver_NeverSplitsAPersonBetweenClaims(t *testing.T) {
	store := bundleStore()
	store.claimed = store.claimed[:5] // user 42's three email alerts, user 43's one
	notifier := &fakeNotifier{}
	if _, err := New(store, &fakeSearcher{}, notifier, claimsOf(2)).Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	sortMessages(notifier.messages)
	if len(notifier.messages) != 2 || !slices.Equal(digestNames(notifier.messages[0]), []string{"Go", "Rust", "My profile"}) {
		t.Errorf("messages = %+v, want user 42's three digests in one and user 43's in another", notifier.messages)
	}
}

// Anything more frequent than daily goes out before the dailies: a long pass must not make it late.
func TestDeliver_DailiesGoLast(t *testing.T) {
	notifier := &fakeNotifier{}
	r := New(mixedStore(6, 2), &fakeSearcher{}, notifier, claimsOf(1))
	r.now = tenInTheMorning
	if _, err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(notifier.messages) != 6 || notifier.messages[0].UserID > 2 || notifier.messages[1].UserID > 2 {
		t.Errorf("messages = %+v, want all 6 with users 1 and 2 first", notifier.messages)
	}
}

// The frequent alerts all go first, whatever the random order, so dead recipients among them must
// not stop the dailies behind them.
func TestDeliver_DeadFrequentRecipientsDoNotStopTheDailies(t *testing.T) {
	notifier := notifierFunc(func(_ string, m Message) error {
		if m.UserID <= maxFailuresInARow {
			return errors.New("mailbox unavailable")
		}
		return nil
	})
	r := New(mixedStore(maxFailuresInARow+5, maxFailuresInARow), &fakeSearcher{}, notifier, claimsOf(4))
	r.now = tenInTheMorning
	stats, err := r.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stats.Failed != maxFailuresInARow || stats.Delivered != 5 {
		t.Errorf("failed=%d delivered=%d, want %d and all 5 dailies", stats.Failed, stats.Delivered, maxFailuresInARow)
	}
}

// Recipients that always fail must not stand at the head of every pass, where a run of them would
// stop the channel before anybody else is reached.
func TestDeliver_OrderChangesFromPassToPass(t *testing.T) {
	order := func() (ids []int64) {
		notifier := &fakeNotifier{}
		if _, err := New(dueStore(20), &fakeSearcher{}, notifier, DefaultConfig()).Run(context.Background()); err != nil {
			t.Fatal(err)
		}
		for _, m := range notifier.messages {
			ids = append(ids, m.UserID)
		}
		return ids
	}
	if first, second := order(), order(); len(first) != 20 || slices.Equal(first, second) {
		t.Errorf("two passes sent in the order %v and %v, want 20 messages each in different orders", first, second)
	}
}

// A dead transport fails everybody and a pass reaches everybody: trying them all would dead-letter
// the whole queue within MaxAttempts passes.
func TestDeliver_DeadTransportStopsTheChannel(t *testing.T) {
	const people = 3 * maxFailuresInARow
	store := dueStore(people)
	chat := telegramInfo(people, nil)
	chat.UserID = people
	store.delivery[people] = chat
	store.claimed[people-1].Channel = ChannelTelegram
	sends := map[string]int{}
	notifier := notifierFunc(func(channel string, _ Message) error {
		sends[channel]++
		if channel == ChannelEmail {
			return errors.New("connection refused")
		}
		return nil
	})
	stats, err := New(store, &fakeSearcher{}, notifier, claimsOf(4)).Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if sends[ChannelEmail] != maxFailuresInARow || len(store.failures) != maxFailuresInARow {
		t.Errorf("emails tried=%d attempts=%d, want %d of each", sends[ChannelEmail], len(store.failures), maxFailuresInARow)
	}
	if stats.Failed != maxFailuresInARow || stats.Delivered != 1 || stats.SoftSkips != people-1-maxFailuresInARow {
		t.Errorf("failed=%d delivered=%d softSkips=%d, want %d, the Telegram one and the rest", stats.Failed, stats.Delivered, stats.SoftSkips, maxFailuresInARow)
	}
}

// Failures with a success between them are the recipients' own, and nobody else pays for them.
func TestDeliver_BadRecipientsDoNotStopTheChannel(t *testing.T) {
	store := dueStore(4 * maxFailuresInARow)
	sent := 0
	notifier := notifierFunc(func(string, Message) error {
		if sent++; sent%2 == 0 {
			return errors.New("mailbox unavailable")
		}
		return nil
	})
	stats, err := New(store, &fakeSearcher{}, notifier, claimsOf(4)).Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if want := 2 * maxFailuresInARow; stats.Delivered != want || stats.Failed != want {
		t.Errorf("delivered=%d failed=%d, want %d of each", stats.Delivered, stats.Failed, want)
	}
}

// Each webhook is its receiver's own server, so a run of dead ones says nothing about the next.
func TestDeliver_DeadWebhooksDoNotStopTheChannel(t *testing.T) {
	const people = maxFailuresInARow + 5
	store := dueStore(people)
	for id := range store.delivery {
		store.delivery[id] = db.GetSubscriptionForDeliveryRow{
			ID: id, UserID: id, Channel: ChannelWebhook, WebhookEnabled: true,
			WebhookUrl: pgtype.Text{String: "https://hook.test", Valid: true},
		}
		store.claimed[id-1].Channel = ChannelWebhook
	}
	notifier := &fakeNotifier{err: errors.New("502")}
	if _, err := New(store, &fakeSearcher{}, notifier, claimsOf(4)).Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(notifier.messages) != people {
		t.Errorf("webhooks tried = %d, want all %d", len(notifier.messages), people)
	}
}

// A channel this run cannot send on (mail paused, no credentials) is asked once. Leasing and
// releasing its queue every pass would rewrite every pending match for nothing. The frequent
// alerts learn it for the dailies behind them too.
func TestDeliver_ChannelThatIsOffIsAskedOnce(t *testing.T) {
	store := mixedStore(6, 3)
	notifier := &fakeNotifier{err: ErrChannelNotConfigured}
	r := New(store, &fakeSearcher{}, notifier, claimsOf(2))
	r.now = tenInTheMorning
	stats, err := r.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(notifier.messages) != 1 || len(store.claimParams) != 1 || len(store.released) != 2 {
		t.Errorf("sends=%d claims=%d released=%d, want 1/1/2", len(notifier.messages), len(store.claimParams), len(store.released))
	}
	if stats.SoftSkips != 6 || stats.Failed != 0 {
		t.Errorf("softSkips=%d failed=%d, want 6/0", stats.SoftSkips, stats.Failed)
	}
}
