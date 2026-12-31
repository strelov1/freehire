-- Source-side state for a blue-green SearchDB upgrade (cmd/search-rollout,
-- docs/agents/workers/searchdb.md). It stays here because restoring a search node
-- must not roll it back.
--
-- Inert until `search-rollout init`: every trigger below returns early and
-- FreeHire behaves as before. Capture starts with `search-rollout prepare`.
--
-- The triggers lock their tables in the order writers take them: jobs, then the
-- outboxes, then searchdb_acked.

-- The writer owns index writes and both work queues. Every ownership change is a
-- compare-and-swap on (writer, epoch); the epoch also fences engine writes.
CREATE TABLE searchdb_rollout (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    writer text NOT NULL,
    candidate text,
    epoch bigint NOT NULL CHECK (epoch BETWEEN 1 AND 2147483647),
    share bigint NOT NULL DEFAULT 0 CHECK (share IN (0, 1, 10, 50, 100)),
    stepped_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    phase text NOT NULL DEFAULT 'idle' CHECK (phase IN ('idle', 'preparing', 'canary', 'promoting')),
    note text NOT NULL DEFAULT '',
    -- Shadow and candidate observations since stepped_at, written by the gateway.
    stats jsonb NOT NULL DEFAULT '{}',
    -- The gateway sends write fences: set by prepare (or init over an engine
    -- that already fences), cleared by detach. Until then producers may still
    -- write to the writer engine without the gateway.
    fenced boolean NOT NULL DEFAULT false,
    -- Set by detach, cleared by init and prepare: meanwhile the gateway takes no
    -- writes, or one it sent could land once the clients write to the engine.
    detached boolean NOT NULL DEFAULT false,
    -- A rollback is waiting: the gateway abandons writes already in flight, so
    -- a hung engine cannot hold the write lock.
    interrupt boolean NOT NULL DEFAULT false,
    -- Grows with every change of routing or canary step: commands compare it and
    -- client caches key on it.
    revision bigint NOT NULL DEFAULT 1,
    -- The candidate was the writer and handed over by a successful promotion: only
    -- then may it answer for a failed writer or take writes back by rollback.
    candidate_proven boolean NOT NULL DEFAULT false,
    -- The gateway took the candidate out of reads; `search-rollout share 0` resets it.
    withdrawn boolean NOT NULL DEFAULT false,
    -- The low half of the writer's fence token. The gateway raises it to fence off
    -- a write whose outcome it never learned.
    write_generation bigint NOT NULL DEFAULT 1 CHECK (write_generation BETWEEN 1 AND 4294967295)
);

CREATE FUNCTION searchdb_route_revision() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF (NEW.writer, NEW.candidate, NEW.epoch, NEW.phase, NEW.share, NEW.stepped_at, NEW.candidate_proven, NEW.withdrawn,
            NEW.fenced)
        IS DISTINCT FROM
        (OLD.writer, OLD.candidate, OLD.epoch, OLD.phase, OLD.share, OLD.stepped_at, OLD.candidate_proven, OLD.withdrawn,
            OLD.fenced)
    THEN
        NEW.revision := OLD.revision + 1;
    END IF;
    RETURN NEW;
END $$;

CREATE TRIGGER searchdb_route BEFORE UPDATE ON searchdb_rollout
    FOR EACH ROW EXECUTE FUNCTION searchdb_route_revision();

