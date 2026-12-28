package billing

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const monthlyPriceBody = `{"id":"price_pro_monthly","unit_amount":500,"currency":"usd","recurring":{"interval":"month"}}`

// pricedService is a Service configured to sell one price, talking to a stub that counts how
// often it is asked.
func pricedService(t *testing.T, h http.HandlerFunc) (*Service, *int) {
	t.Helper()
	var calls int
	var mu sync.Mutex
	s := &Service{cfg: Config{
		APIKey:        "sk_test",
		WebhookSecret: testSecret,
		Prices:        []string{"price_pro_monthly"},
		SiteURL:       "https://freehire.me",
	}}
	s.client = testClient(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		mu.Unlock()
		h(w, r)
	})
	return s, &calls
}

func TestPublicPricesCachesASuccess(t *testing.T) {
	s, calls := pricedService(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(monthlyPriceBody))
	})

	for i := range 5 {
		got := s.PublicPrices(context.Background())
		if len(got) != 1 || got[0].AmountCents != 500 || !got[0].Default {
			t.Fatalf("call %d: want the one configured price marked default, got %+v", i, got)
		}
	}
	if *calls != 1 {
		t.Fatalf("the provider must be asked once for five page views, was asked %d times", *calls)
	}
}

// TestPublicPricesBacksOffAfterAFailure is the load rule, and it is why a failure has to
// expire the cache rather than leave it looking stale forever.
//
// The endpoint behind this is public, unauthenticated and unrate-limited, and most of the
// traffic reaching it is crawlers. Without a backoff an unreachable provider turns every one
// of those page views into another call to the provider — arriving exactly when it can least
// take it, and spending the API rate limit the webhook's own reads need.
func TestPublicPricesBacksOffAfterAFailure(t *testing.T) {
	fail := true
	s, calls := pricedService(t, func(w http.ResponseWriter, _ *http.Request) {
		if fail {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(monthlyPriceBody))
	})

	for range 5 {
		if got := s.PublicPrices(context.Background()); len(got) != 0 {
			t.Fatalf("an unreachable provider and nothing cached must yield no prices, got %+v", got)
		}
	}
	if *calls != 1 {
		t.Fatalf("a failed read must be honoured for %s, but the provider was asked %d times", priceRetryAfter, *calls)
	}

	// The backoff expires and the page recovers on its own — it is a pause, not a latch.
	fail = false
	s.prices.until = time.Now().Add(-time.Second)
	if got := s.PublicPrices(context.Background()); len(got) != 1 {
		t.Fatalf("want the price once the provider answers again, got %+v", got)
	}
}

// TestPublicPricesServesTheHeldAnswerWhileRefreshing pins the two properties that keep this
// off the request path: the lock never spans a provider call, and a cache miss sends ONE
// caller to the provider while the rest are answered from what is already held.
//
// The stub blocks until released, so the second caller is genuinely concurrent with an
// in-flight refresh. If claim() queued it instead of answering it, this test deadlocks on
// its own timeout — which is the failure mode in production too, one goroutine per visitor.
func TestPublicPricesServesTheHeldAnswerWhileRefreshing(t *testing.T) {
	release := make(chan struct{})
	entered := make(chan struct{}, 1)
	s, calls := pricedService(t, func(w http.ResponseWriter, _ *http.Request) {
		entered <- struct{}{}
		<-release
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(monthlyPriceBody))
	})

	// Prime the cache with an answer, then expire it so the next read is a miss.
	close(release)
	if got := s.PublicPrices(context.Background()); len(got) != 1 {
		t.Fatalf("priming the cache: want one price, got %+v", got)
	}
	<-entered
	release, s.prices.until = make(chan struct{}), time.Now().Add(-time.Second)

	refreshed := make(chan []PublicPrice, 1)
	go func() { refreshed <- s.PublicPrices(context.Background()) }()
	<-entered // the refresh is now inside the provider call, holding the claim

	done := make(chan []PublicPrice, 1)
	go func() { done <- s.PublicPrices(context.Background()) }()
	select {
	case got := <-done:
		if len(got) != 1 {
			t.Fatalf("a caller arriving during a refresh must get the held answer, got %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a caller arriving during a refresh waited on it — the cache is serialising visitors behind the provider")
	}

	close(release)
	<-refreshed
	if *calls != 2 {
		t.Fatalf("want one call to prime and one to refresh, got %d", *calls)
	}
}

