package billing

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// The provider's subscription listing, trimmed to what we read.
const subscriptionsBody = `{
  "object": "list",
  "data": [
    {
      "id": "sub_1",
      "status": "active",
      "cancel_at": null,
      "latest_invoice": { "id": "in_1", "status": "open", "billing_reason": "subscription_cycle" },
      "items": { "data": [ { "id": "si_1", "current_period_end": 1790812800, "price": { "id": "price_pro_monthly" } } ] }
    }
  ]
}`

func testClient(t *testing.T, h http.HandlerFunc) *client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	// The server's own client, not safehttp's: safehttp refuses private addresses, which is
	// exactly right in production and exactly wrong for a loopback test server.
	return newClient("sk_test", srv.URL, srv.Client())
}

func TestClientSubscriberState(t *testing.T) {
	var gotPath, gotQuery, gotAuth string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		gotQuery, _ = url.QueryUnescape(r.URL.RawQuery)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(subscriptionsBody))
	})

	sub, err := c.subscriberState(context.Background(), "cus_9")
	if err != nil {
		t.Fatalf("want no error, got %v", err)
	}

	if gotPath != "/subscriptions" {
		t.Errorf("path: want /subscriptions, got %q", gotPath)
	}
	if want := "Bearer sk_test"; gotAuth != want {
		t.Errorf("authorization: want %q, got %q", want, gotAuth)
	}
	// status=all on purpose: filtering server-side would split the entitling rule between a
	// query parameter and entitlingStatuses.
	for _, want := range []string{
		"customer=cus_9", "status=all",
		"expand[]=data.items.data.price", "expand[]=data.latest_invoice",
	} {
		if !strings.Contains(gotQuery, want) {
			t.Errorf("query %q is missing %q", gotQuery, want)
		}
	}

	if len(sub.Subscriptions) != 1 {
		t.Fatalf("subscriptions not read: %+v", sub.Subscriptions)
	}
	s := sub.Subscriptions[0]
	if s.Status != "active" {
		t.Errorf("status: got %q", s.Status)
	}
	// The subscription and (first) item id are what an upgrade or downgrade needs to name
	// which subscription to modify in place, instead of opening a second one.
	if s.ID != "sub_1" {
		t.Errorf("subscription id: got %q", s.ID)
	}
	if s.ItemID != "si_1" {
		t.Errorf("item id: got %q", s.ItemID)
	}
	// Read from the ITEM. The provider moved it there; a client reading only the top level
	// gets zero, and a zero period end is what an earlier fallback turned into "forever".
	if got := s.CurrentPeriodEnd.Format(time.RFC3339); got != "2026-10-01T00:00:00Z" {
		t.Errorf("current_period_end decoded to %s", got)
	}
	// Without expanding the price the items carry a bare id string and there is nothing to
	// match a configured price against.
	if len(s.PriceIDs) != 1 || s.PriceIDs[0] != "price_pro_monthly" {
		t.Errorf("prices not read: %v", s.PriceIDs)
	}
	// What cancelledUnpaid decides from.
	if s.InvoiceID != "in_1" || s.InvoiceStatus != "open" || s.InvoiceReason != renewalInvoice {
		t.Errorf("latest invoice not read: %q %q %q", s.InvoiceID, s.InvoiceStatus, s.InvoiceReason)
	}
}