CREATE TABLE searchdb_target (
    release text PRIMARY KEY CHECK (release ~ '^[a-z0-9_-]{1,32}$'),
    capture boolean NOT NULL DEFAULT false,
    -- Set when a full jobs export was published on this target.
    built boolean NOT NULL DEFAULT false,
    -- Grows when a jobs build starts, finishes or is lost, so work done against
    -- an earlier index never clears a mark or attests the new one.
    builds bigint NOT NULL DEFAULT 0,
    -- The standby's own attestation, never copied from the writer. state_tasks is
    -- the engine's count when its process state_instance was last confirmed: a
    -- later process that opened with less was restored from an older copy.
    state_id text NOT NULL DEFAULT '',
    state_tasks bigint NOT NULL DEFAULT 0,
    state_instance text NOT NULL DEFAULT '',
    attested_epoch bigint NOT NULL DEFAULT 0,
    attested_seq bigint NOT NULL DEFAULT 0,
    attested_revision bigint NOT NULL DEFAULT 0,
    boundary_at timestamptz,
    heartbeat_at timestamptz,
    -- A full pass compares PostgreSQL with the index in both directions.
    audit_after bigint NOT NULL DEFAULT 0,
    audit_offset bigint NOT NULL DEFAULT 0,
    audit_ids_done boolean NOT NULL DEFAULT false,
    audit_index_done boolean NOT NULL DEFAULT false,
    audit_found bigint NOT NULL DEFAULT 0,
    audit_passes bigint NOT NULL DEFAULT 0,
    -- Mismatches repaired by the last completed pass.
    audit_last_found bigint NOT NULL DEFAULT 0,
    -- Recent removals and returns verified on this target since capture began.
    checked_hidden bigint NOT NULL DEFAULT 0,
    checked_shown bigint NOT NULL DEFAULT 0,
    error text NOT NULL DEFAULT '',
    -- Companies and suggestions are rebuilt as a whole, so freshness is a time.
    companies_built_at timestamptz,
    suggestions_built_at timestamptz
);

CREATE SEQUENCE searchdb_revision;
-- Low half of a standby fence token.
CREATE SEQUENCE searchdb_fence_seq MAXVALUE 4294967294 CYCLE;

-- One pending row per target and job. A fresh revision on every change keeps a
-- delivery from clearing a change that arrived while it was in flight.
CREATE TABLE searchdb_dirty (
    target text NOT NULL REFERENCES searchdb_target ON DELETE CASCADE,
    job_id bigint NOT NULL,
    revision bigint NOT NULL,
    first_revision bigint NOT NULL,
    -- The target must not show this job until the change is delivered.
    removal boolean NOT NULL,
    changed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (target, job_id)
);
CREATE INDEX searchdb_dirty_boundary ON searchdb_dirty (target, first_revision);
CREATE INDEX searchdb_dirty_age ON searchdb_dirty (target, changed_at);
CREATE INDEX searchdb_dirty_removals ON searchdb_dirty (target, job_id) WHERE removal;

-- Jobs turned private or hard-deleted while an engine may still hold them. The
-- gateway excludes them from every jobs read until it sees each engine that can
-- answer drop them, then folds the confirmed row into searchdb_hidden_total.
CREATE TABLE searchdb_hidden (
    job_id bigint PRIMARY KEY,
    revision bigint NOT NULL,
    applied boolean NOT NULL DEFAULT false
);
CREATE INDEX searchdb_hidden_pending ON searchdb_hidden (job_id) WHERE NOT applied;

-- The revisions of folded rows. With those of the rows left it only grows, and it
-- is part of the cache generation.
CREATE TABLE searchdb_hidden_total (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    revisions numeric NOT NULL DEFAULT 0
);
INSERT INTO searchdb_hidden_total DEFAULT VALUES;

-- Full jobs writes whose outcome the gateway does not know yet: recorded before
-- the write is sent and removed once the engine answers. One left behind, by a
-- lost answer or a stopped gateway, is fenced off by raising the engine's token
-- above it. Meanwhile no hidden job it names is confirmed.
CREATE TABLE searchdb_writes (
    -- The gateway process that sent it, and its number there.
    gateway text NOT NULL,
    n bigint NOT NULL,
    release text NOT NULL,
    -- The fence token it carries, 0 while writes are unfenced.
    token bigint NOT NULL,
    job_ids bigint[] NOT NULL,
    PRIMARY KEY (gateway, n)
);

