-- An answer preview was computed once and never again. A preview resolved before the
-- resolver learned to answer a question (or before the candidate answered it themselves)
-- kept asking the candidate for it, so an entry that would now go out on its own sat
-- awaiting a review nobody needed to give.
--
-- preview_version: the resolver version that computed resolved_preview
-- (atsapply.PreviewResolverVersion). ClaimAutoApplyPreviewBatch re-claims an undecided entry
-- whose preview is older than the running version. 0 for every preview computed before this
-- column existed, so the first deploy refreshes them all.
--
-- previewed_at: when resolved_preview was written. ClaimAutoApplyPreviewBatch re-claims an
-- undecided entry whose candidate saved a screening answer after it. NULL until the next
-- preview write.
--
-- Expansive: apply before deploying the binary that writes them. The default is a constant,
-- so neither column rewrites the table.
-- squawk-ignore prefer-bigint-over-int -- a small version counter, bumped by hand
ALTER TABLE public.auto_apply_queue ADD COLUMN IF NOT EXISTS preview_version integer NOT NULL DEFAULT 0;
ALTER TABLE public.auto_apply_queue ADD COLUMN IF NOT EXISTS previewed_at timestamptz;
