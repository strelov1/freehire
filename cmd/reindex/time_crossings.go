package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/job/jobreality"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/pgconv"
	"github.com/strelov1/freehire/internal/search/search"
)

// timeCrossingsPass names this pass's row in marker_pass_cursors. Its value is the RFC 3339 instant
// the last run covered up to, not a company (migration 0241).
const timeCrossingsPass = "search-time-crossings"

// timeCrossingsOverlap is how far each run reaches back into the window the last one covered.
// The enqueue skips a job whose entry is already queued, and a drain wave holding that entry may have built
// its document just before the crossing, then deleted the entry, losing the crossing. A wave holds an entry
// for at most its lease (SEARCH_DRAIN_LEASE_SECONDS), so an hour of overlap re-queues it; the only cost
// is a second, skipped insert.
const timeCrossingsOverlap = time.Hour

// firstTimeCrossingsBand is how far back the very first run looks, when no cursor exists.
// A day is what the daily full rebuild last left uncovered.
const firstTimeCrossingsBand = 24 * time.Hour

// ageCrossingsChunk is how many postings one EnqueueSearchAgeCrossings statement queues: a writer
// of any of them waits until it commits.
const ageCrossingsChunk = 1_000

// unseenCrossingsChunk is how many job_activity rows one EnqueueSearchUnseenCrossings call reads.
// Measured on the prod replica (2026-11-23): a million rows took 7-9s cold, so each statement
// stays well under a minute while the whole table takes a few dozen calls.
const unseenCrossingsChunk = 1_000_000

type timeCrossingsStore interface {
	GetMarkerPassCursor(ctx context.Context, pass string) (string, error)
	SetMarkerPassCursor(ctx context.Context, arg db.SetMarkerPassCursorParams) error
	ListSearchAgeCrossings(ctx context.Context, arg db.ListSearchAgeCrossingsParams) ([]int64, error)
	EnqueueSearchAgeCrossings(ctx context.Context, jobIds []int64) (int64, error)
	EnqueueSearchUnseenCrossings(ctx context.Context, arg db.EnqueueSearchUnseenCrossingsParams) (db.EnqueueSearchUnseenCrossingsRow, error)
}

// enqueueTimeCrossings queues the postings whose search document changed since the last run
// through time alone and has to be built again (jobreality.OldAgeDays, search.Withheld's unseen
// rule), then moves the cursor. The cursor moves only after the enqueue succeeds, so a failed
// run is covered by the next one's wider band.
func enqueueTimeCrossings(ctx context.Context, q timeCrossingsStore, now time.Time) error {
	since := now.Add(-firstTimeCrossingsBand)
	stored, err := q.GetMarkerPassCursor(ctx, timeCrossingsPass)
	switch {
	case errors.Is(err, pgx.ErrNoRows) || (err == nil && stored == ""):
	case err != nil:
		return fmt.Errorf("read cursor: %w", err)
	default:
		last, err := time.Parse(time.RFC3339Nano, stored)
		if err != nil {
			return fmt.Errorf("parse cursor %q: %w", stored, err)
		}
		since = last.Add(-timeCrossingsOverlap)
	}
	if !since.Before(now) {
		return nil
	}

	windows := sources.UnseenWindows(sources.Taxonomy(), search.UnseenWindow)
	names := make([]string, 0, len(windows))
	secs := make([]int64, 0, len(windows))
	for name, w := range windows {
		names = append(names, name)
		secs = append(secs, int64(w/time.Second))
	}

	aged, err := q.ListSearchAgeCrossings(ctx, db.ListSearchAgeCrossingsParams{
		Since:     pgconv.Instant(since),
		Until:     pgconv.Instant(now),
		OldDays:   jobreality.OldAgeDays,
		StaleDays: jobreality.StaleAgeDays,
	})
	if err != nil {
		return fmt.Errorf("list age crossings: %w", err)
	}
	var n int64
	for chunk := range slices.Chunk(aged, ageCrossingsChunk) {
		queued, err := q.EnqueueSearchAgeCrossings(ctx, chunk)
		if err != nil {
			return fmt.Errorf("enqueue age crossings from job %d: %w", chunk[0], err)
		}
		n += queued
	}
	for after := int64(0); ; {
		r, err := q.EnqueueSearchUnseenCrossings(ctx, db.EnqueueSearchUnseenCrossingsParams{
			Sources:       names,
			UnseenSeconds: secs,
			Since:         pgconv.Instant(since),
			Until:         pgconv.Instant(now),
			AfterID:       after,
			ChunkSize:     unseenCrossingsChunk,
		})
		if err != nil {
			return fmt.Errorf("enqueue unseen crossings after job %d: %w", after, err)
		}
		n += r.Enqueued
		if r.LastID == 0 {
			break
		}
		after = r.LastID
	}
	if err := q.SetMarkerPassCursor(ctx, db.SetMarkerPassCursorParams{
		Pass: timeCrossingsPass, AfterCompany: now.UTC().Format(time.RFC3339Nano),
	}); err != nil {
		return fmt.Errorf("save cursor: %w", err)
	}
	log.Printf("reindex: queued %d postings whose search document changed with time since %s",
		n, since.UTC().Format(time.RFC3339))
	return nil
}

// facetdWriteTimeout bounds the one write to facetd. It applies batches one at a time, so this
// one can wait for a drain wave's.
const facetdWriteTimeout = 2 * time.Minute

type freshExpirer interface {
	ExpireFresh(ctx context.Context, now time.Time) (int64, error)
}

type facetdWriter interface {
	Write(ctx context.Context, w search.FacetdWrite) error
}

func expiryWriter(ctx context.Context, endpoint, key, facetdURL string) (func(context.Context) error, error) {
	if key == "" && !search.SearchDBEnabled() {
		return func(context.Context) error { return nil }, nil
	}
	writers, err := search.NewJobWriters(ctx, endpoint, key)
	if err != nil {
		return nil, err
	}
	if key == "" {
		return nil, errors.New("MEILI_MASTER_KEY is required for SearchDB expiry")
	}
	var facetd facetdWriter
	if writers.Facets != nil {
		facetd = writers.Facets
	} else if facetdURL != "" {
		facetd = search.NewFacetdClient(facetdURL, nil)
	}
	return func(ctx context.Context) error { return expireFresh(ctx, writers, facetd, time.Now()) }, nil
}

// expireFresh turns the reality class of the postings past the fresh window to stale in both
// search engines, where the documents are. It keeps no cursor: each run takes every document
// still marked fresh past that age, so it also covers a run that failed and a drain wave that
// had built its documents just before the crossing. facetd is nil when FACETD_URL is unset.
func expireFresh(ctx context.Context, meili freshExpirer, facetd facetdWriter, now time.Time) error {
	var facetdErr error
	// facetd first: it answers in seconds, while Meilisearch may be busy with a wave.
	if facetd != nil {
		wctx, cancel := context.WithTimeout(ctx, facetdWriteTimeout)
		facetdErr = facetd.Write(wctx, search.FreshExpiry(now))
		cancel()
	}
	n, err := meili.ExpireFresh(ctx, now)
	if err == nil {
		log.Printf("reindex: %d postings past the fresh window are now stale in search", n)
	}
	return errors.Join(facetdErr, err)
}
