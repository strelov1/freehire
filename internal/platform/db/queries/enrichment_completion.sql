-- name: HasEnrichmentCompletionClaim :one
SELECT EXISTS (
    SELECT 1 FROM enrichment_outbox
    WHERE id = sqlc.arg(outbox_id)::bigint
      AND job_id = sqlc.arg(job_id)::bigint
      AND target_version = sqlc.arg(target_version)::int
);
