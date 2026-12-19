// Package catalogstats owns the public catalogue-scale figures: how many open postings
// the catalogue holds, from how many companies, across how many platforms and channels.
//
// The figures are computed once by a scheduled worker and published as one Snapshot, so
// every surface that quotes catalogue scale quotes the same numbers. That is the point
// of the package: before it, /about and /open each took their own estimate at their own
// moment, and could disagree.
//
// The exact counts are catalogue-wide, so computing one is a sequential scan. It runs in
// the worker and never on a request path — see Load, which reads the published snapshot
// and degrades to an approximation rather than ever recomputing.
package catalogstats

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/ingest/sourcestats"
	"github.com/strelov1/freehire/internal/platform/db"
)

// Snapshot is the catalogue's scale at one instant.
type Snapshot struct {
	// OpenJobs and Companies are exact counts over the set the public listings
	// paginate: open, not duplicate-suppressed, not private.
	OpenJobs  int64 `json:"open_jobs"`
	Companies int64 `json:"companies"`

	// UniqueOpenJobs is the de-duplicated count Meilisearch's search index actually
	// holds — what /jobs itself would show for an unfiltered query. OpenJobs above is
	// deliberately NOT this: it is the wider "how big is the raw catalogue" figure,
	// counting every open posting including reposts across boards. Passed in rather
	// than derived here, like TelegramChannels below: it comes from a live Meilisearch
	// call the worker makes once, not from ExactCounter, and reaching for it in
	// Compute would put an unrelated dependency behind this function.
	UniqueOpenJobs int64 `json:"unique_open_jobs"`

	// Sources, ATSPlatforms and TelegramChannels describe reach rather than contents:
	// what the crawler can read, whether or not each currently holds an open posting.
	//
	// Sources is every source /sources lists; ATSPlatforms is the ATS subset of them (see
	// Reach). Both are published because they answer different questions — "how much of
	// the market can you see" and "how many hiring systems do you speak" — and because
	// quoting the wider number under the narrower label is the mistake this replaces.
	Sources          int `json:"sources"`
	ATSPlatforms     int `json:"ats_platforms"`
	TelegramChannels int `json:"telegram_channels"`

	ComputedAt time.Time `json:"computed_at"`
}

// ExactCounter reads what Compute measures from the database: the exact catalogue totals,
// and the per-source snapshot whose names Reach counts. Named narrowly so the dependency
// says so: *db.Queries satisfies it, and nothing else about the query layer is reachable
// from here.
type ExactCounter interface {
	CountCatalogueScale(ctx context.Context) (db.CountCatalogueScaleRow, error)
	ListSourceStats(ctx context.Context) ([]db.ListSourceStatsRow, error)
}

// Compute measures the catalogue now.
//
// The exact counts are a full scan, so this belongs in the scheduled worker and nowhere
// near a request. Load is the read path.
//
// telegramChannels and uniqueOpenJobs are passed in rather than read here: neither is
// part of the catalogue this measures — one is Meilisearch's channel config, the other
// its index size — and reaching for either would put an unrelated query behind Compute.
//
// The per-source snapshot is read as it stands: cmd/rollup-stats publishes this before it
// rebuilds that one, so a source first seen in today's scan is counted from the next run.
func Compute(ctx context.Context, counts ExactCounter, telegramChannels int, uniqueOpenJobs int64) (Snapshot, error) {
	exact, err := counts.CountCatalogueScale(ctx)
	if err != nil {
		return Snapshot{}, fmt.Errorf("catalogstats: counting catalogue scale: %w", err)
	}
	stats, err := counts.ListSourceStats(ctx)
	if err != nil {
		return Snapshot{}, fmt.Errorf("catalogstats: reading the per-source snapshot: %w", err)
	}
	snapshotSources := make([]string, len(stats))
	for i, row := range stats {
		snapshotSources[i] = row.Source
	}
	sourceCount, atsPlatforms := Reach(snapshotSources)

	return Snapshot{
		OpenJobs:         exact.OpenJobs,
		Companies:        exact.Companies,
		UniqueOpenJobs:   uniqueOpenJobs,
		Sources:          sourceCount,
		ATSPlatforms:     atsPlatforms,
		TelegramChannels: telegramChannels,
		ComputedAt:       time.Now().UTC(),
	}, nil
}

// Reach counts the sources the catalogue lists and the ATS platforms among them, the way
// /sources lists them: sourceCount is the number of entries GET /api/v1/sources returns
// (sourcestats.Listed), atsPlatforms the entries of kind ATS. Counting the page's entries
// rather than the adapters behind them is what makes either figure checkable: WhatJobs
// runs one adapter per country and is one source there, and Telegram is a source with no
// adapter at all.
//
// The ATS predicate is the page's own, sources.ProviderKind, so an aggregator (many
// companies' postings) and a single company's careers feed are not counted, and neither is
// a generic adapter whose board can be any site (sitemapldjson), which the page files
// under other sources.
//
// snapshotSources is the source names of the stored per-source snapshot: the sources with
// postings but no crawl adapter come only from there. Without it the count is the
// registry's share alone. The registry is the taxonomy, which carries no transport, so
// this is pure in-process work — no network, no credentials, and the same answer on every
// host.
func Reach(snapshotSources []string) (sourceCount, atsPlatforms int) {
	registry := sources.Taxonomy()
	listed := sourcestats.Listed(slices.Collect(maps.Keys(registry)), snapshotSources)
	for _, name := range listed {
		if sources.ProviderKind(registry, name) == sources.KindATS {
			atsPlatforms++
		}
	}
	return len(listed), atsPlatforms
}
