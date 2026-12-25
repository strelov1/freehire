package main

import (
	"fmt"

	"github.com/strelov1/freehire/internal/ingest/sources"
)

// regioner is the opt-in capability of a prober that can probe a data-residency region's
// boards (Lever EU, MokaHR r1). Such a region is a separate set of boards on separate hosts,
// so a board found there must be probed there and stored with its region, and a slug in one
// region says nothing about the same slug in another.
type regioner interface {
	// inRegion returns the prober for region's boards, or false for a region the platform
	// does not have.
	inRegion(region string) (prober, bool)
}

// proberInRegion returns p for a default-region run, or its regional prober for -region.
func proberInRegion(provider string, p prober, region string) (prober, error) {
	if region == "" {
		return p, nil
	}
	r, ok := p.(regioner)
	if !ok {
		return nil, fmt.Errorf("%s has no regional boards to probe", provider)
	}
	q, ok := r.inRegion(region)
	if !ok {
		return nil, fmt.Errorf("%s has no region %q", provider, region)
	}
	return q, nil
}

// boardsInRegion is the catalogue's board ids in one region: the set a regional run dedups
// against. A default-region run sees the default region only, so a regional namesake does not
// hide a default-region board, nor the other way round.
func boardsInRegion(entries []sources.CompanyEntry, region string) map[string]bool {
	existing := make(map[string]bool, len(entries))
	for _, e := range entries {
		if e.Region == region {
			existing[e.Board] = true
		}
	}
	return existing
}
