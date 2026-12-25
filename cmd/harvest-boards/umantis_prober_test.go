package main

import (
	"context"
	"testing"
)

// The Umantis prober reads the first listing page only. That page is not the board's whole
// posting set, so a posting absent from it is not evidence of absence, and the prober must
// not implement idProber (see its comment) — the same rule SmartRecruiters and Teamtailor obey.
func TestUmantisProberReadsOnePageAndIsNotAnIDProber(t *testing.T) {
	if _, ok := probers["umantis"].(idProber); ok {
		t.Fatal("a one-page prober must not report posting ids; a later page would read as a wrong board")
	}
	c := fakeGetter{"https://jobs.example.com/Jobs/All": `<a href="/Vacancies/1/Description/2">A</a><a href="/Vacancies/1/Description/3">A again</a>` +
		`<a href="https://jobs.example.com/Vacancies/2/Description/2">B, same host spelled absolutely</a>` +
		`<a href="https://other.example/Vacancies/3/Description/2">Another tenant's posting</a>` +
		`<a href="/Vacancies/4/Application/CheckLogin/2">An apply link</a>`}
	_, count, err := umantisProber{}.probe(context.Background(), c, "jobs.example.com")
	if err != nil || count != 2 {
		t.Fatalf("count=%d err=%v, want 2 distinct vacancies on the board's own host", count, err)
	}
	for _, bad := range []string{"", "a/b", "a?b", "a b"} {
		_, _, badErr := umantisProber{}.probe(context.Background(), c, bad)
		if badErr == nil {
			t.Errorf("board %q: want an error, not a probe", bad)
		}
	}
}
