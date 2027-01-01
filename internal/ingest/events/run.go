package events

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"time"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/pgconv"
)

// unseenGrace is how long an open event may go unlisted by its source before it is taken
// as withdrawn. Longer than one missed run, so a source that drops a page once does not
// close what was on it.
const unseenGrace = 3 * 24 * time.Hour

// Store is what Run writes through; *db.Queries satisfies it.
type Store interface {
	UpsertEvent(ctx context.Context, arg db.UpsertEventParams) (db.UpsertEventRow, error)
	CloseUnseenEvents(ctx context.Context, arg db.CloseUnseenEventsParams) (int64, error)
	CloseEndedEvents(ctx context.Context) (int64, error)
	LinkDuplicateEvents(ctx context.Context) (int64, error)
}

// Report is what one run did, per source and overall.
type Report struct {
	Failed   []string
	Seen     int
	Inserted int
	Closed   int64
	Linked   int64
}

// Fetch reads one source and counts an empty answer as a failure: a source that returns
// nothing has most likely changed shape, and sweeping after it would close its whole
// listing.
func Fetch(ctx context.Context, src Source) ([]Event, error) {
	evs, err := src.Fetch(ctx)
	if err == nil && len(evs) == 0 {
		err = errors.New("no events")
	}
	return evs, err
}

// Run crawls every source and writes what it found. A failing source is logged and
// skipped, and its listing is left alone (nothing of it is closed as unseen); the run
// carries on with the rest and reports the failure. The date close and the duplicate
// fold run over the whole table at the end.
func Run(ctx context.Context, store Store, sources []Source) (Report, error) {
	var rep Report
	for _, src := range sources {
		started := time.Now()
		evs, err := Fetch(ctx, src)
		if err != nil {
			log.Printf("events: %s: fetch: %v", src.Provider(), err)
			rep.Failed = append(rep.Failed, src.Provider())
			continue
		}
		inserted, err := upsertAll(ctx, store, src, evs)
		if err != nil {
			return rep, err
		}
		closed, err := store.CloseUnseenEvents(ctx, db.CloseUnseenEventsParams{
			Source:     src.Provider(),
			SeenBefore: pgconv.Instant(started.Add(-unseenGrace)),
		})
		if err != nil {
			return rep, fmt.Errorf("events: %s: close unseen: %w", src.Provider(), err)
		}
		log.Printf("events: %s: seen=%d new=%d closed_unseen=%d", src.Provider(), len(evs), inserted, closed)
		rep.Seen += len(evs)
		rep.Inserted += inserted
		rep.Closed += closed
	}
	ended, err := store.CloseEndedEvents(ctx)
	if err != nil {
		return rep, fmt.Errorf("events: close ended: %w", err)
	}
	rep.Closed += ended
	if rep.Linked, err = store.LinkDuplicateEvents(ctx); err != nil {
		return rep, fmt.Errorf("events: link duplicates: %w", err)
	}
	return rep, nil
}

// endedGrace matches CloseEndedEvents: an event over for longer than this is not written.
const endedGrace = 24 * time.Hour

// upsertAll writes one source's events. It skips an event already over (sources that
// list whole years, like confs.tech, would otherwise reopen it every run only for the
// date close to shut it again) and a repeat of an external id within the same fetch.
func upsertAll(ctx context.Context, store Store, src Source, evs []Event) (int, error) {
	cutoff := time.Now().Add(-endedGrace)
	seen := make(map[string]bool, len(evs))
	inserted := 0
	for _, e := range evs {
		if seen[e.ExternalID] || lastDay(e).Before(cutoff) {
			continue
		}
		seen[e.ExternalID] = true
		row, err := store.UpsertEvent(ctx, params(src, e))
		if err != nil {
			return inserted, fmt.Errorf("events: %s: upsert %s: %w", src.Provider(), e.ExternalID, err)
		}
		if row.Inserted {
			inserted++
		}
	}
	return inserted, nil
}

// lastDay is when an event is over: its end, or its start when it has no end.
func lastDay(e Event) time.Time {
	if e.EndsAt != nil {
		return *e.EndsAt
	}
	return e.StartsAt
}

func params(src Source, e Event) db.UpsertEventParams {
	// A source may file one word under two headings: developers.events gives some as both
	// a technology and a topic.
	themes := make([]string, 0, len(e.Themes))
	for _, theme := range e.Themes {
		if !slices.Contains(themes, theme) {
			themes = append(themes, theme)
		}
	}
	return db.UpsertEventParams{
		Source:             src.Provider(),
		ExternalID:         e.ExternalID,
		Slug:               Slug(src.Provider(), e.ExternalID, e.Title),
		Kind:               e.Kind,
		Title:              e.Title,
		URL:                e.URL,
		Summary:            e.Summary,
		Organizer:          e.Organizer,
		ImageUrl:           e.ImageURL,
		StartsAt:           pgconv.Instant(e.StartsAt),
		EndsAt:             pgconv.Timestamptz(e.EndsAt),
		Format:             e.Format,
		Location:           e.Location,
		City:               e.City,
		Country:            e.Country,
		RegistrationEndsAt: pgconv.Timestamptz(e.RegistrationEndsAt),
		CfpUrl:             e.CFPURL,
		CfpEndsAt:          pgconv.Timestamptz(e.CFPEndsAt),
		Prize:              e.Prize,
		PrizeUsd:           pgconv.Int8(e.PrizeUSD),
		Themes:             themes,
		Participants:       pgconv.Int8(e.Participants),
		NormTitle:          NormTitle(e.Title),
		SourceRank:         src.Rank(),
	}
}
