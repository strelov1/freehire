-- name: AdoptCertification :exec
-- A programme keeps one row under its slug. When its source renames its id, or another
-- source takes it over, that row follows, so the upsert below finds it instead of colliding
-- with its slug.
UPDATE certifications c
SET source = @source, external_id = @external_id
WHERE c.slug = @slug
  AND NOT EXISTS (
    SELECT 1 FROM certifications o WHERE o.source = @source AND o.external_id = @external_id
  );

-- name: UpsertCertification :one
-- One listed certification, keyed on (source, external_id). A re-sighting refreshes every
-- field and reopens a closed row. The slug is set once, so a renamed programme keeps its
-- URL. The job count survives only while the phrase it was counted with does.
INSERT INTO certifications (
    slug, source, external_id, name, issuer, category, level, url, summary, skills, search_phrase
) VALUES (
    @slug, @source, @external_id, @name, @issuer, @category, @level, @url, @summary, @skills, @search_phrase
)
ON CONFLICT (source, external_id) DO UPDATE SET
    name          = EXCLUDED.name,
    issuer        = EXCLUDED.issuer,
    category      = EXCLUDED.category,
    level         = EXCLUDED.level,
    url           = EXCLUDED.url,
    summary       = EXCLUDED.summary,
    skills        = EXCLUDED.skills,
    search_phrase = EXCLUDED.search_phrase,
    job_count     = CASE WHEN certifications.search_phrase = EXCLUDED.search_phrase
                         THEN certifications.job_count END,
    job_count_at  = CASE WHEN certifications.search_phrase = EXCLUDED.search_phrase
                         THEN certifications.job_count_at END,
    last_seen_at  = now(),
    closed_at     = NULL
RETURNING id, (xmax = 0)::boolean AS inserted;

-- name: CountOpenCertificationsBySource :one
-- What one source listed last time, to tell a truncated answer from a real withdrawal.
SELECT count(*) FROM certifications WHERE source = @source AND closed_at IS NULL;

-- name: CloseUnseenCertifications :execrows
-- Closes open certifications of one source not seen since @seen_before. Run per source
-- only after a complete fetch of that source.
UPDATE certifications
SET closed_at = now()
WHERE closed_at IS NULL
  AND source = @source
  AND last_seen_at < @seen_before;

-- name: ListCertificationsToCount :many
-- Every open certification that has a search phrase.
SELECT id, slug, search_phrase FROM certifications
WHERE closed_at IS NULL AND search_phrase <> ''
ORDER BY id;

-- name: SetCertificationJobCount :exec
UPDATE certifications SET job_count = @job_count, job_count_at = now() WHERE id = @id;

-- name: ListCertifications :many
-- The public list: open certifications, most asked for first (uncounted last), or by name
-- when @sort is 'name'. Every filter is optional: an empty string or array matches
-- everything. @q matches the start of a word in the name or search phrase (an exam code, a
-- half-typed word), or as a websearch query over name, issuer, slug, skills and summary. That
-- query drops "+" and "#", so a word carrying one must also stand in the name. A name or
-- phrase holding @q comes first, the whole word before a longer one it begins, unless the
-- list is sorted by name.
SELECT * FROM certifications
WHERE closed_at IS NULL
  AND (cardinality(@issuers::text[]) = 0 OR lower(issuer) = ANY(@issuers::text[]))
  AND (cardinality(@categories::text[]) = 0 OR category = ANY(@categories::text[]))
  AND (cardinality(@levels::text[]) = 0 OR level = ANY(@levels::text[]))
  AND (@q::text = ''
       OR (btrim(certification_words(@q::text)) <> ''
           AND strpos(certification_words(name || ' ' || search_phrase), rtrim(certification_words(@q::text))) > 0)
       OR (to_tsvector('simple',
             name || ' ' || issuer || ' ' || replace(slug, '-', ' ') || ' ' || array_to_string(skills, ' ') || ' ' || summary)
             @@ websearch_to_tsquery('simple', @q::text)
           AND NOT EXISTS (
             SELECT 1 FROM unnest(string_to_array(certification_words(@q::text), ' ')) AS word
             WHERE word ~ '[+#]' AND strpos(certification_words(name), ' ' || word || ' ') = 0)))
ORDER BY
    CASE WHEN @sort::text <> 'name' AND @q::text <> ''
         THEN strpos(certification_words(name || ' ' || search_phrase), certification_words(@q::text)) > 0
    END DESC NULLS LAST,
    CASE WHEN @sort::text <> 'name' AND @q::text <> ''
         THEN strpos(certification_words(name || ' ' || search_phrase), rtrim(certification_words(@q::text))) > 0
    END DESC NULLS LAST,
    CASE WHEN @sort::text <> 'name' THEN job_count END DESC NULLS LAST,
    lower(name), id
LIMIT @lim OFFSET @off;

-- name: CountCertifications :one
-- The total for ListCertifications under the same filters; the WHERE clause must match it.
SELECT count(*) FROM certifications
WHERE closed_at IS NULL
  AND (cardinality(@issuers::text[]) = 0 OR lower(issuer) = ANY(@issuers::text[]))
  AND (cardinality(@categories::text[]) = 0 OR category = ANY(@categories::text[]))
  AND (cardinality(@levels::text[]) = 0 OR level = ANY(@levels::text[]))
  AND (@q::text = ''
       OR (btrim(certification_words(@q::text)) <> ''
           AND strpos(certification_words(name || ' ' || search_phrase), rtrim(certification_words(@q::text))) > 0)
       OR (to_tsvector('simple',
             name || ' ' || issuer || ' ' || replace(slug, '-', ' ') || ' ' || array_to_string(skills, ' ') || ' ' || summary)
             @@ websearch_to_tsquery('simple', @q::text)
           AND NOT EXISTS (
             SELECT 1 FROM unnest(string_to_array(certification_words(@q::text), ' ')) AS word
             WHERE word ~ '[+#]' AND strpos(certification_words(name), ' ' || word || ' ') = 0)));

-- name: ListCertificationIssuers :many
-- The issuers with an open certification, for the list's filter.
SELECT issuer, count(*) AS certifications FROM certifications
WHERE closed_at IS NULL
GROUP BY issuer
ORDER BY lower(issuer);

-- name: GetCertificationBySlug :one
-- One certification page, open or closed: a retired programme still answers so an old
-- link shows that it is gone instead of a 404.
SELECT * FROM certifications WHERE slug = $1;

-- name: ListCertificationsForSitemap :many
SELECT slug, last_seen_at FROM certifications
WHERE closed_at IS NULL
ORDER BY slug;
