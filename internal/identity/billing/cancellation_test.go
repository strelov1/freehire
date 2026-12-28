package billing

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"testing"
	"time"
)

// TestEndCancelledUnpaid covers a customer who cancelled and was charged days later: the
// provider cancels at the period's end and keeps retrying the renewal that failed before it.
func TestEndCancelledUnpaid(t *testing.T) {
	const (
		void   = "POST /invoices/in_1/void"
		cancel = "DELETE /subscriptions/sub_1"

		refused = `{"error":{"type":"invalid_request_error","message":"a payment is in progress"}}`
		missing = `{"error":{"type":"invalid_request_error","code":"resource_missing"}}`
	)
	periodEnd := time.Now().Add(20 * 24 * time.Hour)

	cases := []struct {
		name       string
		status     string
		cancelled  bool
		invoice    string
		reason     string // of the invoice; a renewal unless named
		answers    map[string]int
		wantCalls  []string
		wantStatus string
		wantErr    bool
	}{
		{
			name: "the renewal failed and the card is being retried", status: "past_due", cancelled: true, invoice: "open",
			wantCalls: []string{void, cancel}, wantStatus: "canceled",
		},
		{
			name: "the renewal is not charged yet", status: "active", cancelled: true, invoice: "draft",
			wantCalls: []string{cancel}, wantStatus: "canceled",
		},
		{
			name: "an earlier pass voided the invoice and stopped there", status: "active", cancelled: true, invoice: "void",
			wantCalls: []string{cancel}, wantStatus: "canceled",
		},
		{
			name: "the period is paid for", status: "active", cancelled: true, invoice: "paid", wantStatus: "active",
		},
		{
			name: "the payment is on its way", status: "active", cancelled: true, invoice: "open", wantStatus: "active",
		},
		{
			name: "the card is being retried and nobody cancelled", status: "past_due", invoice: "open", wantStatus: "past_due",
		},
		{
			name: "a plan change was declined and the old period is paid for", status: "past_due", cancelled: true,
			invoice: "open", reason: "subscription_update", wantStatus: "past_due",
		},
		{
			name: "the invoice has a state this code does not know", status: "active", cancelled: true, invoice: "new", wantStatus: "active",
		},
		{
			name: "the subscription has already ended", status: "canceled", cancelled: true, invoice: "open", wantStatus: "canceled",
		},
		{
			name: "the invoice is being paid right now", status: "past_due", cancelled: true, invoice: "open",
			answers:   map[string]int{void: http.StatusBadRequest},
			wantCalls: []string{void}, wantStatus: "past_due",
		},
		{
			name: "another pass ended it first", status: "past_due", cancelled: true, invoice: "open",
			answers:   map[string]int{cancel: http.StatusNotFound},
			wantCalls: []string{void, cancel}, wantStatus: "canceled",
		},
		{
			name: "voiding fails", status: "past_due", cancelled: true, invoice: "open",
			answers:   map[string]int{void: http.StatusBadGateway},
			wantCalls: []string{void}, wantStatus: "past_due", wantErr: true,
		},
		{
			name: "ending fails", status: "past_due", cancelled: true, invoice: "open",
			answers:   map[string]int{cancel: http.StatusBadGateway},
			wantCalls: []string{void, cancel}, wantStatus: "past_due", wantErr: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			p := &stripeProvider{client: testClient(t, func(w http.ResponseWriter, r *http.Request) {
				call := r.Method + " " + r.URL.Path
				calls = append(calls, call)
				switch status := tc.answers[call]; status {
				case 0:
					_, _ = w.Write([]byte(`{}`))
				case http.StatusNotFound:
					w.WriteHeader(status)
					_, _ = w.Write([]byte(missing))
				default:
					w.WriteHeader(status)
					_, _ = w.Write([]byte(refused))
				}
			})}

			held := subscription{
				ID: "sub_1", Status: tc.status, CurrentPeriodEnd: periodEnd,
				InvoiceID: "in_1", InvoiceStatus: tc.invoice, InvoiceReason: cmp.Or(tc.reason, renewalInvoice),
			}
			if tc.cancelled {
				held.CancelAt = periodEnd
			}
			state := sub(held)

			if err := p.endCancelledUnpaid(context.Background(), state); (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, want an error: %v", err, tc.wantErr)
			}
			if !slices.Equal(calls, tc.wantCalls) {
				t.Errorf("calls = %q, want %q", calls, tc.wantCalls)
			}
			if got := state.Subscriptions[0].Status; got != tc.wantStatus {
				t.Errorf("status = %q, want %q", got, tc.wantStatus)
			}
		})
	}
}
