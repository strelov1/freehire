package availability

import (
	"testing"
	"time"
)

func TestZoneTakesOnlyPlaces(t *testing.T) {
	for name, want := range map[string]bool{
		"UTC": true, "Europe/Berlin": true, "America/Argentina/Buenos_Aires": true,
		"": false, "Local": false, "EST": false, "Factory": false, "Europe/Atlantis": false,
	} {
		if loc, ok := Zone(name); ok != want || (ok && loc.String() != name) {
			t.Errorf("Zone(%q) = %v, %v; want ok %v", name, loc, ok, want)
		}
		if got := ValidZone(name); got != want {
			t.Errorf("ValidZone(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestWhenSpeaksTheReadersZone(t *testing.T) {
	start := time.Date(2026, time.June, 1, 22, 30, 0, 0, time.UTC)
	end := start.Add(45 * time.Minute)
	for zone, want := range map[string]string{
		"Europe/Berlin": "Tuesday 2 June 2026, 00:30 – 01:15 (Europe/Berlin)",
		"":              "Monday 1 June 2026, 22:30 – 23:15 (UTC)",
		"Local":         "Monday 1 June 2026, 22:30 – 23:15 (UTC)",
	} {
		if got := When(start, end, zone); got != want {
			t.Errorf("When(zone %q) = %q, want %q", zone, got, want)
		}
	}
}
