-- Tech events: hackathons, conferences, CTFs, programming contests and data-science
-- competitions, crawled from public event platforms by cmd/ingest-events. A separate table
-- from jobs on purpose: an event has dates, a format and prizes, not a company, a seniority
-- or an apply method, and it closes by date rather than by liveness.
--
-- (source, external_id) is the dedup key within a source. The same event listed on two
-- sources (a hackathon on both Devpost and MLH) is folded at read time: duplicate_of points
-- at the canonical row, the one from the source with the lowest source_rank.
--
-- No search column or index: open events number in the thousands, so the list computes its
-- text match per query (ListEvents) and a scan stays cheap.
CREATE TABLE IF NOT EXISTS events (
    id                   bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    source               text        NOT NULL,
    external_id          text        NOT NULL,
    slug                 text        NOT NULL,
    kind                 text        NOT NULL,
    title                text        NOT NULL,
    url                  text        NOT NULL,
    summary              text        NOT NULL DEFAULT '',
    organizer            text        NOT NULL DEFAULT '',
    image_url            text        NOT NULL DEFAULT '',
    starts_at            timestamptz NOT NULL,
    ends_at              timestamptz,
    format               text        NOT NULL,
    location             text        NOT NULL DEFAULT '',
    city                 text        NOT NULL DEFAULT '',
    -- Lowercase ISO alpha-2, as jobs.countries; '' when unknown or online.
    country              text        NOT NULL DEFAULT '',
    registration_ends_at timestamptz,
    cfp_url              text        NOT NULL DEFAULT '',
    cfp_ends_at          timestamptz,
    -- The prize pool as the source words it ("$120,000"); prize_usd only when it is in dollars.
    prize                text        NOT NULL DEFAULT '',
    prize_usd            bigint,
    themes               text[]      NOT NULL DEFAULT '{}',
    participants         bigint,
    -- Lowercased title without years and punctuation: the cross-source match key.
    norm_title           text        NOT NULL,
    -- squawk-ignore prefer-bigint-over-smallint
    source_rank          smallint    NOT NULL,
    duplicate_of         bigint      REFERENCES events (id) ON DELETE SET NULL,
    first_seen_at        timestamptz NOT NULL DEFAULT now(),
    last_seen_at         timestamptz NOT NULL DEFAULT now(),
    closed_at            timestamptz,

    CONSTRAINT events_source_external_id_key UNIQUE (source, external_id),
    CONSTRAINT events_slug_key UNIQUE (slug),
    CONSTRAINT events_kind_check
        CHECK (kind IN ('hackathon', 'conference', 'ctf', 'contest', 'competition')),
    CONSTRAINT events_format_check
        CHECK (format IN ('online', 'in_person', 'hybrid')),
    CONSTRAINT events_span_check
        CHECK (ends_at IS NULL OR ends_at >= starts_at)
);

-- The list: open canonical events by start date.
CREATE INDEX IF NOT EXISTS events_open_starts_idx
    ON events (starts_at)
    WHERE closed_at IS NULL AND duplicate_of IS NULL;

CREATE INDEX IF NOT EXISTS events_norm_title_idx ON events (norm_title);

CREATE INDEX IF NOT EXISTS events_duplicate_of_idx ON events (duplicate_of);
