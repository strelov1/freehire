package handler

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"

	"github.com/strelov1/freehire/internal/api/apigen"
	"github.com/strelov1/freehire/internal/ingest/events"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/search/search"
)

// eventsHandlers serves the public tech-event reads (hackathons, conferences, CTFs,
// contests) that cmd/ingest-events crawls into the events table. The table is small, so
// every read is Postgres; there is no search index.
type eventsHandlers struct {
	queries *db.Queries
}

func (h *eventsHandlers) register(api fiber.Router, contract fiber.Handler) {
	// The sitemap literal precedes the :slug route so it is not read as a slug.
	api.Get("/events/sitemap", contract)
	api.Get("/events", contract)
	api.Get("/events/:slug", contract)
}

// eventListParams is every query param ListEvents reads; anything else is reported in
// meta.ignored_params.
var eventListParams = []string{"q", "kind", "format", "country", "theme", "open_cfp", "sort", "limit", "offset"}

var (
	eventKinds   = []string{events.KindHackathon, events.KindConference, events.KindCTF, events.KindContest, events.KindCompetition}
	eventFormats = []string{events.FormatOnline, events.FormatInPerson, events.FormatHybrid}
)

func (h *eventsHandlers) ListEvents(ctx context.Context, params apigen.ListEventsParams) (*apigen.ListEventsOK, error) {
	limit, offset, err := contractPageWindowed(ctx, defaultLimit, maxLimit)
	if err != nil {
		return nil, err
	}
	vals := contractQuery(ctx)
	ignoredValues := map[string][]string{}
	kinds := closedFacet(vals, "kind", eventKinds, ignoredValues)
	formats := closedFacet(vals, "format", eventFormats, ignoredValues)
	countries := facetValues(vals, "country")
	for i, c := range countries {
		countries[i] = strings.ToLower(c)
	}
	filter := db.ListEventsParams{
		Kinds:     kinds,
		Formats:   formats,
		Countries: countries,
		Themes:    facetValues(vals, "theme"),
		Q:         strings.TrimSpace(params.Q.Or("")),
		OpenCfp:   params.OpenCfp.Or("") == "true",
		Sort:      params.Sort.Or(""),
		Lim:       int32(limit),  //nolint:gosec // bounded by maxLimit
		Off:       int32(offset), //nolint:gosec // bounded by maxPageWindow
	}
	rows, err := h.queries.ListEvents(ctx, filter)
	if err != nil {
		return nil, err
	}
	total, err := h.queries.CountEvents(ctx, db.CountEventsParams{
		Kinds: filter.Kinds, Formats: filter.Formats, Countries: filter.Countries,
		Themes: filter.Themes, Q: filter.Q, OpenCfp: filter.OpenCfp,
	})
	if err != nil {
		return nil, err
	}
	items := make([]apigen.TechEvent, len(rows))
	for i, r := range rows {
		items[i] = techEvent(r)
	}
	return &apigen.ListEventsOK{Data: items, Meta: apigen.ListMeta{
		Total: total, Limit: int64(limit), Offset: int64(offset),
		IgnoredParams: contractIgnoredParams(search.UnknownParamsAgainst(vals, eventListParams)),
		IgnoredValues: contractIgnoredValues(ignoredValues),
	}}, nil
}

// closedFacet reads a closed-vocabulary facet. An unknown value is still applied (it
// matches nothing, as the job search does) and reported under the param's name.
func closedFacet(vals url.Values, key string, vocab []string, ignored map[string][]string) []string {
	out := facetValues(vals, key)
	for i, v := range out {
		out[i] = strings.ToLower(v)
		if !slices.Contains(vocab, out[i]) {
			ignored[key] = append(ignored[key], v)
		}
	}
	return out
}

func (h *eventsHandlers) GetEvent(ctx context.Context, params apigen.GetEventParams) (*apigen.GetEventOK, error) {
	row, err := h.queries.GetEventBySlug(ctx, params.Slug)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fiber.NewError(fiber.StatusNotFound, "event not found")
	}
	if err != nil {
		return nil, err
	}
	return &apigen.GetEventOK{Data: techEvent(row)}, nil
}

func (h *eventsHandlers) EventSitemap(ctx context.Context) (*apigen.EventSitemapOK, error) {
	rows, err := h.queries.ListEventsForSitemap(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]apigen.TechEventSitemapEntry, len(rows))
	for i, r := range rows {
		out[i] = apigen.TechEventSitemapEntry{Slug: r.Slug, Lastmod: r.LastSeenAt.Time.UTC()}
	}
	return &apigen.EventSitemapOK{Data: out}, nil
}

// techEvent is the wire shape of one event row. Bookkeeping (ids, the match key, the
// duplicate link) stays out.
func techEvent(e db.Event) apigen.TechEvent {
	return apigen.TechEvent{
		Slug:               e.Slug,
		Kind:               e.Kind,
		Title:              e.Title,
		URL:                e.URL,
		Source:             e.Source,
		Summary:            optString(e.Summary),
		Organizer:          optString(e.Organizer),
		ImageURL:           optString(e.ImageUrl),
		StartsAt:           e.StartsAt.Time.UTC(),
		EndsAt:             nilTimestamptz(e.EndsAt),
		Format:             e.Format,
		Location:           optString(e.Location),
		City:               optString(e.City),
		Country:            optString(e.Country),
		RegistrationEndsAt: nilTimestamptz(e.RegistrationEndsAt),
		CfpURL:             optString(e.CfpUrl),
		CfpEndsAt:          nilTimestamptz(e.CfpEndsAt),
		Prize:              optString(e.Prize),
		PrizeUsd:           nilInt8(e.PrizeUsd),
		Themes:             e.Themes,
		Participants:       nilInt8(e.Participants),
		ClosedAt:           nilTimestamptz(e.ClosedAt),
	}
}
