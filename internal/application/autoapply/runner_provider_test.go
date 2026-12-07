package autoapply

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/strelov1/freehire/internal/platform/browseruse"
)

func billingErr() error {
	return fmt.Errorf("browser-use: create run: %w", &browseruse.APIError{
		StatusCode: http.StatusPaymentRequired, Op: "POST /runs",
		Body: `{"detail":"Insufficient balance: your credits are used up"}`,
	})
}

// Two 402s used to spend two of MaxAttempts on each of three entries and dead-letter the
// queue against one empty provider balance (#5339). Now nothing is charged and the rest of
// the wave is put back without calling the sidecar again.
func TestRunDefersAProviderBillingFailureWithoutSpendingAttempts(t *testing.T) {
	store := &fakeStore{waves: [][]Claimed{
		{{QueueID: 1, UserID: 10, JobID: 100}, {QueueID: 2, UserID: 10, JobID: 101}, {QueueID: 3, UserID: 10, JobID: 102}},
	}}
	answers := &fakeAnswers{answers: map[string]string{"email": "ada@example.com"}}
	sidecar := &fakeSidecar{err: billingErr()}

	stats, err := Run(context.Background(), store, answers, sidecar, opts())
	if err != nil {
		t.Fatal(err)
	}
	if sidecar.calls != 1 {
		t.Errorf("sidecar calls = %d, want 1: after the first refusal the wave is put back untouched", sidecar.calls)
	}
	if len(store.failed) != 0 || len(store.uncertain) != 0 || len(store.parked) != 0 {
		t.Errorf("store writes = failed %v uncertain %v parked %v, want none: a deferred attempt writes nothing", store.failed, store.uncertain, store.parked)
	}
	if stats.Deferred != 3 || stats.Failed != 0 || stats.DeadLettered != 0 {
		t.Errorf("stats = %+v, want Deferred 3, Failed 0, DeadLettered 0", stats)
	}
	if !stats.Degraded() {
		t.Error("Degraded = false, want true: an out-of-credit provider is the one service-health signal the run must raise")
	}
}

// The provider is back on the next run: the same rows (claimable again once their lease
// expired) are attempted and submit. Nothing was parked or marked, so nothing needs re-arming.
func TestRunResumesOnceTheProviderRecovers(t *testing.T) {
	answers := &fakeAnswers{answers: map[string]string{"email": "ada@example.com"}}
	sidecar := &fakeSidecar{err: billingErr()}
	store := &fakeStore{waves: [][]Claimed{{{QueueID: 1, UserID: 10, JobID: 100}}}}

	if _, err := Run(context.Background(), store, answers, sidecar, opts()); err != nil {
		t.Fatal(err)
	}

	// The next run claims the same row back: the deferred one wrote nothing, so the lease
	// expiring is all it took.
	sidecar.err, sidecar.result = nil, SidecarResult{Status: StatusApplied}
	next := &fakeStore{waves: [][]Claimed{{{QueueID: 1, UserID: 10, JobID: 100}}}}
	stats, err := Run(context.Background(), next, answers, sidecar, opts())
	if err != nil {
		t.Fatal(err)
	}
	if stats.Applied != 1 || stats.Deferred != 0 {
		t.Errorf("second run stats = %+v, want Applied 1, Deferred 0", stats)
	}
	if len(next.submitted) != 1 || len(next.failed) != 0 || len(store.failed) != 0 {
		t.Errorf("stores: submitted %v failed %v/%v, want [1] and none", next.submitted, store.failed, next.failed)
	}
	if stats.Degraded() {
		t.Error("recovered run must not be Degraded")
	}
}

// A 500 or a transport error is about this attempt's own luck: it still spends the budget.
func TestRunStillFailsAnOrdinaryProviderError(t *testing.T) {
	store := &fakeStore{waves: [][]Claimed{{{QueueID: 1, UserID: 10, JobID: 100}, {QueueID: 2, UserID: 10, JobID: 101}}}}
	answers := &fakeAnswers{answers: map[string]string{}}
	sidecar := &fakeSidecar{err: fmt.Errorf("browser-use: create run: %w", &browseruse.APIError{
		StatusCode: http.StatusInternalServerError, Op: "POST /runs", Body: "boom",
	})}

	stats, err := Run(context.Background(), store, answers, sidecar, opts())
	if err != nil {
		t.Fatal(err)
	}
	if sidecar.calls != 2 {
		t.Errorf("sidecar calls = %d, want 2: an ordinary error must not stop the wave", sidecar.calls)
	}
	if len(store.failed) != 2 {
		t.Errorf("Store.Fail calls = %v, want both entries charged", store.failed)
	}
	if stats.Deferred != 0 {
		t.Errorf("Deferred = %d, want 0", stats.Deferred)
	}
}

