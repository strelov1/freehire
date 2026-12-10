-- hours_per_week_min / hours_per_week_max: the weekly working hours a posting states,
-- read from its title and description by internal/job/jobfacts.HoursPerWeek ("20 hours per
-- week", "10-20 hrs/week", "up to 30 hours a week", "20 Std./Woche"). Equal for a single
-- figure; hours_per_week_max is NULL for a floor ("at least 20 hours a week") and
-- hours_per_week_min is NULL for a ceiling ("up to 30"). Both NULL means the posting states
-- no weekly figure, never "zero hours" and never "full time": "part-time" alone fills neither.
-- The derivation keeps both within 1..80.
--
-- Expansive: apply before deploying the binary that reads them. Nullable with no default, so
-- adding them is catalog-only (no table rewrite). Existing rows read NULL until
-- the next backfill-derive and reindex fill them; new and re-crawled postings carry them from
-- the deploy on.
--
-- jobs_read_all gains the two columns at its end, and jobs_read is replaced over it because
-- its `SELECT *` was frozen at creation (migration 0320).
--
-- The views are locked first, in their readers' order (jobs_read, then jobs_read_all and the
-- tables under it), so reads in flight queue behind the migration instead of deadlocking
-- against the ALTER TABLE's lock on jobs (see internal/platform/migrate/view_lock_order_test.go).
-- The locks sit in a DO block: cmd/migrate runs this file in one transaction, which holds them
-- to its end, while initdb and testdb apply it through psql in autocommit, where a top-level
-- LOCK is an error and a fresh database has no reader to queue anyway.
DO $$
BEGIN
    LOCK TABLE public.jobs_read IN ACCESS EXCLUSIVE MODE;
    LOCK TABLE public.jobs_read_all IN ACCESS EXCLUSIVE MODE;
END
$$;
-- squawk-ignore prefer-bigint-over-int -- an hours count bounded to 1..80, like experience_years_min
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS hours_per_week_min integer;
-- squawk-ignore prefer-bigint-over-int -- as above
ALTER TABLE jobs ADD COLUMN IF NOT EXISTS hours_per_week_max integer;

CREATE OR REPLACE VIEW jobs_read_all AS
SELECT
    j.id,
    j.source,
    j.external_id,
    j.url,
    j.title,
    j.company,
    j.location,
    j.remote,
    j.description,
    j.posted_at,
    j.created_at,
    j.updated_at,
    j.company_slug,
    j.enrichment,
    j.enriched_at,
    j.enrichment_version,
    j.public_slug,
    j.closed_at,
    j.countries,
    j.regions,
    j.work_mode,
    j.skills,
    j.seniority,
    j.category,
    j.created_by,
    j.updated_by,
    j.posting_language,
    j.employment_type,
    j.education_level,
    j.experience_years_min,
    j.collections,
    j.content_hash,
    j.english_level,
    j.cities,
    j.view_count,
    j.applied_count,
    j.role_fingerprint,
    j.semantic_embedded_model,
    j.semantic_embedded_hash,
    j.duplicate_of,
    j.is_tech,
    j.salary_min_manual,
    j.salary_max_manual,
    j.salary_currency_manual,
    j.salary_period_manual,
    j.upvote_count,
    j.downvote_count,
    j.ats_absent_at,
    j.closed_reason,
    j.is_private,
    j.salary_min_source,
    j.salary_max_source,
    j.salary_currency_source,
    j.salary_period_source,
    j.company_slug_folded,
    j.duplicate_of_aggregator,
    j.duplicate_of_role,
    j.duplicate_of_fuzzy,
    j.requires_clearance,
    j.requirements_derived,
    j.ai_interview_reports,
    j.metros,
    j.semantic_embedded_input_hash,
    j.via_recruiter,
    j.clearance_levels,
    j.equity,
    j.perks,
    j.application_deadline,
    j.engagement,
    a.last_seen_at,
    a.hydrated_at,
    COALESCE(a.liveness_strikes, 0)::integer AS liveness_strikes,
    j.team,
    j.application_url,
    j.hours_per_week_min,
    j.hours_per_week_max
FROM jobs j
-- Keep each lookup parameterized by the posting. A flattened LEFT JOIN can
-- merge-scan activity from its first ID for every page of a keyset scan.
LEFT JOIN LATERAL (
    SELECT x.last_seen_at, x.hydrated_at, x.liveness_strikes
    FROM job_activity x WHERE x.job_id = j.id
    LIMIT 1
) a ON true
;

CREATE OR REPLACE VIEW jobs_read AS
SELECT * FROM jobs_read_all
WHERE closed_reason <> 'employer_deleted';
