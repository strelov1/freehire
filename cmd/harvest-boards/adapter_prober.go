package main

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/strelov1/freehire/internal/ingest/atsboard"
	"github.com/strelov1/freehire/internal/ingest/sources"
)

// proberFor resolves the prober for a provider: the bespoke one when probers names it, else
// the provider's own source adapter run as a probe.
//
// The fallback exists because probers is hand-maintained and lags internal/ingest/sources: a
// platform missing from it is one whose boards nobody can propose, not one we cannot crawl. A
// bespoke prober still wins (one cheap request instead of a full crawl, and on some platforms
// the employer name that powers the corroboration gate).
//
// The fallback does not inherit -pace or the refusal counter: the adapter carries its own
// sources.Client, bypassing the run's paced, counting client.
func proberFor(provider string) (prober, bool) {
	if p, ok := probers[provider]; ok {
		return p, true
	}
	reg := adapterRegistry()
	src, ok := reg[provider]
	if !ok || !slices.Contains(sources.BoardKeyedProviders(reg), provider) {
		return nil, false
	}
	return adapterProber{provider: provider, newSource: func() sources.Source { return src }}, true
}

// adapterRegistry builds the source registry once and shares it across probes, which is how
// cmd/ingest uses it too — the adapters hold a concurrency-safe client and no per-crawl state.
// It carries the egress cmd/ingest wires (proxy, then the Scrapling tier, in that order): an
// adapter probe is a crawl, and a platform that refuses the crawl host's own IP refuses its
// probe too, so a plain-client probe would fail every candidate the crawl itself can read.
// Both steps are no-ops without their environment, which leaves the registry as it was.
func adapterRegistry() map[string]sources.Source {
	reg, err := adapterRegistryOnce()
	if err != nil {
		panic(err) // checkAdapterEgress has already refused this configuration at startup
	}
	return reg
}

var adapterRegistryOnce = sync.OnceValues(buildAdapterRegistry)

func buildAdapterRegistry() (map[string]sources.Source, error) {
	reg := sources.All(sources.NewClient())
	if err := sources.ApplyProxyEgress(reg); err != nil {
		return nil, err
	}
	if err := sources.ApplyScraplingEgress(reg); err != nil {
		return nil, err
	}
	return reg, nil
}

// checkAdapterEgress fails the run up front on a set-but-unusable proxy or Scrapling
// configuration, as cmd/ingest does, rather than panicking on the first adapter probe.
func checkAdapterEgress() error {
	_, err := adapterRegistryOnce()
	return err
}

// adapterProber validates a board by running the real source adapter and counting the
// postings it returns. It suits platforms (Taleo, Cornerstone) whose crawl is too stateful to
// reimplement as a one-shot probe. These adapters expose no cheap employer name, so the empty
// name falls back to the seed-supplied company.
//
// A fetch error is returned so probeAll counts it as a probe failure: an adapter error is as
// likely a dead platform or broken adapter as a dead board, and "0 postings" would hide that.
type adapterProber struct {
	provider  string
	region    string
	newSource func() sources.Source
}

// inRegion probes the boards of a data-residency region (MokaHR's r1) through the adapter,
// which picks the region's host from the entry. Only a region the adapter reads is accepted:
// most adapters ignore the entry's region, so they would probe the default board under it.
func (a adapterProber) inRegion(region string) (prober, bool) {
	a.region = region
	return a, atsboard.HasRegion(a.provider, region)
}

func (a adapterProber) probe(ctx context.Context, c httpClient, board string) (string, int, error) {
	return a.probeSeeded(ctx, c, board, "")
}

// probeSeeded runs the adapter with the company the seed names for the board. The entry must
// carry SOME company: several adapters (hrmanager, tencent) take the employer from the
// catalogue row and drop every posting when it is empty, so a company-less probe reads every
// live board as empty. With no seed company the board id stands in, as in chooseCompany.
func (a adapterProber) probeSeeded(ctx context.Context, _ httpClient, board, company string) (string, int, error) {
	if company == "" {
		company = board
	}
	e := sources.CompanyEntry{Provider: a.provider, Board: board, Region: a.region, Company: company}
	src := a.newSource()
	// A hydrating adapter is asked for its listing alone: every posting reads as already held,
	// so the probe skips detail requests whose bodies it would throw away.
	var (
		jobs []sources.Job
		err  error
	)
	if hs, ok := src.(sources.HydratingSource); ok {
		jobs, err = hs.FetchNew(ctx, e, func(string) bool { return true })
	} else {
		jobs, err = src.Fetch(ctx, e)
	}
	// ErrBoardGone is the platform's own "no such board", the answer every bespoke prober
	// reads as absent; it is a skip, where any other adapter error is a probe failure.
	if errors.Is(err, sources.ErrBoardGone) {
		return "", 0, nil
	}
	if err != nil {
		return "", 0, err
	}
	return "", len(jobs), nil
}
