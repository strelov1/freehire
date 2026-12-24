package main

import (
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/ingest/sources"
)

// -rotating is asked for on purpose, so a missing or broken gateway must stop the run rather
// than fall back to the egress that was feeding the ban.
func TestEgressForRotatingRefusesAMissingOrBrokenGateway(t *testing.T) {
	t.Setenv("SOURCES_ROTATING_PROXY_URL", "")
	if _, err := egressFor("workable", true); err == nil {
		t.Fatal("egressFor with no gateway: want an error, got nil")
	}
	t.Setenv("SOURCES_ROTATING_PROXY_URL", "http://user:sup3rsecret@proxy.example:80/\x7f")
	_, err := egressFor("workable", true)
	if err == nil {
		t.Fatal("egressFor with an unparseable gateway: want an error, got nil")
	}
	if strings.Contains(err.Error(), "sup3rsecret") {
		t.Fatalf("error leaks the proxy credential: %v", err)
	}
}

func TestEgressForRotatingBuildsAClientFromTheGateway(t *testing.T) {
	t.Setenv("SOURCES_ROTATING_PROXY_URL", "http://user-rotate:pass@p.example:80")
	if c, err := egressFor("workable", true); err != nil || c == nil {
		t.Fatalf("egressFor = (%v, %v), want a client", c, err)
	}
}

// A prober that probes through a client of its own never reaches the rotating egress; -rotating
// must refuse it rather than let the run look rotated.
func TestWithProberClientRefusesRotatingForAProberWithItsOwnClient(t *testing.T) {
	for name, p := range map[string]prober{
		"pandapelatam": pandapeLatamProber,
		"hireclick":    hireclickProber{client: sources.NewLongTimeoutClient()},
		"pageup":       pageupProber{},
		"profession":   newProfessionProber(),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := withProberClient(p, nil, true); err == nil {
				t.Fatal("withProberClient(-rotating) = nil error, want a refusal")
			}
			if c, err := withProberClient(p, nil, false); err != nil || c == nil {
				t.Fatalf("withProberClient(no -rotating) = (%v, %v), want the prober's own client", c, err)
			}
		})
	}
}
