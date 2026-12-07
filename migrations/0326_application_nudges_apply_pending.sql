-- Widen application_nudges.kind with apply_pending: the candidate tailored a CV for a job
-- (the application sits in 'preparing') and never sent it. Most such applications were
-- never sent at all: of those prepared 30-60 days before 2026-12-07, 58 were applied and
-- 398 expired with the listing still unanswered.

-- squawk-ignore ban-drop-constraint -- replaced by the wider CHECK below in the same transaction; every existing kind stays allowed.
ALTER TABLE public.application_nudges DROP CONSTRAINT IF EXISTS application_nudges_kind_check;

ALTER TABLE public.application_nudges
    -- squawk-ignore constraint-missing-not-valid -- same small one-shot ledger that 0084, 0144 and 0294 widened the same way.
    ADD CONSTRAINT application_nudges_kind_check
    CHECK (kind IN ('follow_up', 'interview_prep', 'job_closed',
                     'auto_apply_submitted', 'auto_apply_blocked', 'auto_apply_failed',
                     'auto_apply_review_ready', 'apply_pending'));
