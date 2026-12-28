package billing

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// serviceWithProvider builds an enabled Service whose provider is a stub. No database: the
// rule under test is about what to say, not about whose account asked.
func serviceWithProvider(t *testing.T, h http.HandlerFunc) *Service {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	setEnv(t, "sk_test", testSecret, proPrice, "https://freehire.me")
	s := New(ConfigFromEnv(), nil)
	s.client = newClient("sk_test", srv.URL, srv.Client())
	return s
}

// TestSubscriptionOverviewRefusesToInventZeroes covers the two ways this screen could tell
// somebody their card is not being charged when it is.
//
// Both were caught in review, and both share a shape: a partial answer that renders as a
// confident "$0 /" rather than as an absent section. On a screen about money, silence is the
// only honest failure — an amount is a claim, and a zero is the most expensive claim to get
// wrong.
func TestSubscriptionOverviewRefusesToInventZeroes(t *testing.T) {
	t.Run("no eligible subscription is no section", func(t *testing.T) {
		// A former subscriber: the subscription exists but has ended, so nothing entitles.
		s := serviceWithProvider(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"object":"list","data":[{"status":"canceled","items":{"data":[{"current_period_end":1,"price":{"id":"price_pro_monthly"}}]}}]}`))
		})
		if _, err := s.overviewFor(context.Background(), "cus_9"); !errors.Is(err, ErrNoSubscription) {
			t.Fatalf("want ErrNoSubscription, got %v", err)
		}
	})

	t.Run("a subscription for a price we do not sell is no section", func(t *testing.T) {
		s := serviceWithProvider(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"object":"list","data":[{"status":"active","items":{"data":[{"current_period_end":4102444800,"price":{"id":"price_something_else"}}]}}]}`))
		})
		if _, err := s.overviewFor(context.Background(), "cus_9"); !errors.Is(err, ErrNoSubscription) {
			t.Fatalf("want ErrNoSubscription, got %v", err)
		}
	})

	t.Run("an unreadable price is no section", func(t *testing.T) {
		// The subscription lists fine, but the price behind it cannot be read. We know they
		// are subscribed and NOT what for — which is not the same as knowing it is free.
		s := serviceWithProvider(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/subscriptions" {
				_, _ = w.Write([]byte(`{"object":"list","data":[{"status":"active","items":{"data":[{"current_period_end":4102444800,"price":{"id":"price_pro_monthly"}}]}}]}`))
				return
			}
			w.WriteHeader(http.StatusInternalServerError)
		})
		if _, err := s.overviewFor(context.Background(), "cus_9"); err == nil {
			t.Fatal("want an error when no price resolves, got nil")
		}
	})
}

// TestSubscriptionOverviewReadsTheSubscribedPrice asserts the happy path, and specifically
// that the amount comes from the SUBSCRIPTION's price rather than from configuration —
// somebody on a price we no longer sell is paying that price.
func TestSubscriptionOverviewReadsTheSubscribedPrice(t *testing.T) {
	s := serviceWithProvider(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/subscriptions":
			_, _ = w.Write([]byte(`{"object":"list","data":[{"status":"active","items":{"data":[{"current_period_end":4102444800,"price":{"id":"price_pro_monthly"}}]}}]}`))
		case "/prices/price_pro_monthly":
			_, _ = w.Write([]byte(`{"id":"price_pro_monthly","unit_amount":500,"currency":"usd","recurring":{"interval":"month"}}`))
		default:
			_, _ = w.Write([]byte(`{"object":"list","data":[]}`))
		}
	})

	out, err := s.overviewFor(context.Background(), "cus_9")
	if err != nil {
		t.Fatalf("want no error, got %v", err)
	}
	if out.Status != "active" || out.AmountCents != 500 || out.Interval != "month" {
		t.Fatalf("overview read wrong: %+v", out)
	}
	// Not cancelled, so a renewal date and no end date. The two are mutually exclusive on
	// purpose: "renews on the 4th" beside "you cancelled" is a contradiction.
	if out.RenewsAt == nil || out.EndsAt != nil {
		t.Fatalf("want a renewal date and no end date, got renews=%v ends=%v", out.RenewsAt, out.EndsAt)
	}
}

