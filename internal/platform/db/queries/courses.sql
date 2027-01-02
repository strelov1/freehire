-- name: UpsertCourse :one
-- One crawled course, keyed on (source, external_id): true when it is new. Every sighting is
-- recorded in course_sightings. The course row is written only when something changed or the
-- course had been closed, which reopens it: a run mostly re-reads what is already stored,
-- and writing it all again costs WAL the disk has no room for. The unchanged case inserts
-- nothing at all, so ON CONFLICT does not even lock the row. The slug is set once: a
-- renamed course keeps its URL.
WITH unchanged AS (
    SELECT 1 FROM courses c
    WHERE c.source = @source AND c.external_id = @external_id AND c.closed_at IS NULL
      AND (c.title, c.provider, c.url, c.summary, c.level, c.language, c.duration_hours,
           c.is_free, c.image_url, c.skills, c.certifications)
          IS NOT DISTINCT FROM
          (@title::text, @provider::text, @url::text, @summary::text, @level::text,
           @language::text, sqlc.narg(duration_hours)::double precision,
           sqlc.narg(is_free)::boolean, @image_url::text, @skills::text[],
           @certifications::text[])
),
written AS (
    INSERT INTO courses (
        source, external_id, slug, title, provider, url, summary, level, language,
        duration_hours, is_free, image_url, skills, certifications
    )
    SELECT @source, @external_id, @slug, @title, @provider, @url, @summary, @level,
        @language, sqlc.narg(duration_hours), sqlc.narg(is_free), @image_url, @skills,
        @certifications
    WHERE NOT EXISTS (SELECT 1 FROM unchanged)
    ON CONFLICT (source, external_id) DO UPDATE SET
        title          = EXCLUDED.title,
        provider       = EXCLUDED.provider,
        url            = EXCLUDED.url,
        summary        = EXCLUDED.summary,
        level          = EXCLUDED.level,
        language       = EXCLUDED.language,
        duration_hours = EXCLUDED.duration_hours,
        is_free        = EXCLUDED.is_free,
        image_url      = EXCLUDED.image_url,
        skills         = EXCLUDED.skills,
        certifications = EXCLUDED.certifications,
        closed_at      = NULL
    RETURNING (xmax = 0) AS inserted
),
sighted AS (
    INSERT INTO course_sightings (source, external_id) VALUES (@source, @external_id)
    ON CONFLICT (source, external_id) DO UPDATE SET last_seen_at = now()
)
SELECT COALESCE((SELECT inserted FROM written), false)::boolean AS inserted;

-- name: CountOpenCourses :one
-- How many of one source's courses are open, read before a crawl writes: an answer under
-- half of it is taken for a truncated one.
SELECT count(*) FROM courses WHERE source = @source AND closed_at IS NULL;

-- name: CloseUnseenCourses :execrows
-- Closes open courses of one source the crawl has not seen since @seen_before. Run only
-- after a whole answer from that source.
UPDATE courses c
SET closed_at = now()
FROM course_sightings s
WHERE s.source = c.source AND s.external_id = c.external_id
  AND c.closed_at IS NULL
  AND c.source = @source
  AND s.last_seen_at < @seen_before;

-- name: ListCourses :many
-- The public list: open courses, newest first. Under @q: the title that is exactly what was
-- typed (@typed), then titles holding the words, then by rank. Every filter is optional: an
-- empty string or array matches everything.
SELECT slug, source, title, provider, url, summary, level, language, duration_hours, is_free,
    image_url, skills, certifications, closed_at
FROM courses
WHERE closed_at IS NULL
  AND (cardinality(@providers::text[]) = 0 OR provider = ANY(@providers::text[]))
  AND (cardinality(@sources::text[]) = 0 OR source = ANY(@sources::text[]))
  AND (cardinality(@languages::text[]) = 0 OR language = ANY(@languages::text[]))
  AND (cardinality(@levels::text[]) = 0 OR level = ANY(@levels::text[]))
  AND (cardinality(@skills::text[]) = 0 OR skills && @skills::text[])
  AND (cardinality(@certifications::text[]) = 0 OR certifications && @certifications::text[])
  AND (@q::text = '' OR search @@ websearch_to_tsquery('simple', @q::text))
ORDER BY
    CASE WHEN @q::text <> '' THEN lower(title) = lower(@typed::text) END DESC,
    CASE WHEN @q::text <> '' THEN ts_filter(search, '{a}') @@ websearch_to_tsquery('simple', @q::text) END DESC,
    CASE WHEN @q::text <> '' THEN ts_rank(search, websearch_to_tsquery('simple', @q::text)) END DESC,
    first_seen_at DESC, id
LIMIT @lim OFFSET @off;

-- name: CountCourses :one
-- The total for ListCourses under the same filters; the WHERE clause must match it.
SELECT count(*) FROM courses
WHERE closed_at IS NULL
  AND (cardinality(@providers::text[]) = 0 OR provider = ANY(@providers::text[]))
  AND (cardinality(@sources::text[]) = 0 OR source = ANY(@sources::text[]))
  AND (cardinality(@languages::text[]) = 0 OR language = ANY(@languages::text[]))
  AND (cardinality(@levels::text[]) = 0 OR level = ANY(@levels::text[]))
  AND (cardinality(@skills::text[]) = 0 OR skills && @skills::text[])
  AND (cardinality(@certifications::text[]) = 0 OR certifications && @certifications::text[])
  AND (@q::text = '' OR search @@ websearch_to_tsquery('simple', @q::text));

-- name: GetCourseBySlug :one
-- One course page, open or closed: a closed course still answers, so an old link shows
-- that it is gone instead of a 404.
SELECT slug, source, title, provider, url, summary, level, language, duration_hours, is_free,
    image_url, skills, certifications, closed_at
FROM courses WHERE slug = $1;

-- name: ListCoursesForSitemap :many
-- One sitemap file's worth of open course slugs, in a stable order.
SELECT slug, first_seen_at FROM courses
WHERE closed_at IS NULL
ORDER BY id
LIMIT @lim OFFSET @off;
