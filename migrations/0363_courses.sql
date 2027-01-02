-- Online courses and learning paths, crawled from public course catalogues by
-- cmd/ingest-courses (internal/ingest/courses). A separate table from jobs: a course has a
-- level, a duration and a price flag, not a company or an apply method. A course is closed
-- only when its source stops listing it.
--
-- Search is Postgres only: the search engine's disk has no room for another index.
-- Text search reads "C#" and "C++" as "c", so the stored text spells them as their skill
-- slugs. courses.SearchText applies the same rules to the query: change them together. A
-- name starts where no Latin letter or digit stands before it, spelled out on both sides
-- because the two regexp engines disagree on what else is a letter.
CREATE OR REPLACE FUNCTION courses_search_spelling(input text) RETURNS text
LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE AS $$
    SELECT regexp_replace(regexp_replace(regexp_replace(regexp_replace(input,
        '(^|[^a-z0-9_])c/c\+\+', '\1c cpp', 'gi'),
        '(^|[^a-z0-9_])c\+\+', '\1cpp', 'gi'),
        '(^|[^a-z0-9_])c#', '\1csharp', 'gi'),
        '(^|[^a-z0-9_])f#', '\1fsharp', 'gi')
$$;

CREATE TABLE IF NOT EXISTS courses (
    id             bigint           GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    slug           text             NOT NULL,
    source         text             NOT NULL,
    external_id    text             NOT NULL,
    title          text             NOT NULL,
    -- The organisation that teaches it ("Microsoft", a university, a company).
    provider       text             NOT NULL DEFAULT '',
    url            text             NOT NULL,
    summary        text             NOT NULL DEFAULT '',
    -- '' when the source does not say, as language.
    level          text             NOT NULL DEFAULT '',
    language       text             NOT NULL DEFAULT '',
    duration_hours double precision,
    is_free        boolean,
    image_url      text             NOT NULL DEFAULT '',
    -- Canonical slugs only: internal/dict/skilltag and internal/dict/certification.
    skills         text[]           NOT NULL DEFAULT '{}',
    certifications text[]           NOT NULL DEFAULT '{}',
    first_seen_at  timestamptz      NOT NULL DEFAULT now(),
    closed_at      timestamptz,
    -- The title carries weight A, so that a match in it outranks any number of mentions
    -- elsewhere. The skills go in twice: whole slugs, and read as text so that "machine
    -- learning" finds "machine-learning". Through a tsvector, since array_to_string is not
    -- immutable and a generated column takes immutable functions only.
    search         tsvector         NOT NULL GENERATED ALWAYS AS (
        setweight(to_tsvector('simple'::regconfig, courses_search_spelling(title)), 'A')
        || to_tsvector('simple'::regconfig,
            courses_search_spelling(provider || ' ' || summary) || ' '
            || array_to_tsvector(skills)::text)
        || array_to_tsvector(skills)
    ) STORED,

    CONSTRAINT courses_slug_key UNIQUE (slug),
    CONSTRAINT courses_source_external_id_key UNIQUE (source, external_id),
    CONSTRAINT courses_level_check
        CHECK (level IN ('', 'beginner', 'intermediate', 'advanced'))
);

CREATE INDEX IF NOT EXISTS courses_search_idx ON courses USING gin (search);

-- The list without a query: open courses, newest first.
CREATE INDEX IF NOT EXISTS courses_open_first_seen_idx
    ON courses (first_seen_at DESC, id)
    WHERE closed_at IS NULL;

-- When the crawl last saw each course. A table of its own because every run writes it for
-- every course: rewriting the wide courses row for that cost most of the table in WAL a
-- day. Narrow rows and spare room in each page keep the updates in place.
CREATE TABLE IF NOT EXISTS course_sightings (
    source       text        NOT NULL,
    external_id  text        NOT NULL,
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (source, external_id)
) WITH (fillfactor = 50);