// writePriceInTwoCurrencies answers with a monthly price sold in dollars and in reais. As at the
// provider, its own amount is the dollar one, and the other currency is there only when the read
// asks for it.
func writePriceInTwoCurrencies(w http.ResponseWriter, r *http.Request, id string, usd, brl int64) {
	options := ""
	if r.URL.Query().Get("expand[]") == "currency_options" {
		options = fmt.Sprintf(`,"currency_options":{"brl":{"unit_amount":%d},"usd":{"unit_amount":%d}}`, brl, usd)
	}
	_, _ = fmt.Fprintf(w, `{"id":%q,"unit_amount":%d,"currency":"usd","recurring":{"interval":"month"}%s}`, id, usd, options)
}

// TestSubscriptionOverviewShowsTheCurrencyTheSubscriptionIsBilledIn: one price carries an amount
// per currency, and its own amount is only the default one. A subscriber charged R$29.00 was
// shown "$5 / month" above receipts for R$29.00.
func TestSubscriptionOverviewShowsTheCurrencyTheSubscriptionIsBilledIn(t *testing.T) {
	billedIn := func(currency string) *Service {
		return serviceWithProvider(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/subscriptions":
				_, _ = fmt.Fprintf(w, `{"object":"list","data":[{"status":"active","currency":%q,"items":{"data":[{"current_period_end":4102444800,"price":{"id":"price_pro_monthly"}}]}}]}`, currency)
			case "/prices/price_pro_monthly":
				writePriceInTwoCurrencies(w, r, "price_pro_monthly", 500, 2900)
			default:
				_, _ = w.Write([]byte(`{"object":"list","data":[]}`))
			}
		})
	}

	for currency, want := range map[string]int64{"brl": 2900, "usd": 500} {
		out, err := billedIn(currency).overviewFor(context.Background(), "cus_9")
		if err != nil {
			t.Fatalf("%s: want no error, got %v", currency, err)
		}
		if out.AmountCents != want || out.Currency != currency {
			t.Errorf("%s: overview shows %d %s, want %d %s", currency, out.AmountCents, out.Currency, want, currency)
		}
	}

	// A currency the price does not name is an unreadable price, never the dollar amount
	// under another currency's sign.
	if out, err := billedIn("jpy").overviewFor(context.Background(), "cus_9"); err == nil {
		t.Errorf("want an error for a currency the price does not carry, got %+v", out)
	}
}

// subscribedTo answers the provider with one active subscription per price, and the price
// behind each. The unix timestamps are the period ends, so a test says in one line which
// subscriptions stand and how far each reaches.
func subscribedTo(prices map[string]int64) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/subscriptions" {
			items := make([]string, 0, len(prices))
			for id, end := range prices {
				items = append(items, fmt.Sprintf(
					`{"status":"active","items":{"data":[{"current_period_end":%d,"price":{"id":%q}}]}}`, end, id))
			}
			_, _ = fmt.Fprintf(w, `{"object":"list","data":[%s]}`, strings.Join(items, ","))
			return
		}
		if id, ok := strings.CutPrefix(r.URL.Path, "/prices/"); ok {
			// The amount identifies the price on the way back, so an assertion on it says
			// which subscription the section chose.
			_, _ = fmt.Fprintf(w, `{"id":%q,"unit_amount":%d,"currency":"usd","recurring":{"interval":"month"}}`,
				id, priceAmounts[id])
			return
		}
		_, _ = w.Write([]byte(`{"object":"list","data":[]}`))
	}
}

// priceAmounts is what each configured price charges, in cents — the two tiers' real
// figures, so a wrong choice reads as the wrong plan rather than as a wrong number.
var priceAmounts = map[string]int64{proPrice: 500, ultraPrice: 1900}

// Period ends far enough apart to tell the rules apart: both are live, and the Pro one
// reaches further.
const (
	endsIn2030 = 1893456000
	endsIn2100 = 4102444800
)

