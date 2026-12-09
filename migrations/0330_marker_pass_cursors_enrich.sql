-- cmd/enrich keeps its resume points here too (enqueue top pass, catalogue pass, reap), as
-- decimal job ids. Comment only.
COMMENT ON TABLE marker_pass_cursors IS
    'Resume point of a machine-owned pass. cmd/reindex: per-company duplicate-marker passes '
    'store the last company a run finished (empty means start from the top); the '
    'search-time-crossings pass stores the RFC 3339 instant its last run covered up to. '
    'cmd/enrich: enrich-enqueue-top, enrich-enqueue-sweep and enrich-reap store a job id.';