-- Recent hard deletions, closures and reopenings, checked before a handoff.
CREATE TABLE searchdb_visibility (
    job_id bigint PRIMARY KEY,
    visible boolean NOT NULL,
    changed_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX searchdb_visibility_changed ON searchdb_visibility (changed_at);

-- Helpers run with their caller's privileges. Trigger functions act as
-- their owner so a job writer needs no direct access to the rollout tables.
CREATE FUNCTION searchdb_capturing() RETURNS boolean
LANGUAGE sql STABLE SET search_path = pg_catalog, public, pg_temp AS $$
    SELECT EXISTS (SELECT 1 FROM searchdb_target WHERE capture)
$$;

CREATE FUNCTION searchdb_mark(ids bigint[], hidden boolean, skip text DEFAULT NULL) RETURNS void
LANGUAGE sql SET search_path = pg_catalog, public, pg_temp AS $$
    -- Held until the transaction ends and taken before drawing revisions: a
    -- follower's boundary waits for exactly the holders it finds after reading
    -- the sequence, not for unrelated long transactions.
    SELECT pg_advisory_xact_lock_shared(hashtextextended('freehire/searchdb-mark', 0));
    WITH marks AS MATERIALIZED (
        SELECT t.release, k.job_id, nextval('searchdb_revision') AS revision
        FROM searchdb_target t
        CROSS JOIN (SELECT DISTINCT u.job_id FROM unnest(ids) AS u(job_id) WHERE u.job_id IS NOT NULL) k
        WHERE t.capture AND t.release IS DISTINCT FROM skip
        ORDER BY t.release, k.job_id
    )
    INSERT INTO searchdb_dirty AS d (target, job_id, revision, first_revision, removal)
    SELECT release, job_id, revision, revision, hidden FROM marks
    ON CONFLICT (target, job_id) DO UPDATE
        -- Marks may reach the row out of sequence order. Preserve the oldest
        -- boundary and give a late change a fresh delivery token under the lock.
        SET first_revision = LEAST(d.first_revision, excluded.first_revision),
            revision = CASE WHEN excluded.revision > d.revision THEN excluded.revision
                            ELSE nextval('searchdb_revision') END,
            removal = d.removal OR excluded.removal
$$;

-- Queueing and re-queueing in either outbox. Claims and retries do not change id
-- or created_at, so they do not fire.
CREATE FUNCTION searchdb_capture_outbox() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
BEGIN
    IF searchdb_capturing() THEN
        PERFORM searchdb_mark(ARRAY[NEW.job_id], TG_ARGV[0]::boolean);
    END IF;
    RETURN NULL;
END $$;

-- ON CONFLICT DO NOTHING can swallow a later change of a queued job. The writer
-- drain reads it then, and its acknowledgement marks the job again, for every
-- target but the writer itself: the drain clears the writer's own marks.
CREATE FUNCTION searchdb_capture_ack() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
BEGIN
    IF searchdb_capturing() THEN
        PERFORM searchdb_mark(ARRAY[NEW.job_id], NOT EXISTS (
            SELECT 1 FROM jobs
            WHERE id = NEW.job_id AND closed_at IS NULL AND duplicate_of IS NULL AND NOT is_private),
            (SELECT writer FROM searchdb_rollout WHERE singleton));
    END IF;
    RETURN NULL;
END $$;

-- Visibility changes and hard deletions, which cascade away their outbox rows.
CREATE FUNCTION searchdb_capture_job() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
    subject bigint;
    shown boolean;
BEGIN
    IF NOT searchdb_capturing() THEN
        RETURN NULL;
    END IF;
    IF TG_OP = 'DELETE' THEN
        subject := OLD.id;
        shown := false;
        -- The canonical posting's document carries this duplicate's geography.
        PERFORM searchdb_mark(ARRAY[OLD.duplicate_of], false);
    ELSE
        subject := NEW.id;
        shown := NEW.closed_at IS NULL AND NEW.duplicate_of IS NULL AND NOT NEW.is_private;
    END IF;
    PERFORM searchdb_mark(ARRAY[subject], NOT shown);
    INSERT INTO searchdb_visibility (job_id, visible) VALUES (subject, shown)
    ON CONFLICT (job_id) DO UPDATE SET visible = excluded.visible, changed_at = clock_timestamp();
    RETURN NULL;
END $$;

-- A posting that turns private or is hard-deleted may have no queue entry, yet
-- its document must leave every engine and never show meanwhile. A posting that
-- is public again has no queue entry either.
CREATE FUNCTION searchdb_hide_job() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM searchdb_rollout) THEN
        RETURN NULL;
    END IF;
    IF TG_OP = 'UPDATE' THEN
        IF NOT NEW.is_private THEN
            -- Shown again. The new revision moves the cache generation.
            INSERT INTO searchdb_hidden (job_id, revision, applied) VALUES (NEW.id, nextval('searchdb_revision'), true)
            ON CONFLICT (job_id) DO UPDATE SET applied = true, revision = nextval('searchdb_revision');
            IF NEW.closed_at IS NULL AND NEW.duplicate_of IS NULL THEN
                INSERT INTO search_outbox (job_id, job_posted_at) VALUES (NEW.id, COALESCE(NEW.posted_at, NEW.created_at))
                ON CONFLICT (job_id) DO NOTHING;
            END IF;
            RETURN NULL;
        END IF;
    END IF;
    -- A closed or repost document carries its marker already, unless the removal
    -- that would mark it is still queued, or a write that may hold the open
    -- document has not finished. A later such write is hidden by the gateway.
    IF TG_OP = 'UPDATE' OR OLD.closed_at IS NULL AND OLD.duplicate_of IS NULL
            OR EXISTS (SELECT 1 FROM search_delete_outbox WHERE job_id = OLD.id)
            OR EXISTS (SELECT 1 FROM searchdb_writes WHERE OLD.id = ANY(job_ids)) THEN
        INSERT INTO searchdb_hidden (job_id, revision) VALUES (OLD.id, nextval('searchdb_revision'))
        -- Drawn under the row lock, so the sum of revisions only grows.
        ON CONFLICT (job_id) DO UPDATE SET revision = nextval('searchdb_revision'), applied = false;
    END IF;
    -- A dead-lettered removal is retried; one already claimed is left alone.
    INSERT INTO search_delete_outbox AS q (job_id) VALUES (OLD.id)
    ON CONFLICT (job_id) DO UPDATE SET attempts = 0, claimed_at = NULL, failed_at = NULL, last_error = ''
        WHERE q.failed_at IS NOT NULL;
    RETURN NULL;
