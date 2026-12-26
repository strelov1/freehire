package location

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestParse_ReadsALongLineToItsLimit(t *testing.T) {
	// Every offset of the cut inside a name: "Nigeria" must never be read as "Niger".
	for pad := range len("Nigeria, ") {
		line := strings.Repeat(" ", pad) + strings.Repeat("Nigeria, ", maxLine/4)
		if got := Parse(line).Countries; !slices.Equal(got, []string{"ng"}) {
			t.Fatalf("a long line of Nigeria, shifted by %d: countries = %v, want [ng]", pad, got)
		}
	}
	if got := Parse(strings.Repeat(" ", maxLine-len("Niger")) + "Nigeria").Countries; len(got) != 0 {
		t.Errorf("a name cut by the limit was read as %v", got)
	}
	// A megabyte of codes, which the rules compare with each other: the limit keeps the time to
	// milliseconds, so the bound here is far from it.
	start := time.Now()
	Parse(strings.Repeat("US-CA-,", 1<<20/7))
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("reading a one-megabyte line took %s", took)
	}
}

func TestParse_ReadsEveryStoreOfAChain(t *testing.T) {
	// A German chain writes all its stores into one line of 13,000 bytes. The large city that places the
	// small towns of the list may be its last entry.
	line := strings.Repeat("Augustusburg, Filiale 1922, Marienberger Str. 46; ", 255) + "Stuttgart, Filiale 1, Hauptstr. 1"
	if got := Parse(line).Cities; !slices.Equal(got, []string{"Augustusburg", "Stuttgart"}) {
		t.Errorf("cities of a line of %d bytes = %v, want both", len(line), got)
	}
}
