-- startup.jobs files some German employers as "bei <Name>": its title parser cuts the company out
-- of "… (m/w/d) bei Menlo Systems GmbH" and keeps the preposition. Those postings keyed at
-- bei-menlo-systems, beside the employer they re-list, so the aggregator suppression (which
-- matches on company_slug_folded) never found their ATS twin: on prod 2026-12-08, 1,737 postings
-- under 371 slugs, 1,131 open, 954 of them at an employer with an open first-party posting.
--
-- The adapter now drops the word (sources.startupjobsCompany). A crawl only touches a posting it
-- has already seen, so this moves the stored ones: the name loses "bei ", and the slug becomes
-- the one ingest would now write. That is the stored slug without "bei-" (CompanySlug of
-- "bei X" is "bei-" + CompanySlug of "X"; checked against Go on all 371 names), resolved
-- through company_slug_aliases by its fold exactly as ResolveCompanySlugAliases does.
--
-- Scoped to source = 'startupjobs'. Other bei-* slugs are a romanised 北/倍 in Chinese and
-- Japanese names, and real employers.
--
-- The old slug is recorded as an alias of the new one, so a bei-* company page that search
-- engines indexed answers with a 301, and a later "bei X" from any source keys at X. None of the
-- 371 slugs is an alias already or carries curated company data. The companies catalogue is
-- reconciled at the end of the file.
WITH move AS (
    SELECT old_slug,
           COALESCE((SELECT min(a.canonical_slug) FROM company_slug_aliases a
                     WHERE a.folded_key = replace(cand, '-', '')), cand) AS new_slug
    FROM (
        SELECT DISTINCT company_slug AS old_slug, substr(company_slug, 5) AS cand
        FROM jobs
        WHERE source = 'startupjobs' AND company LIKE 'bei %' AND company_slug LIKE 'bei-_%'
    ) s
), moved AS (
    UPDATE jobs j
    SET company = btrim(substr(j.company, 5)),
        company_slug = m.new_slug,
        company_slug_folded = replace(m.new_slug, '-', ''),
        updated_at = now()
    FROM move m
    WHERE j.source = 'startupjobs' AND j.company LIKE 'bei %' AND j.company_slug = m.old_slug
      AND btrim(substr(j.company, 5)) <> ''
    RETURNING j.id, COALESCE(j.posted_at, j.created_at) AS eff_posted_at,
        j.closed_at IS NULL AND j.duplicate_of IS NULL AND NOT j.is_private AS indexed
), queued AS (
    INSERT INTO search_outbox (job_id, job_posted_at)
    SELECT id, eff_posted_at FROM moved WHERE indexed
    ON CONFLICT (job_id) DO UPDATE
        SET id = DEFAULT, created_at = now(), attempts = 0, last_error = '', failed_at = NULL
)
INSERT INTO company_slug_aliases (alias_slug, canonical_slug, folded_key, reason)
SELECT old_slug, new_slug, replace(old_slug, '-', ''), 'spelling'
FROM move
WHERE new_slug <> old_slug
ON CONFLICT (alias_slug) DO NOTHING;

-- The companies catalogue, as companymerge.Reconcile does after a merge and scoped to the
-- retired bei-* slugs the same way: a moved posting's slug gets a row if it has none (without
-- one GET /companies/<new> is a 404), and an old row no job carries any more is dropped (while
-- it exists GET /companies/bei-<x> FINDS an empty company and answers 200, never reaching the
-- alias and its 301). Two statements after the move, because a data-modifying CTE's writes are
-- invisible to the rest of its own statement.
INSERT INTO companies (slug, name)
SELECT DISTINCT ON (j.company_slug) j.company_slug, j.company
FROM jobs j
WHERE NOT j.is_private
  AND j.company_slug IN (
    SELECT a.canonical_slug FROM company_slug_aliases a
    WHERE a.alias_slug LIKE 'bei-%'
      AND NOT EXISTS (SELECT 1 FROM companies c WHERE c.slug = a.canonical_slug)
  )
ORDER BY j.company_slug, j.created_at DESC, j.id DESC
ON CONFLICT (slug) DO NOTHING;

DELETE FROM companies c
USING company_slug_aliases a
WHERE c.slug = a.alias_slug
  AND a.alias_slug LIKE 'bei-%'
  AND NOT c.is_reference
  AND NOT EXISTS (SELECT 1 FROM jobs j WHERE j.company_slug = c.slug);
