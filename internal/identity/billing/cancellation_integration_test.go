//go:build integration

package billing

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

// heldSubscription is one subscription as the provider lists it, on proPrice.
func heldSubscription(id, status, invoiceStatus string, cancelAt, periodEnd time.Time) string {
	var cancel string
	if !cancelAt.IsZero() {
		cancel = fmt.Sprintf(`"cancel_at":%d,`, cancelAt.Unix())
	}
	return fmt.Sprintf(
		`{"id":%q,"status":%q,%s"latest_invoice":{"id":"in_%s","status":%q,"billing_reason":"subscription_cycle"},"items":{"data":[{"id":"si_%s","current_period_end":%d,"price":{"id":%q}}]}}`,
		id, status, cancel, id, invoiceStatus, id, periodEnd.Unix(), proPrice)
}

// changesTo serves the given subscriptions and one open payment page of cus_1, and records every
// request that is not a read.
func changesTo(calls *[]string, subscriptions ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data := strings.Join(subscriptions, ",")
		query := r.URL.Query()
		switch {
		case r.Method != http.MethodGet:
			*calls = append(*calls, r.Method+" "+r.URL.Path)
		case r.URL.Path == "/checkout/sessions" && query.Get("status") == "open" && query.Get("customer") == "cus_1":
			data = `{"id":"cs_open"}`
		}
		_, _ = fmt.Fprintf(w, `{"object":"list","data":[%s]}`, data)
	}
}

// TestCancellingAnUnpaidRenewalEndsThePlanNow: the card was declined, the customer cancelled,
// and four days later a retry took the money.
func TestCancellingAnUnpaidRenewalEndsThePlanNow(t *testing.T) {
	var calls []string
	periodEnd := time.Now().Add(4 * 24 * time.Hour)
	s, pool := newService(t, changesTo(&calls, heldSubscription("sub_1", "past_due", "open", periodEnd, periodEnd)))
	ctx := context.Background()
	userID := testdb.User(t, pool, "cancelled-unpaid@example.com")

	ev := event("evt_cancelled", "cus_1", fmt.Sprint(userID))
	rowID, _, err := s.Record(ctx, ev)
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	if err := s.Apply(ctx, rowID, ev); err != nil {
		t.Fatalf("apply: %v", err)
	}

	if want := []string{"POST /invoices/in_sub_1/void", "DELETE /subscriptions/sub_1"}; !slices.Equal(calls, want) {
		t.Errorf("calls = %q, want %q", calls, want)
	}
	if got := proUntil(t, pool, userID); got != nil {
		t.Errorf("pro_until = %s, want none: the period was never paid for", got)
	}
}

