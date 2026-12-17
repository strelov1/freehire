package billing

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

type purchaseCall struct {
	clientID, sessionID, transactionID, currency, item string
	value                                              float64
}

type fakePurchases struct {
	calls []purchaseCall
	err   error
}

func (f *fakePurchases) Purchase(_ context.Context, clientID, sessionID, transactionID, currency, item string, value float64) error {
	f.calls = append(f.calls, purchaseCall{clientID, sessionID, transactionID, currency, item, value})
	return f.err
}

const paidSubscriptionSession = `{"id":"cs_9","mode":"subscription","payment_status":"paid","currency":"usd","amount_total":4900,
 "metadata":{"ga_client_id":"123.456","ga_session_id":"1700000000","checkout_plan":"ultra"}}`

func completedSession(typ string) Event {
	// The amount in the event is a lie: the report must read the session.
	return Event{ID: "evt_1", Type: typ, Payload: []byte(`{"id":"cs_9","object":"checkout.session","amount_total":1}`)}
}

func reportFrom(t *testing.T, session string, ev Event, r *fakePurchases) {
	t.Helper()
	c := testClient(t, func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/checkout/sessions/cs_9" {
			t.Errorf("unexpected call %s", req.URL.Path)
		}
		_, _ = w.Write([]byte(session))
	})
	(&Service{client: c, purchases: r}).reportPurchase(context.Background(), ev)
}

func TestReportPurchaseReadsThePaidSession(t *testing.T) {
	r := &fakePurchases{}
	reportFrom(t, paidSubscriptionSession, completedSession("checkout.session.completed"), r)
	want := purchaseCall{"123.456", "1700000000", "cs_9", "usd", "ultra", 49}
	if len(r.calls) != 1 || r.calls[0] != want {
		t.Fatalf("reported %+v, want [%+v]", r.calls, want)
	}
}

func TestReportPurchaseAfterAsyncPayment(t *testing.T) {
	r := &fakePurchases{}
	reportFrom(t, paidSubscriptionSession, completedSession("checkout.session.async_payment_succeeded"), r)
	if len(r.calls) != 1 {
		t.Fatalf("reported %d, want 1", len(r.calls))
	}
}

func TestReportPurchaseSkipsWhatIsNotAPaidPurchaseWithConsent(t *testing.T) {
	cases := map[string]string{
		"unpaid yet":      `{"id":"cs_9","mode":"subscription","payment_status":"unpaid","currency":"usd","amount_total":4900,"metadata":{"ga_client_id":"1.2"}}`,
		"free (coupon)":   `{"id":"cs_9","mode":"subscription","payment_status":"paid","currency":"usd","amount_total":0,"metadata":{"ga_client_id":"1.2"}}`,
		"no consent":      `{"id":"cs_9","mode":"subscription","payment_status":"paid","currency":"usd","amount_total":4900,"metadata":{"checkout_plan":"pro"}}`,
		"one-off payment": `{"id":"cs_9","mode":"payment","payment_status":"paid","currency":"usd","amount_total":4900,"metadata":{"ga_client_id":"1.2"}}`,
	}
	for name, session := range cases {
		t.Run(name, func(t *testing.T) {
			r := &fakePurchases{}
			reportFrom(t, session, completedSession("checkout.session.completed"), r)
			if len(r.calls) != 0 {
				t.Fatalf("reported %+v", r.calls)
			}
		})
	}
}

func TestReportPurchaseIgnoresOtherEventsWithoutAProviderRead(t *testing.T) {
	c := testClient(t, func(http.ResponseWriter, *http.Request) { t.Error("the provider must not be read") })
	r := &fakePurchases{}
	s := &Service{client: c, purchases: r}
	s.reportPurchase(context.Background(), completedSession("invoice.paid"))
	s.reportPurchase(context.Background(), Event{Type: "checkout.session.completed", Payload: []byte(`{"id":"pi_1","object":"payment_intent"}`)})
	(&Service{client: c}).reportPurchase(context.Background(), completedSession("checkout.session.completed"))
	if len(r.calls) != 0 {
		t.Fatalf("reported %+v", r.calls)
	}
}

func TestReportPurchaseSurvivesFailures(t *testing.T) {
	// A reporter error and an unreadable session are logged and dropped, never raised.
	reportFrom(t, paidSubscriptionSession, completedSession("checkout.session.completed"), &fakePurchases{err: errors.New("ga down")})
	c := testClient(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
	r := &fakePurchases{}
	(&Service{client: c, purchases: r}).reportPurchase(context.Background(), completedSession("checkout.session.completed"))
	if len(r.calls) != 0 {
		t.Fatalf("reported %+v", r.calls)
	}
}

func TestWithPlanNamesThePriceListAndKeepsTheCallersMap(t *testing.T) {
	s := &Service{cfg: Config{Prices: []string{"price_pro"}, UltraPrices: []string{"price_ultra"}, APIPrices: []string{"price_api"}, APIDataPrices: []string{"price_data"}}}
	in := map[string]string{"checkout_source": "/pricing"}
	for price, want := range map[string]string{"price_pro": "pro", "price_ultra": "ultra", "price_api": "api", "price_data": "api_data"} {
		got := s.withPlan(in, price)
		if got[metaPlan] != want || got["checkout_source"] != "/pricing" {
			t.Errorf("%s: %v, want plan %q", price, got, want)
		}
	}
	if _, ok := in[metaPlan]; ok {
		t.Error("the caller's map was modified")
	}
}

// A stalled analytics call is cut off by the caller's deadline, so the webhook answer is not held up.
func TestReportPurchaseStaysInsideTheCallersBudget(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(paidSubscriptionSession)) })
	stalled := &stalledPurchases{}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	(&Service{client: c, purchases: stalled}).reportPurchase(ctx, completedSession("checkout.session.completed"))
	if elapsed := time.Since(start); elapsed > time.Second || !stalled.called {
		t.Fatalf("called=%v after %v, want a call cut off near the 50ms deadline", stalled.called, elapsed)
	}
}

type stalledPurchases struct{ called bool }

func (s *stalledPurchases) Purchase(ctx context.Context, _, _, _, _, _ string, _ float64) error {
	s.called = true
	<-ctx.Done()
	return ctx.Err()
}
