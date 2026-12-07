-- migrate: no-transaction
--
-- 'twin_closed' closes a posting that only RELAYS another site's vacancy (a Telegram post
-- whose link is an Ashby, Lever or SmartRecruiters page) once the catalogue's own row for
-- that same posting — its native twin — has been closed by evidence. The relay row has no
-- close signal of its own: no crawl re-visits it and a probe of its URL cannot be trusted
-- for those hosts, so until now only the 45-day age guess reached it.
--
-- Its own label so the set stays findable and restorable, like every other mechanism. It
-- is deliberately absent from insights' real-close lists: the native twin's close already
-- counts there, and counting the relay too would double one vacancy.
--
-- Same large-table remedy as 0212: DROP + re-ADD ... NOT VALID, then VALIDATE.
ALTER TABLE public.jobs
    DROP CONSTRAINT IF EXISTS jobs_closed_reason_check;

ALTER TABLE public.jobs
    ADD CONSTRAINT jobs_closed_reason_check CHECK (closed_reason = ANY (ARRAY[
        ''::text,                     -- closed before the column existed; unknown
        'unseen'::text,               -- dropped off a board we crawl (CloseUnseenJobs / …BySource)
        'feed_removed'::text,         -- a streaming source reported it taken down
        'moderated'::text,            -- a moderator closed it
        'probe_expired'::text,        -- two consecutive expired liveness probes
        'expired'::text,              -- age rule: no close signal exists for this source
        'board_unreachable'::text,    -- chronic-board safety net: no successful crawl in 60+ days
        'feed_empty'::text,           -- empty-feed safety net: crawls succeed, feed carries nothing
        'source_misattributed'::text, -- what we stored about it is wrong and unrepairable in place
        'employer_closed'::text,      -- a verified employer closed their own self-published vacancy
        'board_retired'::text,        -- a curator retired the board it was crawled from
        'ats_covered'::text,          -- an aggregator copy of an employer we crawl first-hand
        'board_gone'::text,           -- the platform said the board itself is gone
        'native_source_pending'::text,
        'employer_deleted'::text,      -- the employer deleted their own vacancy (0318)
        'twin_closed'::text           -- the catalogue's native row for the same posting was closed
    ])) NOT VALID;

ALTER TABLE public.jobs
    VALIDATE CONSTRAINT jobs_closed_reason_check;