// The distinction the issue asks for: a failure AFTER a run was created arrives as
// StatusUnconfirmed with a nil error, and keeps dead-lettering — never deferred, never retried.
func TestRunDoesNotDeferAFailureAfterARunWasCreated(t *testing.T) {
	store := &fakeStore{waves: [][]Claimed{{{QueueID: 1, UserID: 10, JobID: 100}}}}
	answers := &fakeAnswers{answers: map[string]string{}}
	sidecar := &fakeSidecar{result: SidecarResult{Status: StatusUnconfirmed}}

	stats, err := Run(context.Background(), store, answers, sidecar, opts())
	if err != nil {
		t.Fatal(err)
	}
	if len(store.uncertain) != 1 || len(store.failed) != 0 {
		t.Errorf("store writes = uncertain %v failed %v, want one uncertain dead letter and no Fail", store.uncertain, store.failed)
	}
	if stats.DeadLettered != 1 || stats.Deferred != 0 {
		t.Errorf("stats = %+v, want DeadLettered 1, Deferred 0", stats)
	}
}

// The classification must survive the wrapping atsapply adds, and must not match a typed
// error that is about the request (403 Zero Data Retention) or an untyped error.
func TestIsUnavailableClassification(t *testing.T) {
	wrapped := fmt.Errorf("browser-use: create run: %w", &browseruse.APIError{StatusCode: http.StatusPaymentRequired})
	if !browseruse.IsUnavailable(wrapped) {
		t.Error("wrapped 402: want unavailable")
	}
	for _, code := range []int{http.StatusTooManyRequests, http.StatusServiceUnavailable} {
		if !browseruse.IsUnavailable(&browseruse.APIError{StatusCode: code}) {
			t.Errorf("status %d: want unavailable", code)
		}
	}
	for _, err := range []error{
		errors.New("browseruse: POST /runs: status 402"),
		&browseruse.APIError{StatusCode: http.StatusForbidden},
		&browseruse.APIError{StatusCode: http.StatusInternalServerError},
		fmt.Errorf("x: %w", errors.New("dial tcp: connection refused")),
	} {
		if browseruse.IsUnavailable(err) {
			t.Errorf("%v: want NOT unavailable", err)
		}
	}
}

// Once the provider has refused, Run must stop claiming: a further wave would only lease rows
// for the whole lease window against a dependency that just said no. The wave already claimed
// still finishes.
func TestRunStopsClaimingOnceTheProviderRefused(t *testing.T) {
	store := &fakeStore{waves: [][]Claimed{
		{{QueueID: 1, UserID: 10, JobID: 100}},
		{{QueueID: 2, UserID: 10, JobID: 101}},
		{{QueueID: 3, UserID: 10, JobID: 102}},
	}}
	answers := &fakeAnswers{answers: map[string]string{}}
	sidecar := &fakeSidecar{err: billingErr()}

	stats, err := Run(context.Background(), store, answers, sidecar, opts())
	if err != nil {
		t.Fatal(err)
	}
	// Only the first, real claim reaches the store: the stop is the wrapper's empty batch, not
	// a second claim (the fake's own empty-after-waves would have hidden the difference).
	if store.calls != 1 {
		t.Errorf("Store.Claim calls = %d, want 1: no claim after the refusal", store.calls)
	}
	if sidecar.calls != 1 {
		t.Errorf("sidecar calls = %d, want 1", sidecar.calls)
	}
	if stats.Deferred != 1 || stats.Failed != 0 || stats.DeadLettered != 0 {
		t.Errorf("stats = %+v, want Deferred 1 (only the claimed wave), nothing failed", stats)
	}
}
