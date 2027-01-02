-- Professional certifications (cloud, security, project management, finance, safety, …),
-- gathered by cmd/ingest-certifications from a list kept in the repository and from the
-- Microsoft Learn catalog. A separate table from jobs and events: a certification has an
-- issuer and a level, no dates and no apply method, and it closes only when its source
-- stops listing it.
--
-- job_count is how many open postings the site's search returns for search_phrase, quoted:
-- the number a certification page shows and the one its link opens. search_phrase is ''
-- for a certification whose name does not find it reliably, and job_count is then NULL.
--
-- No search column or index: the table holds a few hundred rows, so a scan stays cheap.
CREATE TABLE IF NOT EXISTS certifications (
    id            bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    slug          text        NOT NULL,
    source        text        NOT NULL,
    external_id   text        NOT NULL,
    name          text        NOT NULL,
    issuer        text        NOT NULL,
    category      text        NOT NULL,
    -- '' when the programme has no level of its own.
    level         text        NOT NULL DEFAULT '',
    url           text        NOT NULL,
    summary       text        NOT NULL DEFAULT '',
    skills        text[]      NOT NULL DEFAULT '{}',
    search_phrase text        NOT NULL DEFAULT '',
    job_count     bigint,
    job_count_at  timestamptz,
    first_seen_at timestamptz NOT NULL DEFAULT now(),
    last_seen_at  timestamptz NOT NULL DEFAULT now(),
    closed_at     timestamptz,

    CONSTRAINT certifications_slug_key UNIQUE (slug),
    CONSTRAINT certifications_source_external_id_key UNIQUE (source, external_id),
    CONSTRAINT certifications_category_check
        CHECK (category IN ('cloud', 'security', 'devops', 'data', 'networking',
                            'project_management', 'agile', 'finance', 'safety', 'other')),
    CONSTRAINT certifications_level_check
        CHECK (level IN ('', 'foundational', 'associate', 'professional', 'expert'))
);

-- The words of a text, lower-cased, one space apart and at both ends, for the list search
-- to match from the start of a word. "+", "#" and "-" stay part of a word ("A+", "220-1101").
CREATE OR REPLACE FUNCTION certification_words(value text) RETURNS text
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    AS $$ SELECT ' ' || btrim(regexp_replace(lower(value), '[^[:alnum:]+#-]+', ' ', 'g')) || ' ' $$;
