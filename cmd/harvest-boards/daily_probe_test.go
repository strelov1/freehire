package main

import (
	"context"
	"testing"
	"time"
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
