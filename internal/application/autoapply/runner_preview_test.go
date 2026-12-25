package autoapply

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakePreviewStore struct {
	waves [][]Claimed
	calls int

	setPreview    map[int64]ResolvedPreview
	setClaim      Claimed
	parkClaim     Claimed
	failClaim     Claimed
	setPreviewErr error

	parked  []int64
	parkErr error

	failed  []int64
	failMax int
	failErr error

	withdrawn   []int64
	withdrawErr error
}

func (f *fakePreviewStore) Withdraw(ctx context.Context, c Claimed, reason string) error {
	if f.withdrawErr != nil {
		return f.withdrawErr
	}
	f.withdrawn = append(f.withdrawn, c.QueueID)
	return nil
}

func (f *fakePreviewStore) ClaimForPreview(ctx context.Context, batch, leaseSeconds int) ([]Claimed, error) {
	f.calls++
	if f.calls > len(f.waves) {
		return nil, nil
	}
	return f.waves[f.calls-1], nil
}

func (f *fakePreviewStore) SetPreview(ctx context.Context, c Claimed, preview ResolvedPreview) error {
	if f.setPreviewErr != nil {
		return f.setPreviewErr
	}
	if f.setPreview == nil {
		f.setPreview = map[int64]ResolvedPreview{}
	}
	f.setPreview[c.QueueID] = preview
	f.setClaim = c
	return nil
}

func (f *fakePreviewStore) ParkPreview(ctx context.Context, c Claimed, reason string) error {
	if f.parkErr != nil {
		return f.parkErr
	}
	f.parked = append(f.parked, c.QueueID)
	f.parkClaim = c
	return nil
}

func (f *fakePreviewStore) FailPreview(ctx context.Context, c Claimed, errMsg string, maxAttempts int) (bool, error) {
	if f.failErr != nil {
		return false, f.failErr
	}
	f.failed = append(f.failed, c.QueueID)
	f.failClaim = c
	f.failMax = maxAttempts
	return len(f.failed) >= maxAttempts, nil
}

type fakePreviewSidecar struct {
	result    PreviewResult
	err       error
	callCount int
}

func (f *fakePreviewSidecar) Preview(ctx context.Context, c Claimed, answers map[string]string) (PreviewResult, error) {
	f.callCount++
	return f.result, f.err
}

func TestRunPreviews_ASuccessfulPreviewIsPersisted(t *testing.T) {
	claimedAt := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	store := &fakePreviewStore{waves: [][]Claimed{{{QueueID: 1, UserID: 10, JobID: 100, ClaimedAt: claimedAt}}}}
	preview := ResolvedPreview{Fields: []PreviewField{{Label: "First name", Value: "Ada"}}}
	sidecar := &fakePreviewSidecar{result: PreviewResult{Preview: preview}}

	stats, err := RunPreviews(context.Background(), store, &fakeAnswers{}, sidecar, RunOptions{BatchSize: 10, Concurrency: 1})
	if err != nil {
		t.Fatalf("RunPreviews: %v", err)
	}
	if stats.Resolved != 1 {
		t.Errorf("stats = %+v, want Resolved=1", stats)
	}
	if got := store.setPreview[1]; got.Fields[0].Value != "Ada" {
		t.Errorf("SetPreview persisted %+v, want the sidecar's own preview", got)
	}
	// The save is fenced on the claim, so the claim must reach it intact.
	if !store.setClaim.ClaimedAt.Equal(claimedAt) {
		t.Errorf("SetPreview got ClaimedAt %v, want the claim's own %v", store.setClaim.ClaimedAt, claimedAt)
	}
}

func TestRunPreviews_AParkedResultParksWithoutPersistingAPreview(t *testing.T) {
	claimedAt := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	store := &fakePreviewStore{waves: [][]Claimed{{{QueueID: 1, ClaimedAt: claimedAt}}}}
	sidecar := &fakePreviewSidecar{result: PreviewResult{Parked: true, Reason: "requires_captcha"}}

	stats, err := RunPreviews(context.Background(), store, &fakeAnswers{}, sidecar, RunOptions{BatchSize: 10, Concurrency: 1})
	if err != nil {
		t.Fatalf("RunPreviews: %v", err)
	}
	if stats.Parked != 1 {
		t.Errorf("stats = %+v, want Parked=1", stats)
	}
	if len(store.parked) != 1 || store.parked[0] != 1 {
		t.Errorf("parked = %v, want queue entry 1 parked", store.parked)
	}
	if !store.parkClaim.ClaimedAt.Equal(claimedAt) {
		t.Errorf("ParkPreview got ClaimedAt %v, want the claim's own %v", store.parkClaim.ClaimedAt, claimedAt)
	}
	if _, ok := store.setPreview[1]; ok {
		t.Errorf("SetPreview was called for a parked attempt, want it skipped entirely")
	}
}

