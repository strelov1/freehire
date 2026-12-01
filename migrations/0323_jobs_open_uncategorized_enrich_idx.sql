-- migrate: no-transaction
-- ClaimUncategorizedEnrichmentBatch claims queue entries whose job the title dictionary left
-- without a category, freshest first, ahead of the rest of the queue: the model's answer is
-- the only category those postings can get (#4412), and ~3M of them sat behind ~5M others.
-- enriched_at IS NULL drops a job from the index once the model has answered (the column
-- stays empty, so category = '' alone would keep it here and every claim would walk past an
-- ever-growing set of finished jobs). The other predicates mirror the enqueue gate.
CREATE INDEX CONCURRENTLY IF NOT EXISTS jobs_open_uncategorized_enrich_idx
    ON public.jobs (COALESCE(posted_at, created_at) DESC, id DESC)
    WHERE closed_at IS NULL AND duplicate_of IS NULL AND category = ''
      AND enriched_at IS NULL AND description <> '';