// TestSubscriptionOverviewDescribesAnUltraSubscription covers the tier this section could not
// see. Ultra's price ids live in a list of their own, so reading only the Pro one left an
// Ultra subscriber's own billing page answering "no subscription": a 404 with no log, and no
// status, no amount, no renewal date and no receipts for the more expensive plan.
func TestSubscriptionOverviewDescribesAnUltraSubscription(t *testing.T) {
	// serviceWithProvider leaves this list alone, so a test that sells Ultra sets it — the
	// state of any deployment where the tier is actually on sale.
	t.Setenv("STRIPE_ULTRA_PRICE_IDS", ultraPrice)
	s := serviceWithProvider(t, subscribedTo(map[string]int64{ultraPrice: endsIn2030}))

	out, err := s.overviewFor(context.Background(), "cus_9")
	if err != nil {
		t.Fatalf("an Ultra subscriber has no billing section: %v", err)
	}
	if out.Status != "active" || out.AmountCents != priceAmounts[ultraPrice] {
		t.Fatalf("overview read wrong: %+v", out)
	}
	if out.RenewsAt == nil || out.RenewsAt.Unix() != endsIn2030 {
		t.Fatalf("want the Ultra subscription's renewal date, got %v", out.RenewsAt)
	}
}

// TestSubscriptionOverviewDescribesTheTierThePlanCameFrom is the upgrade case. Both
// subscriptions stand — the provider's portal makes that ordinary — and the older Pro one
// reaches further, so a rule picking by reach shows Pro's price and Pro's date to somebody
// whose allowances are all running on Ultra.
func TestSubscriptionOverviewDescribesTheTierThePlanCameFrom(t *testing.T) {
	t.Setenv("STRIPE_ULTRA_PRICE_IDS", ultraPrice)
	s := serviceWithProvider(t, subscribedTo(map[string]int64{
		proPrice:   endsIn2100,
		ultraPrice: endsIn2030,
	}))

	out, err := s.overviewFor(context.Background(), "cus_9")
	if err != nil {
		t.Fatalf("want a billing section, got %v", err)
	}
	if out.AmountCents != priceAmounts[ultraPrice] {
		t.Fatalf("the section describes the %d-cent subscription; the plan is Ultra, which "+
			"charges %d", out.AmountCents, priceAmounts[ultraPrice])
	}
	if out.RenewsAt == nil || out.RenewsAt.Unix() != endsIn2030 {
		t.Fatalf("want the Ultra subscription's renewal date, got %v", out.RenewsAt)
	}
	// Same fixture, same two live subscriptions as the case above — this is the reported
	// duplicate-subscription bug shape (Pro + Ultra both billing at once), and the overview
	// must say so rather than silently showing only the better one.
	if !out.MultipleSubscriptions {
		t.Fatalf("want MultipleSubscriptions, got %+v", out)
	}
}

// TestSubscriptionOverviewDoesNotFlagASingleSubscription guards against a false positive: a
// subscription that legitimately carries an item of each tier (what an upgrade that adds a
// price to the existing subscription leaves behind, per billedSubscription's own comment)
// is still exactly ONE subscription and must not be reported as a duplicate.
func TestSubscriptionOverviewDoesNotFlagASingleSubscription(t *testing.T) {
	t.Setenv("STRIPE_ULTRA_PRICE_IDS", ultraPrice)
	s := serviceWithProvider(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/subscriptions":
			// ONE subscription object, two items — Pro's id first, deliberately, matching
			// TestBilledSubscription's identical fixture: the shape an upgrade that adds a
			// price to the existing subscription (through the provider's own portal) leaves
			// behind, as opposed to two separate subscription objects.
			_, _ = w.Write([]byte(`{"object":"list","data":[{"status":"active","items":{"data":[` +
				`{"current_period_end":4102444800,"price":{"id":"price_pro_monthly"}},` +
				`{"current_period_end":4102444800,"price":{"id":"price_ultra_monthly"}}]}}]}`))
		case strings.HasPrefix(r.URL.Path, "/prices/"):
			_, _ = fmt.Fprintf(w, `{"id":"price_ultra_monthly","unit_amount":1900,"currency":"usd","recurring":{"interval":"month"}}`)
		default:
			_, _ = w.Write([]byte(`{"object":"list","data":[]}`))
		}
	})

	out, err := s.overviewFor(context.Background(), "cus_9")
	if err != nil {
		t.Fatalf("want no error, got %v", err)
	}
	if out.MultipleSubscriptions {
		t.Fatalf("a single subscription must never be reported as a duplicate: %+v", out)
	}
}