// TestEndSubscriptions: an account being deleted stops paying for everything it holds.
func TestEndSubscriptions(t *testing.T) {
	periodEnd := time.Now().Add(20 * 24 * time.Hour)
	bound := func(t *testing.T, s *Service, userID int64) {
		t.Helper()
		if _, _, err := s.Record(context.Background(), event("evt_bind", "cus_1", fmt.Sprint(userID))); err != nil {
			t.Fatalf("bind: %v", err)
		}
	}

	t.Run("every live subscription ends and an open invoice is closed", func(t *testing.T) {
		var calls []string
		s, pool := newService(t, changesTo(&calls,
			heldSubscription("sub_pro", "active", "paid", time.Time{}, periodEnd),
			heldSubscription("sub_api", "past_due", "open", time.Time{}, periodEnd),
			heldSubscription("sub_old", "canceled", "open", time.Time{}, periodEnd),
		))
		userID := testdb.User(t, pool, "leaving@example.com")
		bound(t, s, userID)

		if err := s.EndSubscriptions(context.Background(), userID); err != nil {
			t.Fatalf("end: %v", err)
		}
		want := []string{
			"POST /checkout/sessions/cs_open/expire",
			"DELETE /subscriptions/sub_pro", "POST /invoices/in_sub_api/void", "DELETE /subscriptions/sub_api",
		}
		if !slices.Equal(calls, want) {
			t.Errorf("calls = %q, want %q", calls, want)
		}
	})

	// The provider refuses to close a page and an invoice that are being paid. The subscription
	// such a page starts is there only after the refusal, so it has to be read after it.
	t.Run("what is being paid right now ends too", func(t *testing.T) {
		var calls []string
		s, pool := newService(t, func(w http.ResponseWriter, r *http.Request) {
			var held []string
			if len(calls) > 0 {
				held = append(held, heldSubscription("sub_new", "active", "open", time.Time{}, periodEnd))
			}
			if r.Method == http.MethodPost {
				w.WriteHeader(http.StatusBadRequest)
			}
			changesTo(&calls, held...)(w, r)
		})
		userID := testdb.User(t, pool, "leaving@example.com")
		bound(t, s, userID)

		if err := s.EndSubscriptions(context.Background(), userID); err != nil {
			t.Fatalf("end: %v", err)
		}
		want := []string{
			"POST /checkout/sessions/cs_open/expire", "POST /invoices/in_sub_new/void", "DELETE /subscriptions/sub_new",
		}
		if !slices.Equal(calls, want) {
			t.Errorf("calls = %q, want %q", calls, want)
		}
	})

	t.Run("an invoice that could not be voided is left for the next attempt", func(t *testing.T) {
		var calls []string
		s, pool := newService(t, func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/void") {
				w.WriteHeader(http.StatusBadGateway)
			}
			changesTo(&calls, heldSubscription("sub_api", "past_due", "open", time.Time{}, periodEnd))(w, r)
		})
		userID := testdb.User(t, pool, "leaving@example.com")
		bound(t, s, userID)

		if err := s.EndSubscriptions(context.Background(), userID); err == nil {
			t.Error("err = nil, want the failure reported")
		}
		want := []string{"POST /checkout/sessions/cs_open/expire", "POST /invoices/in_sub_api/void"}
		if !slices.Equal(calls, want) {
			t.Errorf("calls = %q, want %q: an ended subscription is passed over next time", calls, want)
		}
	})

	t.Run("an account that never paid asks the provider nothing", func(t *testing.T) {
		s, pool := newService(t, func(http.ResponseWriter, *http.Request) { t.Error("the provider was asked") })
		if err := s.EndSubscriptions(context.Background(), testdb.User(t, pool, "free@example.com")); err != nil {
			t.Fatalf("end: %v", err)
		}
	})

	t.Run("without billing only a paying account is held back", func(t *testing.T) {
		s, pool := newService(t, nil)
		paying, free := testdb.User(t, pool, "leaving@example.com"), testdb.User(t, pool, "free@example.com")
		bound(t, s, paying)
		off := New(Config{}, db.New(pool))
		if err := off.EndSubscriptions(context.Background(), paying); !errors.Is(err, ErrDisabled) {
			t.Errorf("err = %v, want ErrDisabled: the customer may still be charged", err)
		}
		if err := off.EndSubscriptions(context.Background(), free); err != nil {
			t.Errorf("err = %v, want none: a deployment without billing has nothing to end", err)
		}
	})

	for _, tc := range []struct {
		name    string
		status  int
		body    string
		wantErr bool
	}{
		{"a customer the provider does not know has nothing to end", http.StatusBadRequest, `{"error":{"code":"resource_missing"}}`, false},
		{"an unreachable provider is an error", http.StatusBadGateway, `{}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, pool := newService(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			userID := testdb.User(t, pool, "leaving@example.com")
			bound(t, s, userID)
			if err := s.EndSubscriptions(context.Background(), userID); (err != nil) != tc.wantErr {
				t.Errorf("err = %v, want an error: %v", err, tc.wantErr)
			}
		})
	}
}

// TestAnEventOfADeletedAccountIsRecorded: a subscription names its account in its metadata for
// good, and billing_events has a foreign key on user_id. Trusting that id answered 500 to every
// retry of the event that says the subscription of a deleted account has ended.
func TestAnEventOfADeletedAccountIsRecorded(t *testing.T) {
	s, pool := newService(t, nil)
	ctx := context.Background()
	userID := testdb.User(t, pool, "deleted@example.com")
	if _, err := pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID); err != nil {
		t.Fatalf("delete the account: %v", err)
	}

	if _, recorded, err := s.Record(ctx, event("evt_orphan", "cus_gone", fmt.Sprint(userID))); err != nil || !recorded {
		t.Fatalf("recorded = %v, err = %v; want the event stored without an account", recorded, err)
	}
}
