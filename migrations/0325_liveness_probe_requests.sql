-- Queue of LinkedIn postings a visitor opened while the crawl had not seen them for a while.
-- The API writes a row (best-effort, at most once per 6 h per job); `cmd/liveness -requested`
-- on operator, the only host that reaches the scrapling proxy, claims pending rows and probes
-- them with the LinkedIn pass. probed_at IS NULL means pending.
CREATE TABLE liveness_probe_requests (
    job_id       bigint      PRIMARY KEY REFERENCES jobs (id) ON DELETE CASCADE,
    requested_at timestamptz NOT NULL DEFAULT now(),
    probed_at    timestamptz
);

CREATE INDEX liveness_probe_requests_pending_idx
    ON liveness_probe_requests (requested_at)
    WHERE probed_at IS NULL;
