-- One definition of "when did this application last move", for every reader: the
-- tracking board and its drawer, the follow-up nudge and its re-check before send,
-- the weekly application digest and the ghost signal. They each spelled the rule
-- out until now, and they had already drifted: the digest counted mail by
-- application_id as well as job_id, and the board's own orphaned rows could only
-- reach mail by application_id. A reader that names one input the others omit calls
-- an answered application silent, which is a wrong claim about an employer.
--
-- The rule is the board's, unchanged. It measures how long the OTHER SIDE has been
-- quiet: the apply date, the newest linked incoming message, or the employer's
-- newest move in their freehire pipeline (a live stage_set event with source
-- 'employer'), whichever is latest. A stage the candidate typed, a follow-up the
-- candidate sent and a recruiter opening a CV are not replies and stay out (0059, 0060).
--
-- NULL when the row is not an application (applied_at unset): a job merely viewed or
-- saved is waiting on nobody, and the board must be able to tell that apart from
-- "answered promptly". The CASE is load-bearing, not decoration. GREATEST returns NULL
-- only when EVERY argument is NULL, so without it a row with applied_at unset that still
-- has mail or an employer move would report a clock — and one such row is not hypothetical:
-- ClearJobProgress zeroes applied_at on a tracked job and leaves both behind. The board
-- must read such a row as not waiting, and the nudge's re-check before send must not let
-- an old employer move keep a follow-up alive after the candidate cleared their progress.
--
-- Mail is reached the way the board reaches it, which depends on whether the posting
-- still exists. With one, by the posting (e.job_id = a.job_id): that is how the board
-- has always read it, and emails.application_id adds nothing there, because every
-- writer that sets application_id sets job_id with it. Without one, by the application:
-- deleting a posting clears emails.job_id, so posting-keyed mail could not be found,
-- and an answered application would read as silent. This is the board's own split
-- between ListUserJobs and ListOrphanedApplications, stated once.
--
-- STABLE, not IMMUTABLE: it reads other tables. SQL, not plpgsql: it is one
-- expression, and the planner can inline it.
CREATE FUNCTION application_last_activity(a applications) RETURNS timestamptz
LANGUAGE sql STABLE PARALLEL SAFE
AS $$
 SELECT CASE WHEN a.applied_at IS NOT NULL THEN
          GREATEST(a.applied_at,
                (SELECT max(e.received_at)
                   FROM emails e
                  WHERE e.user_id = a.user_id
                    AND e.deleted_at IS NULL AND e.direction = 'incoming'
                    AND (e.job_id = a.job_id
                         OR (a.job_id IS NULL AND e.application_id = a.id))),
                (SELECT max(ev.occurred_at)
                   FROM application_events ev
                  WHERE ev.application_id = a.id
                    AND ev.kind = 'stage_set'
                    AND ev.source = 'employer'
                    AND ev.retracted_at IS NULL))
        END
$$;

-- Whether an application is still waiting on a reply: it was applied to, its stage
-- accrues silence (the same stages silence.ThresholdDays knows — an unset stage is
-- still an application), and its posting is open. A closed application is settled by
-- SettleClosedApplications and is nobody's to chase: the follow-up nudge has always
-- excluded closed postings, and the weekly digest now reads the same rule instead of
-- listing closed applications among the follow-ups it offered.
--
-- No posting is not closed. An application whose posting was deleted stays on the
-- board and still has an employer to hear back from.
CREATE FUNCTION application_awaits_reply(a applications) RETURNS boolean
LANGUAGE sql STABLE PARALLEL SAFE
AS $$
 SELECT a.applied_at IS NOT NULL
    AND (a.stage IS NULL OR a.stage IN ('preparing', 'applied', 'screening', 'responded', 'interview', 'offer'))
    AND NOT EXISTS (SELECT 1 FROM jobs j WHERE j.id = a.job_id AND j.closed_at IS NOT NULL)
$$;