// TestAReplacedPriceIsKeptButNotSold is the price-rise rule: the new price goes first in the
// list, the old one stays so its subscribers keep their plan, and only the new one is sold.
func TestAReplacedPriceIsKeptButNotSold(t *testing.T) {
	amounts := map[string]string{"price_new_month": "900", "price_week": "200", "price_old_month": "500"}
	intervals := map[string]string{"price_new_month": "month", "price_week": "week", "price_old_month": "month"}
	s, _ := pricedService(t, func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"` + id + `","unit_amount":` + amounts[id] + `,"currency":"usd","recurring":{"interval":"` + intervals[id] + `"}}`)) //nolint:gosec // a test fake answering JSON, not a page
	})
	s.cfg.Prices = []string{"price_new_month", "price_week", "price_old_month"}
	ctx := context.Background()

	var ids []string
	for _, p := range s.PublicPrices(ctx) {
		ids = append(ids, p.ID)
	}
	if !slices.Equal(ids, []string{"price_new_month", "price_week"}) {
		t.Fatalf("listed %v, want the new monthly and the weekly price only", ids)
	}
	if !s.sells(ctx, "price_new_month") || !s.sells(ctx, "price_week") {
		t.Fatal("a listed price must be sold")
	}
	if s.sells(ctx, "price_old_month") {
		t.Fatal("the replaced price must not be sold again")
	}
	if !slices.Contains(s.cfg.Prices, "price_old_month") {
		t.Fatal("the replaced price must stay configured so its subscribers stay entitled")
	}

	s.cfg.UltraPrices = []string{"price_unreadable"} // another tier failing must not reopen Pro's old price
	if s.sells(ctx, "price_old_month") {
		t.Fatal("an unreadable Ultra tier let the replaced Pro price be sold")
	}
}

// TestAnArchivedPriceTakesItsIntervalOffSale is how a price stops being sold while its
// subscribers keep it: archived at the provider and left configured. It is neither listed nor
// sold, the older weekly price behind it — still active at the provider for its own
// subscribers — is not sold in its place, and whoever pays the archived price keeps Pro.
// weekRetiredService sells a monthly price beside two weekly ones: the newer archived at the
// provider, the older still active there because its subscribers renew on it. Every price
// costs 300. A price it does not know fails to read; setting the returned flag fails them all.
func weekRetiredService(t *testing.T) (*Service, *atomic.Bool) {
	t.Helper()
	var down atomic.Bool
	active := map[string]string{"price_month": "true", "price_week": "false", "price_old_week": "true"}
	intervals := map[string]string{"price_month": "month", "price_week": "week", "price_old_week": "week"}
	s, _ := pricedService(t, func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		if down.Load() || active[id] == "" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"` + id + `","unit_amount":300,"currency":"usd","active":` + active[id] + `,"recurring":{"interval":"` + intervals[id] + `"}}`)) //nolint:gosec // a test fake answering JSON, not a page
	})
	s.cfg.Prices = []string{"price_month", "price_week", "price_old_week"}
	return s, &down
}

func TestAnArchivedPriceTakesItsIntervalOffSale(t *testing.T) {
	s, _ := weekRetiredService(t)
	ctx := context.Background()

	var ids []string
	for _, p := range s.PublicPrices(ctx) {
		ids = append(ids, p.ID)
	}
	if !slices.Equal(ids, []string{"price_month"}) {
		t.Fatalf("listed %v, want the monthly price only", ids)
	}
	if !s.sells(ctx, "price_month") {
		t.Fatal("a price the provider still sells must stay on sale")
	}
	if s.sells(ctx, "price_week") {
		t.Fatal("an archived price must not be sold")
	}
	if s.sells(ctx, "price_old_week") {
		t.Fatal("the older weekly price must not be sold in the archived one's place")
	}

	end := time.Now().Add(24 * time.Hour).UTC().Truncate(time.Second)
	payer := sub(subscription{Status: "active", CurrentPeriodEnd: end, PriceIDs: []string{"price_week"}})
	if got := proUntilFrom(payer, s.cfg.Prices); !got.Equal(end) {
		t.Fatalf("a subscriber on the archived price must keep Pro until %v, got %v", end, got)
	}
}

