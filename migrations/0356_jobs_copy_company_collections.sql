-- jobs.collections is a copy of the company's curated-collection set (companies.collections), kept
-- so search can filter postings by it. No writer of a posting filled it: a new posting had no tags
-- until cmd/import-collections, once a week, copied them in one pass over the whole table. That pass
-- outgrew its four hours, and on 2026-12-23 729,117 open postings (4%) differed from their company,
-- nearly all of them without any tag.
--
-- So a posting takes its company's set when it is written, when it moves to another company and when
-- it reopens (the weekly pass leaves closed postings alone). A trigger rather than a clause in each
-- writer: a dozen statements write company_slug or reopen a posting. An insert pays one
-- primary-key lookup, an update of these columns one comparison.
--
-- A change of the company's own set is the importer's to copy (ListJobsWithOutdatedCollections).
-- No companies row means no tags.
CREATE OR REPLACE FUNCTION public.jobs_copy_company_collections() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    NEW.collections := COALESCE(
        (SELECT c.collections FROM companies c WHERE c.slug = NEW.company_slug), '{}');
    RETURN NEW;
END;
$$;

-- The WHEN keeps a set the insert states itself.
CREATE TRIGGER jobs_copy_company_collections_ins
    BEFORE INSERT ON public.jobs
    FOR EACH ROW
    WHEN (NEW.collections = '{}')
    EXECUTE FUNCTION public.jobs_copy_company_collections();

CREATE TRIGGER jobs_copy_company_collections_upd
    BEFORE UPDATE OF company_slug, closed_at ON public.jobs
    FOR EACH ROW
    WHEN (
        OLD.company_slug IS DISTINCT FROM NEW.company_slug
        OR (OLD.closed_at IS NOT NULL AND NEW.closed_at IS NULL)
    )
    EXECUTE FUNCTION public.jobs_copy_company_collections();
