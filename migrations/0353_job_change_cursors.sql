-- How far an internal reader of job_changes (0264) has got, so each run reads only the
-- entries written since the last one instead of starting over. One row per reader, keyed by
-- the worker's name; a missing row means "from the beginning of the log".
--
-- The first reader is cmd/sweep-subscription-matches. subscription_matches is the alert
-- ledger: a row per (subscription, job) the matcher ever recorded, kept after delivery so a
-- re-scan cannot record the same posting twice. Nothing removed the row of a posting that had
-- left the listing, so the table only grew. The sweep deletes those rows once the posting has
-- been out of the listing for a grace period, and it finds them in job_changes, which logs
-- exactly the moment a posting stops being listed: work per run follows the closings, not the
-- size of the ledger.
--
-- after_id only moves forward, and only past entries the reader has finished with. job_changes
-- ids are taken inside the writing transaction, so an id can become visible after a higher
-- one; the sweep reads only entries older than its grace period (days), long past any commit.
CREATE TABLE job_change_cursors (
    reader     text PRIMARY KEY,
    after_id   bigint NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

COMMENT ON TABLE job_change_cursors IS
    'Resume point of an internal job_changes reader: the last entry id it finished. '
    'Machine-owned; a missing row means start at the beginning of the log.';
