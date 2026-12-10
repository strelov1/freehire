-- name: UpsertEvent :one
-- One crawled event, keyed on (source, external_id). A re-sighting refreshes every field
-- and last_seen_at, and reopens a row the unseen sweep closed while it has not ended yet.
-- The slug is set once: a renamed event keeps its URL.
INSERT INTO events (
    source, external_id, slug, kind, title, url, summary, organizer, image_url,
    starts_at, ends_at, format, location, city, country, registration_ends_at,
    cfp_url, cfp_ends_at, prize, prize_usd, themes, participants, norm_title, source_rank
) VALUES (
    @source, @external_id, @slug, @kind, @title, @url, @summary, @organizer, @image_url,
    @starts_at, sqlc.narg(ends_at), @format, @location, @city, @country, sqlc.narg(registration_ends_at),
    @cfp_url, sqlc.narg(cfp_ends_at), @prize, sqlc.narg(prize_usd), @themes, sqlc.narg(participants),
    @norm_title, @source_rank
)
ON CONFLICT (source, external_id) DO UPDATE SET
    kind                 = EXCLUDED.kind,
    title                = EXCLUDED.title,
    url                  = EXCLUDED.url,
    summary              = EXCLUDED.summary,
    organizer            = EXCLUDED.organizer,
    image_url            = EXCLUDED.image_url,
    starts_at            = EXCLUDED.starts_at,
    ends_at              = EXCLUDED.ends_at,
    format               = EXCLUDED.format,
    location             = EXCLUDED.location,
    city                 = EXCLUDED.city,
    country              = EXCLUDED.country,
    registration_ends_at = EXCLUDED.registration_ends_at,
    cfp_url              = EXCLUDED.cfp_url,
    cfp_ends_at          = EXCLUDED.cfp_ends_at,
    prize                = EXCLUDED.prize,
    prize_usd            = EXCLUDED.prize_usd,
    themes               = EXCLUDED.themes,
    participants         = EXCLUDED.participants,
    norm_title           = EXCLUDED.norm_title,
    source_rank          = EXCLUDED.source_rank,
    last_seen_at         = now(),
    closed_at            = NULL
RETURNING id, (xmax = 0)::boolean AS inserted;

-- name: CloseEndedEvents :execrows
-- Closes every open event that finished more than a day ago (a day of grace so an event
-- still running somewhere west of UTC stays listed). An event without an end date ends
-- the day it starts.
UPDATE events
SET closed_at = now()
WHERE closed_at IS NULL
  AND COALESCE(ends_at, starts_at) < now() - interval '1 day';

-- name: CloseUnseenEvents :execrows
-- Closes open events of one source the crawl has not seen since @seen_before: taken down
-- or cancelled. Run per source only after that source's fetch succeeded, so an outage
-- never closes a source's whole listing.
UPDATE events
SET closed_at = now()
WHERE closed_at IS NULL
  AND source = @source
  AND last_seen_at < @seen_before;

-- name: LinkDuplicateEvents :execrows
-- Folds the same event listed by two sources: a row whose normalised title matches an open
-- row from another, better-ranked source (lower source_rank, then lower id) starting within
-- three days of it points duplicate_of at that row; every other row is its own canonical.
-- A closed row is never a canonical, so an open copy takes over when the preferred one
-- closes; one source's own listings are told apart by external_id, never folded. A
-- canonical must itself have no such match, so a row never points at a row that is hidden
-- in turn (days 0, 3 and 6 fold 3 onto 0 and leave 6 standing, not chained onto 3). Only
-- rows whose link changes are written. The table is small (thousands of rows), so a full
-- pass per run is cheap and self-correcting.
UPDATE events e
SET duplicate_of = c.canonical
FROM (
    SELECT x.id,
        (SELECT y.id FROM events y
          WHERE y.norm_title = x.norm_title
            AND y.id <> x.id
            AND y.source <> x.source
            AND y.closed_at IS NULL
            AND y.kind = x.kind
            AND y.starts_at BETWEEN x.starts_at - interval '3 days' AND x.starts_at + interval '3 days'
            AND (y.source_rank, y.id) < (x.source_rank, x.id)
            AND NOT EXISTS (
                SELECT 1 FROM events z
                WHERE z.norm_title = y.norm_title
                  AND z.source <> y.source
                  AND z.closed_at IS NULL
                  AND z.kind = y.kind
                  AND z.starts_at BETWEEN y.starts_at - interval '3 days' AND y.starts_at + interval '3 days'
                  AND (z.source_rank, z.id) < (y.source_rank, y.id))
          ORDER BY y.source_rank, y.id
          LIMIT 1) AS canonical
    FROM events x
) c
WHERE e.id = c.id
  AND e.duplicate_of IS DISTINCT FROM c.canonical;

-- name: ListEvents :many
-- The public list: open canonical events, soonest first, or by nearest date still ahead
-- (the earlier future registration or CFP close, else a future start; events with none
-- of those last) when @sort is 'deadline'. Every filter is optional: an empty
-- string or array matches everything. @q is a websearch query over title, organizer,
-- themes and summary.
SELECT * FROM events
WHERE closed_at IS NULL
  AND duplicate_of IS NULL
  AND (cardinality(@kinds::text[]) = 0 OR kind = ANY(@kinds::text[]))
  AND (cardinality(@formats::text[]) = 0 OR format = ANY(@formats::text[]))
  AND (cardinality(@countries::text[]) = 0 OR country = ANY(@countries::text[]))
  AND (cardinality(@themes::text[]) = 0 OR themes && @themes::text[])
  AND (@q::text = '' OR to_tsvector('simple',
        title || ' ' || organizer || ' ' || array_to_string(themes, ' ') || ' ' || summary)
        @@ websearch_to_tsquery('simple', @q::text))
  AND (NOT @open_cfp::boolean OR cfp_ends_at > now())
ORDER BY
    CASE WHEN @sort::text = 'deadline'
         THEN COALESCE(
             LEAST(  -- LEAST skips NULLs: the earlier of the two closes still ahead
                 CASE WHEN registration_ends_at > now() THEN registration_ends_at END,
                 CASE WHEN cfp_ends_at > now() THEN cfp_ends_at END),
             CASE WHEN starts_at > now() THEN starts_at END) END NULLS LAST,
    starts_at, id
LIMIT @lim OFFSET @off;

-- name: CountEvents :one
-- The total for ListEvents under the same filters; the WHERE clause must match it.
SELECT count(*) FROM events
WHERE closed_at IS NULL
  AND duplicate_of IS NULL
  AND (cardinality(@kinds::text[]) = 0 OR kind = ANY(@kinds::text[]))
  AND (cardinality(@formats::text[]) = 0 OR format = ANY(@formats::text[]))
  AND (cardinality(@countries::text[]) = 0 OR country = ANY(@countries::text[]))
  AND (cardinality(@themes::text[]) = 0 OR themes && @themes::text[])
  AND (@q::text = '' OR to_tsvector('simple',
        title || ' ' || organizer || ' ' || array_to_string(themes, ' ') || ' ' || summary)
        @@ websearch_to_tsquery('simple', @q::text))
  AND (NOT @open_cfp::boolean OR cfp_ends_at > now());

-- name: GetEventBySlug :one
-- One event page, open or closed: a closed event still answers so an old link shows that
-- it is over instead of a 404.
SELECT * FROM events WHERE slug = $1;

-- name: ListEventsForSitemap :many
-- Every open canonical event's slug, for sitemap-events.xml.
SELECT slug, last_seen_at FROM events
WHERE closed_at IS NULL AND duplicate_of IS NULL
ORDER BY starts_at, id;
