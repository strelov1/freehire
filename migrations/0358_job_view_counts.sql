-- job_view_counts: each posting's total views, the sum of its job_daily_views rows
-- (uniques + agent_uniques). cmd/rollup-views writes it instead of jobs.view_count.
--
-- Why a table of its own: jobs is 56 GB with 30 indexes, and one day of views touches 8M of
-- its 40M rows. Every +1 rewrote a wide row there, and for a third of them all its index
-- entries: 5.4 ms a row, nearly all of it waiting for pages. By 2026-12-23 one day of logs took
-- more than 24 hours to apply and made a third of the database's WAL. A row here is 36 bytes with
-- one index, and no jobs row is locked, so a whole file goes in one transaction.
--
-- Derived data: a run that finds the table empty fills it from job_daily_views first, so this
-- file copies nothing, and TRUNCATE is how to rebuild it. No foreign key: checking one reads the
-- jobs row this table is here to leave alone, and like job_daily_views a row may outlive its job.
--
-- Nothing writes jobs.view_count any more. jobs_read serves the greater of the two: the old
-- column until the first fill, the table after it, so the figure on a posting never drops.
CREATE TABLE job_view_counts (
    job_id     bigint PRIMARY KEY,
    -- squawk-ignore prefer-bigint-over-int -- served as jobs.view_count was, an int32
    view_count integer NOT NULL
) WITH (fillfactor = 80);

COMMENT ON TABLE job_view_counts IS
    'Total views per posting, the sum of its job_daily_views rows. Written by cmd/rollup-views.';

-- Only jobs_read_all changes: jobs_read selects from it by column, and the columns stay the same.
-- That is this file's only exclusive lock, on a view its readers reach through jobs_read, so they
-- queue behind it and cannot deadlock with it (see internal/platform/migrate/view_lock_order_test.go).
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
    GREATEST(j.view_count, v.view_count)::integer AS view_count,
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
LEFT JOIN LATERAL (
    SELECT x.view_count FROM job_view_counts x WHERE x.job_id = j.id
    LIMIT 1
) v ON true;
