package catalogstats

import (
	"testing"

	"github.com/strelov1/freehire/internal/ingest/sources"
)

// A source is an entry on the page, not an adapter: WhatJobs' per-country adapters are one
// entry, so the count must be narrower than the registry, and a regional name in the
// snapshot must not add a second WhatJobs.
func TestReachCountsASourceFamilyOnce(t *testing.T) {
	registryOnly, _ := Reach(nil)

	if adapters := len(sources.Taxonomy()); registryOnly >= adapters {
		t.Errorf("Reach sources = %d against %d adapters — WhatJobs' per-country adapters "+
			"are being counted one by one, but /sources lists them as one source", registryOnly, adapters)
	}
	if withRegional, _ := Reach([]string{"whatjobs-de", "greenhouse"}); withRegional != registryOnly {
		t.Errorf("Reach sources = %d with a regional and a registered name in the snapshot, want %d — "+
			"neither is a new entry on /sources", withRegional, registryOnly)
	}
}

// Telegram carries postings without being a crawl adapter, so only the stored snapshot
// names it; /sources lists it, and the published count must include it.
func TestReachCountsASourceWithPostingsButNoAdapter(t *testing.T) {
	registryOnly, atsRegistryOnly := Reach(nil)

	sourceCount, atsPlatforms := Reach([]string{"telegram"})

	if sourceCount != registryOnly+1 {
		t.Errorf("Reach sources = %d with telegram in the snapshot, want %d", sourceCount, registryOnly+1)
	}
	if atsPlatforms != atsRegistryOnly {
		t.Errorf("Reach ATS platforms = %d, want %d — a community channel is not an ATS", atsPlatforms, atsRegistryOnly)
	}
}

// Named sources, so a predicate that drifts fails with a reason rather than a number.
// sitemapldjson is the case the old registry predicate got wrong: it is addressed by a
// board id and is no aggregator, yet its board can be any site, and /sources files it
// under other sources.
func TestReachCountsOnlyATSKindAsATSPlatforms(t *testing.T) {
	registry := sources.Taxonomy()
	for _, tc := range []struct {
		source  string
		wantATS bool
		because string
	}{
		{"greenhouse", true, "a multi-tenant ATS addressed by a board id"},
		{"adzuna", false, "an aggregator republishing many companies' postings"},
		{"amazon", false, "a single company's own careers feed"},
		{"sitemapldjson", false, "a generic adapter whose board can be any site"},
	} {
		if _, ok := registry[tc.source]; !ok {
			t.Fatalf("%s is not in the taxonomy; pick another example of %s", tc.source, tc.because)
		}
		if isATS := sources.ProviderKind(registry, tc.source) == sources.KindATS; isATS != tc.wantATS {
			t.Errorf("%s counted as an ATS platform = %v, want %v — it is %s", tc.source, isATS, tc.wantATS, tc.because)
		}
	}

	sourceCount, atsPlatforms := Reach(nil)
	if atsPlatforms <= 0 || atsPlatforms >= sourceCount {
		t.Errorf("Reach = %d sources, %d ATS platforms — want a positive ATS count narrower than "+
			"the sources, since aggregators and company feeds are sources too", sourceCount, atsPlatforms)
	}
}
