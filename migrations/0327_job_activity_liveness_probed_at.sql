-- Probe memory for the paced liveness passes (cmd/liveness/paced.go). They read struck rows
-- first, then the posting least recently probed, so a bounded run over a pool bigger than its
-- budget reaches a different slice every run instead of re-reading the same live head rows the
-- old uniform shuffle happened to avoid. Never probed (NULL) ranks first. Written once per
-- probed posting by the pass (TouchLivenessProbes), not by the crawl.
ALTER TABLE public.job_activity ADD COLUMN IF NOT EXISTS liveness_probed_at timestamptz;

-- shortcut: NULL means "never probed by a liveness pass", which is also true of rows probed
-- before this column; the first run after deploy re-probes them once and then the order holds.
