//go:build integration

package billing

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

type fakeRemover struct {
	got []Removal
	err error
}

func (f *fakeRemover) RemovePaidJob(_ context.Context, r Removal) error {
	f.got = append(f.got, r)
	return f.err
}

const paidRemovalSession = `{"id":"cs_r","mode":"payment","payment_status":"paid","currency":"usd","amount_total":10000,
 "payment_intent":"pi_r","metadata":{"kind":"job_removal","job_id":"77"},"customer_details":{"email":"hr@acme.example"}}`

// applyRemoval records a removal signal whose own job id is a lie and applies it against session.
func applyRemoval(t *testing.T, session string, r JobRemover) (error, bool) {
	t.Helper()
	s, pool := newService(t, func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/checkout/sessions/cs_r" {
			t.Errorf("unexpected call %s", req.URL.Path)
		}
		_, _ = w.Write([]byte(session))
	})
	if r != nil {
		s.SetJobRemover(r)
	}
	ev := Event{ID: "evt_rm", Type: "checkout.session.completed", Payload: []byte(
		`{"id":"cs_r","object":"checkout.session","metadata":{"kind":"job_removal","job_id":"1"}}`)}
	rowID, recorded, rerr := s.Record(context.Background(), ev)
	if rerr != nil || !recorded {
		t.Fatalf("record: %v %v", recorded, rerr)
	}
	err := s.Apply(context.Background(), rowID, ev)
	var n int
	if qerr := pool.QueryRow(context.Background(),
		`SELECT count(*) FROM billing_events WHERE id = $1 AND processed_at IS NOT NULL`, rowID).Scan(&n); qerr != nil {
		t.Fatal(qerr)
	}
	return err, n == 1
}

func TestApplyRemovesTheJobOfTheReReadSession(t *testing.T) {
	r := &fakeRemover{}
	if err, done := applyRemoval(t, paidRemovalSession, r); err != nil || !done {
		t.Fatalf("err=%v processed=%v", err, done)
	}
	want := Removal{SessionID: "cs_r", PaymentIntentID: "pi_r", JobID: 77, AmountCents: 10000, PayerEmail: "hr@acme.example"}
	if len(r.got) != 1 || r.got[0] != want {
		t.Fatalf("removed %+v, want %+v", r.got, want)
	}
}

func TestApplyDoesNotRemoveForAnUnpaidOrForeignSession(t *testing.T) {
	for name, body := range map[string]string{
		"unpaid":   strings.Replace(paidRemovalSession, `"paid"`, `"unpaid"`, 1),
		"topup":    strings.Replace(paidRemovalSession, `"job_removal"`, `"sponsored_topup"`, 1),
		"no job":   strings.Replace(paidRemovalSession, `"job_id":"77"`, `"job_id":""`, 1),
		"currency": strings.Replace(paidRemovalSession, `"usd"`, `"eur"`, 1),
	} {
		r := &fakeRemover{}
		if err, done := applyRemoval(t, body, r); err != nil || !done || len(r.got) != 0 {
			t.Errorf("%s: err=%v processed=%v removed=%v", name, err, done, r.got)
		}
	}
}

func TestApplyWithoutARemoverLeavesTheRemovalForLater(t *testing.T) {
	if err, done := applyRemoval(t, paidRemovalSession, nil); err == nil || done {
		t.Fatalf("err=%v processed=%v", err, done)
	}
}

// A removal that fails is not stamped: the same event applies on the retry.
func TestApplyRetriesAFailedRemoval(t *testing.T) {
	s, pool := newService(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(paidRemovalSession)) })
	r := &fakeRemover{err: errors.New("db down")}
	s.SetJobRemover(r)
	ev := Event{ID: "evt_rm", Type: "checkout.session.completed", Payload: []byte(
		`{"id":"cs_r","object":"checkout.session","metadata":{"kind":"job_removal"}}`)}
	rowID, _, err := s.Record(context.Background(), ev)
	if err != nil {
		t.Fatal(err)
	}
	processed := func() bool {
		var n int
		if err := pool.QueryRow(context.Background(),
			`SELECT count(*) FROM billing_events WHERE id = $1 AND processed_at IS NOT NULL`, rowID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n == 1
	}
	if err := s.Apply(context.Background(), rowID, ev); !errors.Is(err, r.err) || processed() {
		t.Fatalf("first apply: err=%v processed=%v", err, processed())
	}
	r.err = nil
	if err := s.Apply(context.Background(), rowID, ev); err != nil || !processed() || len(r.got) != 2 {
		t.Fatalf("retry: err=%v processed=%v calls=%d", err, processed(), len(r.got))
	}
}