// An outage must not undo a retirement. Once the page has been given a list, a price that list
// left off stays off sale while the provider cannot be read; only with nothing held yet does
// the configuration decide.
func TestSellsKeepsARetirementThroughAnOutage(t *testing.T) {
	s, down := weekRetiredService(t)
	ctx := context.Background()

	down.Store(true)
	if !s.sells(ctx, "price_old_week") {
		t.Fatal("with nothing held, a configured price must stay on sale through an outage")
	}

	down.Store(false)
	s.PublicPrices(ctx)
	down.Store(true)
	if s.sells(ctx, "price_old_week") {
		t.Fatal("an outage put back on sale a price the last listing left off")
	}
	if !s.sells(ctx, "price_month") {
		t.Fatal("a listed price must stay on sale through an outage")
	}
}

// A read that found nothing on sale is still an answer: through a later outage it keeps every
// price of that tier off sale, rather than passing for a tier never read.
func TestSellsKeepsAnEmptyTierThroughAnOutage(t *testing.T) {
	s, down := weekRetiredService(t)
	s.cfg.Prices = []string{"price_week", "price_old_week"}
	ctx := context.Background()

	if s.sells(ctx, "price_old_week") {
		t.Fatal("the older weekly price must not be sold in the archived one's place")
	}
	down.Store(true)
	if s.sells(ctx, "price_old_week") {
		t.Fatal("an outage put back on sale a price the last read left off")
	}
}

// overlap sells a monthly and a weekly price through a stub whose first request for one price
// stalls until freed, so a test can run a newer read while an older one waits. Each answer
// reports the weekly price as it was when its request arrived.
type overlap struct {
	s              *Service
	archived, down atomic.Bool
	stalled        chan struct{}
	release        chan struct{}
	releaseOnce    sync.Once
}