// heldByCustomer is a customer with a live subscription in each product, both on prices a new
// buyer is not offered: a retired weekly Pro and an API plan billed in reais. An ended
// subscription and one for something that is not a plan stand beside them.
func heldByCustomer(apiCurrency string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/subscriptions":
			_, _ = fmt.Fprintf(w, `{"object":"list","data":[`+
				`{"status":"active","currency":"usd","cancel_at":4102444800,"canceled_at":1797465600,"items":{"data":[{"current_period_end":4102444800,"price":{"id":"price_pro_monthly"}}]}},`+
				`{"status":"past_due","currency":%q,"items":{"data":[{"current_period_end":4102444800,"price":{"id":"price_api_monthly"}}]}},`+
				`{"status":"canceled","currency":"usd","items":{"data":[{"current_period_end":4102444800,"price":{"id":"price_pro_monthly"}}]}},`+
				`{"status":"active","currency":"usd","items":{"data":[{"current_period_end":4102444800,"price":{"id":"price_something_else"}}]}}]}`, apiCurrency)
		case "/prices/price_pro_monthly":
			_, _ = w.Write([]byte(`{"id":"price_pro_monthly","unit_amount":300,"currency":"usd","active":false,"recurring":{"interval":"week"}}`))
		case "/prices/price_api_monthly":
			writePriceInTwoCurrencies(w, r, "price_api_monthly", 2900, 16900)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}
}

// TestHeldPricesAreWhatTheAccountPays covers the answer the public price list cannot give: what
// THIS account is charged. Both live subscriptions are on it, each at its own price and in the
// currency it is billed in, and the cancelled one says when that was: it still looks held until
// its period ends.
func TestHeldPricesAreWhatTheAccountPays(t *testing.T) {
	t.Setenv("STRIPE_API_PRICE_IDS", apiPrice)
	s := serviceWithProvider(t, heldByCustomer("brl"))

	held, err := s.heldPricesOf(context.Background(), "cus_9")
	if err != nil {
		t.Fatalf("want no error, got %v", err)
	}
	var got []string
	for _, p := range held {
		line := fmt.Sprintf("%s %d %s/%s", p.Tier, p.AmountCents, p.Currency, p.Interval)
		if !p.CancelledAt.IsZero() {
			line += p.CancelledAt.Format(" cancelled 2006-01-02")
		}
		got = append(got, line)
	}
	want := []string{"pro 300 usd/week cancelled 2026-12-17", "api 16900 brl/month"}
	if !slices.Equal(got, want) {
		t.Fatalf("held prices = %q, want %q", got, want)
	}
}

// TestHeldPricesAreAllOrNothing: with one of two prices missing, a real charge would look like
// one that belongs to nothing the account holds.
func TestHeldPricesAreAllOrNothing(t *testing.T) {
	t.Setenv("STRIPE_API_PRICE_IDS", apiPrice)
	apiPriceAnswers := func(status int, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/prices/price_api_monthly" {
				heldByCustomer("usd")(w, r)
				return
			}
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}
	}
	for name, provider := range map[string]http.HandlerFunc{
		"a price that cannot be read": apiPriceAnswers(http.StatusServiceUnavailable, ""),
		"a price with no fixed amount": apiPriceAnswers(http.StatusOK,
			`{"id":"price_api_monthly","billing_scheme":"tiered","unit_amount":null,"currency":"usd","recurring":{"interval":"month"}}`),
		"a price with no amount in the currency charged": heldByCustomer("jpy"),
	} {
		t.Run(name, func(t *testing.T) {
			held, err := serviceWithProvider(t, provider).heldPricesOf(context.Background(), "cus_9")
			if err == nil || held != nil {
				t.Fatalf("want an error and no prices, got %+v and %v", held, err)
			}
		})
	}
}