func TestRunPreviews_ASidecarErrorIsTreatedAsATransientFailure(t *testing.T) {
	claimedAt := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	store := &fakePreviewStore{waves: [][]Claimed{{{QueueID: 1, ClaimedAt: claimedAt}}}}
	sidecar := &fakePreviewSidecar{err: errors.New("launch browser: no chrome binary")}

	stats, err := RunPreviews(context.Background(), store, &fakeAnswers{}, sidecar, RunOptions{BatchSize: 10, Concurrency: 1, MaxAttempts: 3})
	if err != nil {
		t.Fatalf("RunPreviews: %v", err)
	}
	if len(store.failed) != 1 || store.failed[0] != 1 {
		t.Errorf("failed = %v, want queue entry 1 recorded as a failure", store.failed)
	}
	if !store.failClaim.ClaimedAt.Equal(claimedAt) {
		t.Errorf("FailPreview got ClaimedAt %v, want the claim's own %v", store.failClaim.ClaimedAt, claimedAt)
	}
	if want := (PreviewStats{Failed: 1}); stats != want {
		t.Errorf("stats = %+v, want %+v", stats, want)
	}
}

// Same reading as TestRunReportsAnExhaustedAttemptAsDeadLettered, on the preview's own budget.
func TestRunPreviews_ReportsAnExhaustedPreviewAsDeadLettered(t *testing.T) {
	store := &fakePreviewStore{waves: [][]Claimed{{{QueueID: 1}}}}
	sidecar := &fakePreviewSidecar{err: errors.New("launch browser: no chrome binary")}

	stats, err := RunPreviews(context.Background(), store, &fakeAnswers{}, sidecar, RunOptions{BatchSize: 10, Concurrency: 1, MaxAttempts: 1})
	if err != nil {
		t.Fatalf("RunPreviews: %v", err)
	}
	if want := (PreviewStats{DeadLettered: 1}); stats != want {
		t.Errorf("stats = %+v, want %+v", stats, want)
	}
}

// Same reading as TestRunDoesNotRetryAnAttemptWhoseParkWriteFailed.
func TestRunPreviews_DoesNotRetryAnEntryWhoseParkWriteFailed(t *testing.T) {
	store := &fakePreviewStore{waves: [][]Claimed{{{QueueID: 1}}}, parkErr: errors.New("db unavailable")}
	sidecar := &fakePreviewSidecar{result: PreviewResult{Parked: true, Reason: "requires_captcha"}}

	stats, err := RunPreviews(context.Background(), store, &fakeAnswers{}, sidecar, RunOptions{BatchSize: 10, Concurrency: 1, MaxAttempts: 3})
	if err != nil {
		t.Fatalf("RunPreviews: %v", err)
	}
	if want := (PreviewStats{Parked: 1}); stats != want {
		t.Errorf("stats = %+v, want %+v", stats, want)
	}
	if len(store.failed) != 0 {
		t.Errorf("FailPreview calls = %v, want none", store.failed)
	}
}

func TestPreviewStatsDegraded(t *testing.T) {
	cases := []struct {
		name string
		s    PreviewStats
		want bool
	}{
		{"clean run", PreviewStats{Resolved: 5}, false},
		{"some parked, none failed", PreviewStats{Resolved: 3, Parked: 2}, false},
		{"a dead letter", PreviewStats{Resolved: 5, DeadLettered: 1}, true},
		{"failed everything", PreviewStats{Failed: 3}, true},
		// Withdrawing a closed posting is a healthy outcome, not a near-miss of total failure.
		{"withdrew one, another failed", PreviewStats{Withdrawn: 1, Failed: 1}, false},
		{"only withdrew", PreviewStats{Withdrawn: 2}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.s.Degraded(); got != c.want {
				t.Errorf("Degraded() = %v, want %v", got, c.want)
			}
		})
	}
}

// A posting the board reported closed withdraws an unreviewed entry too: otherwise the
// candidate is asked to review a CV for a job that no longer exists.
func TestRunPreviews_WithdrawsAClosedPosting(t *testing.T) {
	store := &fakePreviewStore{waves: [][]Claimed{{{QueueID: 41, UserID: 10, JobID: 100}}}}
	sidecar := &fakePreviewSidecar{result: PreviewResult{Parked: true, Reason: "posting_closed"}}

	stats, err := RunPreviews(context.Background(), store, &fakeAnswers{answers: map[string]string{}}, sidecar, opts())
	if err != nil {
		t.Fatal(err)
	}
	if len(store.withdrawn) != 1 || store.withdrawn[0] != 41 {
		t.Errorf("Store.Withdraw calls = %v, want [41]", store.withdrawn)
	}
	if len(store.parked) != 0 || store.setPreview != nil {
		t.Errorf("parked=%v setPreview=%v, want neither for a closed posting", store.parked, store.setPreview)
	}
	if stats.Degraded() {
		t.Errorf("stats = %+v, want not Degraded for a withdrawn attempt", stats)
	}
}