func newOverlap(t *testing.T, stallOn string) *overlap {
	t.Helper()
	o := &overlap{stalled: make(chan struct{}), release: make(chan struct{})}
	var stallReads atomic.Int32
	o.s, _ = pricedService(t, func(w http.ResponseWriter, r *http.Request) {
		if o.down.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		id := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		interval, active := "month", "true"
		if id == "price_week" {
			interval = "week"
			if o.archived.Load() {
				active = "false"
			}
		}
		if id == stallOn && stallReads.Add(1) == 1 {
			close(o.stalled)
			<-o.release
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"` + id + `","unit_amount":300,"currency":"usd","active":` + active + `,"recurring":{"interval":"` + interval + `"}}`)) //nolint:gosec // a test fake answering JSON, not a page
	})
	o.s.cfg.Prices = []string{"price_month", "price_week"}
	// A failing assertion must still free the stalled request, or closing the stub waits on it.
	t.Cleanup(o.free)
	return o
}

func (o *overlap) free() { o.releaseOnce.Do(func() { close(o.release) }) }

// Reads overlap. One that saw a price on sale before it was archived, and finishes after a read
// that saw it archived, must neither sell it itself nor put it back on sale for a checkout
// during a later outage.
func TestALateOlderReadCannotUndoARetirement(t *testing.T) {
	o := newOverlap(t, "price_week")
	ctx := context.Background()

	olderSold := make(chan bool, 1)
	go func() { olderSold <- o.s.sells(ctx, "price_week") }()
	<-o.stalled
	o.archived.Store(true)
	if o.s.sells(ctx, "price_week") {
		t.Fatal("an archived price must not be sold")
	}
	o.free()
	if <-olderSold {
		t.Fatal("a checkout whose read finished late sold a price a newer read saw archived")
	}

	o.down.Store(true)
	if o.s.sells(ctx, "price_week") {
		t.Fatal("a read that finished late put an archived price back on sale")
	}
}

// Reads need not see the provider in the order they started: the older one can be the read
// that sees a price archived, and its checkout must not sell it on a newer read's word.
func TestAnOlderReadThatSawARetirementRefusesTheSale(t *testing.T) {
	o := newOverlap(t, "price_month")
	ctx := context.Background()

	olderSold := make(chan bool, 1)
	go func() { olderSold <- o.s.sells(ctx, "price_week") }()
	<-o.stalled
	if !o.s.sells(ctx, "price_week") {
		t.Fatal("the weekly price is on sale until it is archived")
	}
	o.archived.Store(true)
	o.free()
	if <-olderSold {
		t.Fatal("a checkout sold a price its own read saw archived")
	}
}

// The page omits a product whose read failed, and that omission is no retirement: a tier never
// read is still left to the configuration, whatever else the page lists.
func TestSellsTrustsTheConfigurationForATierNeverRead(t *testing.T) {
	s, _ := weekRetiredService(t)
	s.cfg.APIPrices = []string{"price_api"} // unknown to the stub, so it never reads
	ctx := context.Background()

	if got := s.PublicPrices(ctx); len(got) != 1 || got[0].ID != "price_month" {
		t.Fatalf("listed %+v, want the monthly Pro price alone", got)
	}
	if !s.sells(ctx, "price_api") {
		t.Fatal("an API price was refused only because its tier could never be read")
	}
}

// Archiving the first price stops selling it, the default checkout included, while referral
// rewards keep being priced in it: they follow the configuration, not what the page offers.
func TestAnArchivedDefaultIsNotSoldButStillPricesRewards(t *testing.T) {
	s, _ := weekRetiredService(t)
	s.cfg.Prices = []string{"price_week", "price_month"}
	ctx := context.Background()

	// s.q is nil, so a checkout that got past the sale check would panic at the customer lookup.
	if _, _, err := s.CheckoutURL(ctx, 1, "", Discount{}, nil); !errors.Is(err, ErrNoCheckout) {
		t.Fatalf("default checkout of an archived price: want ErrNoCheckout, got %v", err)
	}
	if cents, err := s.CheckoutPriceCents(ctx); err != nil || cents != 300 {
		t.Fatalf("CheckoutPriceCents = %d, %v; want 300, the archived default's amount", cents, err)
	}
	if currency, err := s.checkoutCurrency(ctx); err != nil || currency != "usd" {
		t.Fatalf("checkoutCurrency = %q, %v; want usd, the archived default's currency", currency, err)
	}
}

// A price without a fixed amount (a tiered one) still says what is on sale and in which currency
// credits are paid. Failing the read over it would leave checkout to the configuration, which goes
// on naming the replaced prices, and would hold back referral credits already earned.
func TestAPriceWithoutAFixedAmountIsStillRead(t *testing.T) {
	s, _ := pricedService(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"id":"price_new","unit_amount":null,"currency":"usd","recurring":{"interval":"month"}}`))
	})
	s.cfg.Prices = []string{"price_new", "price_replaced"}
	ctx := context.Background()

	if s.sells(ctx, "price_replaced") {
		t.Fatal("the replaced price went back on sale because the new one has no fixed amount")
	}
	if currency, err := s.checkoutCurrency(ctx); err != nil || currency != "usd" {
		t.Fatalf("checkoutCurrency = %q, %v; want usd", currency, err)
	}
}

// A quarterly price is Stripe's "month" x3; read as "month" it would knock the monthly price
// off the page, since only one price per tier and interval is listed.
func TestPublicPricesListAQuarterBesideTheMonth(t *testing.T) {
	s, _ := pricedService(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/price_pro_quarterly") {
			_, _ = w.Write([]byte(`{"id":"price_pro_quarterly","unit_amount":2200,"currency":"usd","recurring":{"interval":"month","interval_count":3}}`))
			return
		}
		_, _ = w.Write([]byte(monthlyPriceBody))
	})
	s.cfg.Prices = []string{"price_pro_monthly", "price_pro_quarterly"}

	got := s.PublicPrices(context.Background())
	if len(got) != 2 || got[0].Interval != "month" || got[1].Interval != "quarter" || got[1].AmountCents != 2200 {
		t.Fatalf("want the monthly and the quarterly price, got %+v", got)
	}
}