END $$;

-- A single consumer of the queues: while an upgrade is in progress only the
-- writer release can claim work, so an old timer or restart hook fails loudly.
CREATE FUNCTION searchdb_guard_claim() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
    owner text;
BEGIN
    SELECT writer INTO owner FROM searchdb_rollout WHERE singleton AND phase <> 'idle';
    IF owner IS NOT NULL AND current_setting('freehire.searchdb_release', true) IS DISTINCT FROM owner THEN
        RAISE EXCEPTION 'search queues belong to SearchDB release %', owner
            USING ERRCODE = 'object_not_in_prerequisite_state';
    END IF;
    RETURN NEW;
END $$;

-- jobs: no UPDATE OF list, because a BEFORE trigger derives duplicate_of from
-- other columns.
CREATE TRIGGER searchdb_capture_delete AFTER DELETE ON jobs
    FOR EACH ROW EXECUTE FUNCTION searchdb_capture_job();
CREATE TRIGGER searchdb_capture_visibility AFTER UPDATE ON jobs
    FOR EACH ROW WHEN (
        OLD.closed_at IS DISTINCT FROM NEW.closed_at
        OR OLD.duplicate_of IS DISTINCT FROM NEW.duplicate_of
        OR OLD.is_private IS DISTINCT FROM NEW.is_private)
    EXECUTE FUNCTION searchdb_capture_job();
CREATE TRIGGER searchdb_hide_delete AFTER DELETE ON jobs
    FOR EACH ROW WHEN (NOT OLD.is_private) EXECUTE FUNCTION searchdb_hide_job();
CREATE TRIGGER searchdb_hide_private AFTER UPDATE ON jobs
    FOR EACH ROW WHEN (OLD.is_private IS DISTINCT FROM NEW.is_private) EXECUTE FUNCTION searchdb_hide_job();

CREATE TRIGGER searchdb_capture AFTER INSERT OR UPDATE OF id, created_at ON search_outbox
    FOR EACH ROW EXECUTE FUNCTION searchdb_capture_outbox('false');
CREATE TRIGGER searchdb_guard BEFORE UPDATE OF claimed_at ON search_outbox
    FOR EACH ROW WHEN (NEW.claimed_at IS NOT NULL) EXECUTE FUNCTION searchdb_guard_claim();
CREATE TRIGGER searchdb_capture AFTER INSERT OR UPDATE OF id, created_at ON search_delete_outbox
    FOR EACH ROW EXECUTE FUNCTION searchdb_capture_outbox('true');
CREATE TRIGGER searchdb_guard BEFORE UPDATE OF claimed_at ON search_delete_outbox
    FOR EACH ROW WHEN (NEW.claimed_at IS NOT NULL) EXECUTE FUNCTION searchdb_guard_claim();

CREATE TRIGGER searchdb_capture AFTER INSERT OR UPDATE ON searchdb_acked
    FOR EACH ROW EXECUTE FUNCTION searchdb_capture_ack();