// TestClientTreatsNoSubscriptionsAsFree is the case every account that cancelled falls into.
// An empty list is an answer, not a failure.
func TestClientTreatsNoSubscriptionsAsFree(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"object":"list","data":[]}`))
	})

	sub, err := c.subscriberState(context.Background(), "cus_9")
	if err != nil {
		t.Fatalf("want no error, got %v", err)
	}
	if until := proUntilFrom(sub, []string{"price_pro_monthly"}); !until.IsZero() {
		t.Fatalf("no subscriptions must derive to the free plan, got %s", until)
	}
}

func TestClientErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
	}{
		{name: "unauthorised", status: http.StatusUnauthorized, body: `{"error":{"message":"invalid api key"}}`},
		{name: "provider error", status: http.StatusInternalServerError, body: `{"error":{"message":"boom"}}`},
		{name: "rate limited", status: http.StatusTooManyRequests, body: `{"error":{"message":"slow down"}}`},
		{name: "not JSON", status: http.StatusOK, body: `<html>gateway</html>`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := testClient(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			if _, err := c.subscriberState(context.Background(), "cus_9"); err == nil {
				t.Fatal("want an error, got nil")
			}
		})
	}
}

// TestClientCheckoutSessionCarriesTheAccount guards the two places our account id travels.
// One covers the first purchase, before any customer binding exists; the other covers every
// renewal after it. Losing either loses the ability to say whose payment this was.
func TestClientCheckoutSession(t *testing.T) {
	var gotForm string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		gotForm = r.Form.Encode()
		_, _ = w.Write([]byte(`{"url":"https://checkout.stripe.com/c/pay/cs_test_123"}`))
	})

	session, err := c.createCheckoutSession(context.Background(), 601, "buyer@example.com",
		"price_pro_monthly", "https://freehire.me/my/plan", "https://freehire.me/my/plan", "", "", map[string]string{"checkout_source": "/pricing"})
	if err != nil {
		t.Fatalf("want no error, got %v", err)
	}
	if session.URL != "https://checkout.stripe.com/c/pay/cs_test_123" {
		t.Fatalf("url: got %q", session.URL)
	}
	for _, want := range []string{"client_reference_id=601", "freehire_user_id", "mode=subscription", "price_pro_monthly", "metadata%5Bcheckout_source%5D=%2Fpricing"} {
		if !strings.Contains(gotForm, want) {
			t.Errorf("form %q is missing %q", gotForm, want)
		}
	}
}

// TestClientCheckoutReusesAKnownCustomer: a second purchase must not create a second
// customer for one person, which would leave two subscriptions nobody sums.
func TestClientCheckoutReusesAKnownCustomer(t *testing.T) {
	var gotForm string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		gotForm = r.Form.Encode()
		_, _ = w.Write([]byte(`{"url":"https://checkout.stripe.com/c/pay/cs_test_456"}`))
	})

	if _, err := c.createCheckoutSession(context.Background(), 601, "buyer@example.com",
		"price_pro_monthly", "https://freehire.me/my/plan", "https://freehire.me/my/plan", "cus_9", "", nil); err != nil {
		t.Fatalf("want no error, got %v", err)
	}
	if !strings.Contains(gotForm, "customer=cus_9") {
		t.Errorf("form %q does not reuse the known customer", gotForm)
	}
	if strings.Contains(gotForm, "customer_creation") {
		t.Errorf("form %q asks for a new customer despite holding one", gotForm)
	}
}

// TestClientCheckoutNeverSendsCustomerCreation guards a parameter the provider refuses in
// subscription mode. The refusal is invisible from a candidate's side: the session is never
// created, the handler answers 404, and the upgrade button hides itself as though billing
// were switched off — which is exactly how it reached production unnoticed.
func TestClientCheckoutNeverSendsCustomerCreation(t *testing.T) {
	for _, existing := range []string{"", "cus_9"} {
		var gotForm string
		c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			_ = r.ParseForm()
			gotForm = r.Form.Encode()
			_, _ = w.Write([]byte(`{"url":"https://checkout.stripe.com/c/pay/cs_test"}`))
		})

		if _, err := c.createCheckoutSession(context.Background(), 601, "buyer@example.com",
			"price_pro_monthly", "https://freehire.me/my/plan", "https://freehire.me/my/plan", existing, "", nil); err != nil {
			t.Fatalf("want no error, got %v", err)
		}
		if strings.Contains(gotForm, "customer_creation") {
			t.Fatalf("form %q sends customer_creation, which subscription mode refuses", gotForm)
		}
	}
}

// TestClientUpdateSubscriptionPrice guards the fix for freehire's duplicate-subscription
// bug: an upgrade or downgrade must change the existing subscription's item, never open a
// second subscription.
func TestClientUpdateSubscriptionPrice(t *testing.T) {
	var gotPath, gotForm, gotIdempotencyKey string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotIdempotencyKey = r.Header.Get("Idempotency-Key")
		_ = r.ParseForm()
		gotForm = r.Form.Encode()
		_, _ = w.Write([]byte(`{"id":"sub_1"}`))
	})

	if err := c.updateSubscriptionPrice(context.Background(), "sub_1", "si_1", "price_ultra_monthly", "idem_key_1"); err != nil {
		t.Fatalf("want no error, got %v", err)
	}

	if gotPath != "/subscriptions/sub_1" {
		t.Errorf("path: want /subscriptions/sub_1, got %q", gotPath)
	}
	for _, want := range []string{"items%5B0%5D%5Bid%5D=si_1", "items%5B0%5D%5Bprice%5D=price_ultra_monthly", "proration_behavior=create_prorations"} {
		if !strings.Contains(gotForm, want) {
			t.Errorf("form %q is missing %q", gotForm, want)
		}
	}
	// A proration-creating call must carry an idempotency key: a low-level HTTP retry of the
	// same request must not create the same proration twice.
	if gotIdempotencyKey != "idem_key_1" {
		t.Errorf("idempotency key: want %q, got %q", "idem_key_1", gotIdempotencyKey)
	}
}

func TestClientPortalSession(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"url":"https://billing.stripe.com/p/session/test_123"}`))
	})

	url, err := c.createPortalSession(context.Background(), "cus_9", "https://freehire.me/my/plan")
	if err != nil {
		t.Fatalf("want no error, got %v", err)
	}
	if url != "https://billing.stripe.com/p/session/test_123" {
		t.Fatalf("url: got %q", url)
	}
}

