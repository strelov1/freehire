package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"golang.org/x/time/rate"
)

type deadlineProber struct{}

func (deadlineProber) probe(ctx context.Context, _ httpClient, board string) (string, int, error) {
	if board == "slow" {
		<-ctx.Done()
		return "", 0, ctx.Err()
	}
	return "Fast", 1, nil
}

func TestProbeDeadlineKeepsSuccessfulBoards(t *testing.T) {
	kept, failed, mismatches := probeAll(context.Background(), nil, deadlineProber{}, []string{"slow", "fast"}, nil, 2, 10*time.Millisecond)
	if len(kept) != 1 || kept[0].Board != "fast" || failed != 1 || mismatches != 0 {
		t.Fatalf("kept=%v failed=%d mismatches=%d", kept, failed, mismatches)
	}
}

func TestUmantisProbeOnlyNeedsFirstListing(t *testing.T) {
	c := fakeGetter{"https://recruitingapp-1.umantis.com/Jobs/All": `<a href="/Vacancies/123/Description/2">Engineer</a><a href="/Vacancies/123/Description/3">Duplicate language</a><a href="https://another.example/Vacancies/456/Description/2">Other board</a><a href="/Jobs/All?page=2">Next</a>`}
	p, ok := proberFor("umantis")
	if !ok {
		t.Fatal("Umantis not registered")
	}
	_, count, err := p.probe(context.Background(), c, "recruitingapp-1.umantis.com")
	if err != nil || count != 1 {
		t.Fatalf("count=%d err=%v", count, err)
	}
}

// slowIDProber answers the liveness probe at once and then spends the whole deadline on the
// expected-posting check.
type slowIDProber struct{}

func (slowIDProber) probe(context.Context, httpClient, string) (string, int, error) {
	return "", 3, nil
}

func (slowIDProber) postingIDs(ctx context.Context, _ httpClient, _ string) ([]string, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

// An identity check cut off by the deadline is a failed probe: a timed-out posting check
// must not fall back to accepting the board.
func TestProbeDeadlineDuringIdentityCheckFails(t *testing.T) {
	expected := map[string]expectation{"acme": {postingID: "42"}}
	kept, failed, mismatches := probeAll(context.Background(), nil, slowIDProber{}, []string{"acme"}, expected, 1, 10*time.Millisecond)
	if len(kept) != 0 || failed != 1 || mismatches != 0 {
		t.Fatalf("kept=%v failed=%d mismatches=%d, want the board failed", kept, failed, mismatches)
	}
}

// The Umantis probe keeps the crawl's provider-wide pace for listing pages: its tenants share an origin.
func TestUmantisProbeIsRateCapped(t *testing.T) {
	p, _ := proberFor("umantis")
	if got := effectivePace(p, 0); got != 4 {
		t.Fatalf("effectivePace = %v, want 4 requests a second", got)
	}
}

// A limiter refuses a request whose deadline comes before its next slot without cancelling
// the context. That refusal must read as a deadline, not as an ordinary failure.
func TestPaceCallReportsAnUnmeetableSlotAsDeadline(t *testing.T) {
	limiter := rate.NewLimiter(0.5, 1)
	limiter.Allow() // the one token is gone; the next comes in two seconds
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	err := paceCall(ctx, limiter, func() error { t.Fatal("probe ran without admission"); return nil })
	if !errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
		t.Fatalf("err = %v, ctx.Err() = %v; want DeadlineExceeded with the context still live", err, ctx.Err())
	}
}

// pacedIDProber answers liveness at once, then its posting listing is refused by a paced
// client that cannot fit it before the deadline.
type pacedIDProber struct{ limiter *rate.Limiter }

func (pacedIDProber) probe(context.Context, httpClient, string) (string, int, error) {
	return "", 3, nil
}

func (p pacedIDProber) postingIDs(ctx context.Context, _ httpClient, _ string) ([]string, error) {
	return paceGated(ctx, p.limiter, func() ([]string, error) { return []string{"other"}, nil })
}

// The paced refusal fails the probe instead of falling back to the (absent) name check,
// which would otherwise accept a board whose listing was never read.
func TestPacedIdentityRefusalFailsTheProbe(t *testing.T) {
	limiter := rate.NewLimiter(0.5, 1)
	limiter.Allow()
	expected := map[string]expectation{"acme": {postingID: "42"}}
	kept, failed, mismatches := probeAll(context.Background(), nil, pacedIDProber{limiter}, []string{"acme"}, expected, 1, 200*time.Millisecond)
	if len(kept) != 0 || failed != 1 || mismatches != 0 {
		t.Fatalf("kept=%v failed=%d mismatches=%d, want the board failed", kept, failed, mismatches)
	}
}
