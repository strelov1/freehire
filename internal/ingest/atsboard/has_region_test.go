package atsboard

import "testing"

func TestHasRegionKnowsOnlyTheRegionalAPIs(t *testing.T) {
	for _, tc := range []struct {
		provider, region string
		want             bool
	}{
		{"lever", "eu", true},
		{"mokahr", "r1", true},
		{"lever", "r1", false},
		{"mokahr", "eu", false},
		{"taleo", "eu", false},
		{"lever", "", false},
	} {
		if got := HasRegion(tc.provider, tc.region); got != tc.want {
			t.Errorf("HasRegion(%q, %q) = %t, want %t", tc.provider, tc.region, got, tc.want)
		}
	}
}