// TestClientHonoursContext matters because these calls sit inside a webhook handler with a
// budget at the far end. A provider that hangs must fail the apply, not the delivery.
func TestClientHonoursContext(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	})

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	if _, err := c.subscriberState(ctx, "cus_9"); err == nil {
		t.Fatal("want an error when the context expires, got nil")
	}
}

// The production client must refuse a redirect, exactly as the store provider's does. Every
// call it makes carries `Bearer sk_…`, and Go's default policy would hand that header to the
// original host's subdomains — or to a plain-HTTP hop — without being asked. The seam-built
// client tests use keeps Go's default, so this asserts on the constructor the deployment
// actually runs.
func TestProviderClientRefusesToFollowARedirect(t *testing.T) {
	c := newProviderClient("sk_test")
	if c.http.CheckRedirect == nil {
		t.Fatal("the production client follows redirects; the key must not travel off api.stripe.com")
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://api.stripe.com.evil.test/v1/subscriptions", nil)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	if err := c.http.CheckRedirect(req, nil); err == nil {
		t.Fatal("a redirect to a look-alike host was allowed; the key must not follow one anywhere")
	}
}

// TestClientReadsThePeriodEndFromEitherPlace guards the migration that caused the bug. An
// account pinned to an older API version still sends the field at the subscription level;
// a current one sends it on the item. Reading only one place produces a subscription with no
// end, which entitles nobody — a paying customer silently reading as free.
func TestClientReadsThePeriodEndFromEitherPlace(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{
			name: "current API: on the item",
			body: `{"data":[{"status":"active","items":{"data":[{"current_period_end":1790812800,"price":{"id":"price_pro_monthly"}}]}}]}`,
		},
		{
			name: "older API: on the subscription",
			body: `{"data":[{"status":"active","current_period_end":1790812800,"items":{"data":[{"price":{"id":"price_pro_monthly"}}]}}]}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := testClient(t, func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(tc.body))
			})
			sub, err := c.subscriberState(context.Background(), "cus_9")
			if err != nil {
				t.Fatalf("want no error, got %v", err)
			}
			until := proUntilFrom(sub, []string{"price_pro_monthly"})
			if got := until.Format(time.RFC3339); got != "2026-10-01T00:00:00Z" {
				t.Fatalf("want 2026-10-01T00:00:00Z, got %s", got)
			}
		})
	}
}

func TestClientCreatePaymentCheckoutSession(t *testing.T) {
	var form url.Values
	var path, idem string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		path, idem = r.URL.Path, r.Header.Get("Idempotency-Key")
		_ = r.ParseForm()
		form = r.PostForm
		_, _ = w.Write([]byte(`{"url":"https://checkout.example/pay"}`))
	})

	got, err := c.createPaymentCheckoutSession(context.Background(), paymentCheckout{
		Name: "Sponsored job budget", Cents: 2900,
		Metadata:        map[string]string{"kind": "sponsored_topup", "campaign_id": "42", "user_id": "7"},
		ClientReference: "7", Customer: "cus_1",
		SuccessURL: "https://site/my/sponsored?topup=success", CancelURL: "https://site/my/sponsored?topup=cancel",
	}, "key-1")
	if err != nil || got != "https://checkout.example/pay" {
		t.Fatalf("got %q, %v", got, err)
	}
	if path != "/checkout/sessions" || idem != "key-1" {
		t.Errorf("path %q, idempotency key %q", path, idem)
	}
	want := map[string]string{
		"mode":                                          "payment",
		"line_items[0][quantity]":                       "1",
		"line_items[0][price_data][currency]":           "usd",
		"line_items[0][price_data][unit_amount]":        "2900",
		"line_items[0][price_data][product_data][name]": "Sponsored job budget",
		"client_reference_id":                           "7",
		"customer":                                      "cus_1",
		"metadata[kind]":                                "sponsored_topup",
		"metadata[campaign_id]":                         "42",
		"metadata[user_id]":                             "7",
		"payment_intent_data[metadata][kind]":           "sponsored_topup",
		"payment_intent_data[metadata][campaign_id]":    "42",
		"payment_intent_data[metadata][user_id]":        "7",
		"success_url":                                   "https://site/my/sponsored?topup=success",
		"cancel_url":                                    "https://site/my/sponsored?topup=cancel",
	}
	for k, v := range want {
		if form.Get(k) != v {
			t.Errorf("%s: want %q, got %q", k, v, form.Get(k))
		}
	}
}

func TestClientCreatePaymentCheckoutSessionWithoutAccount(t *testing.T) {
	var form url.Values
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		form = r.PostForm
		_, _ = w.Write([]byte(`{"url":"https://checkout.example/pay"}`))
	})
	if _, err := c.createPaymentCheckoutSession(context.Background(), paymentCheckout{Name: "x", Cents: 3000}, "k"); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"customer", "client_reference_id"} {
		if _, ok := form[k]; ok {
			t.Errorf("%s must not be sent when unknown", k)
		}
	}
}

func TestClientReadsPaidCheckoutSession(t *testing.T) {
	var method, path string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		_, _ = w.Write([]byte(`{"id":"cs_1","mode":"payment","payment_status":"paid","currency":"usd","amount_total":2900,
			"payment_intent":"pi_1","metadata":{"kind":"sponsored_topup","campaign_id":"42","user_id":"7"},
			"customer_details":{"email":"payer@example.com"}}`))
	})
	s, err := c.checkoutSession(context.Background(), "cs_1")
	if err != nil {
		t.Fatal(err)
	}
	if method != http.MethodGet || path != "/checkout/sessions/cs_1" {
		t.Errorf("%s %s", method, path)
	}
	if s.Mode != "payment" || s.PaymentStatus != "paid" || s.Currency != "usd" || s.AmountTotal != 2900 ||
		s.PaymentIntent != "pi_1" || s.Metadata["campaign_id"] != "42" || s.CustomerDetails.Email != "payer@example.com" {
		t.Errorf("decoded %+v", s)
	}
}

func TestClientRefundPaymentIntent(t *testing.T) {
	var method, path, idem string
	var form url.Values
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		method, path, idem = r.Method, r.URL.Path, r.Header.Get("Idempotency-Key")
		_ = r.ParseForm()
		form = r.PostForm
		_, _ = w.Write([]byte(`{"id":"re_1","status":"succeeded"}`))
	})
	if err := c.refundPaymentIntent(context.Background(), "pi_9", "sponsored-refund-3"); err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPost || path != "/refunds" || idem != "sponsored-refund-3" || form.Get("payment_intent") != "pi_9" {
		t.Errorf("%s %s key=%q form=%v", method, path, idem, form)
	}
}

// A payment already refunded by hand in the dashboard is the outcome we wanted, not a failure:
// treating it as one would retry it every reconciler pass forever.
func TestClientRefundPaymentIntentAlreadyRefunded(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"code":"charge_already_refunded","message":"Charge ch_1 has already been refunded.","type":"invalid_request_error"}}`))
	})
	if err := c.refundPaymentIntent(context.Background(), "pi_9", "sponsored-refund-3"); err != nil {
		t.Fatalf("already refunded must succeed, got %v", err)
	}
}

func TestClientRefundPaymentIntentOtherErrorFails(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"code":"resource_missing","type":"invalid_request_error"}}`))
	})
	if err := c.refundPaymentIntent(context.Background(), "pi_9", "k"); err == nil {
		t.Fatal("a refund the provider refused must be an error")
	}
}
