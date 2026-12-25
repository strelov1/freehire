//go:build integration

package billing

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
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

// changesTo serves the given subscriptions and records every request that is not a read.
func changesTo(calls *[]string, subscriptions ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			*calls = append(*calls, r.Method+" "+r.URL.Path)
			_, _ = w.Write([]byte(`{}`))
			return
		}
		_, _ = fmt.Fprintf(w, `{"object":"list","data":[%s]}`, strings.Join(subscriptions, ","))
	}
}

// TestCancellingAnUnpaidRenewalEndsThePlanNow: the card was declined, the customer cancelled,
// and four days later a retry took the money.
func TestCancellingAnUnpaidRenewalEndsThePlanNow(t *testing.T) {
	var calls []string
	periodEnd := time.Now().Add(4 * 24 * time.Hour)
	s, pool := newService(t, changesTo(&calls, heldSubscription("sub_1", "past_due", "open", periodEnd, periodEnd)))
	ctx := context.Background()
	userID := insertUser(t, pool, "cancelled-unpaid@example.com")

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
		userID := insertUser(t, pool, "leaving@example.com")
		bound(t, s, userID)

		if err := s.EndSubscriptions(context.Background(), userID); err != nil {
			t.Fatalf("end: %v", err)
		}
		want := []string{"DELETE /subscriptions/sub_pro", "DELETE /subscriptions/sub_api", "POST /invoices/in_sub_api/void"}
		if !slices.Equal(calls, want) {
			t.Errorf("calls = %q, want %q", calls, want)
		}
	})

	t.Run("an account that never paid asks the provider nothing", func(t *testing.T) {
		s, pool := newService(t, func(http.ResponseWriter, *http.Request) { t.Error("the provider was asked") })
		if err := s.EndSubscriptions(context.Background(), insertUser(t, pool, "free@example.com")); err != nil {
			t.Fatalf("end: %v", err)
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
			userID := insertUser(t, pool, "leaving@example.com")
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
	userID := insertUser(t, pool, "deleted@example.com")
	if _, err := pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID); err != nil {
		t.Fatalf("delete the account: %v", err)
	}

	if _, recorded, err := s.Record(ctx, event("evt_orphan", "cus_gone", fmt.Sprint(userID))); err != nil || !recorded {
		t.Fatalf("recorded = %v, err = %v; want the event stored without an account", recorded, err)
	}
}
