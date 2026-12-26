-- The category `finance` was split in two (internal/dict/vocab): it keeps every company's own
-- books, and the new `financial_services` takes the work of banks, insurers, payment, lending and
-- investment firms. Whoever chose `finance` before the split chose both, so this file gives them
-- the second value. Without it their feed and their alerts would lose those postings in silence.
--
-- Scope and rule:
--   * user_profiles.specializations, and the `category` and `category_exclude` clauses of every
--     saved search. A manually saved search is the user's own query and is normally never
--     rewritten (0221). Here a word in it changed its meaning, and the addition keeps what the
--     search has always found, or always left out.
--   * the new value goes right after `finance` in both tables, so a profile's alert stays the query
--     the SPA builds from that profile (filtersFromProfile) and its next sync is not an edit.
--   * a profile that already holds ten specializations, the cap, keeps its ten, so its feed narrows
--     to a company's own books. Its alert still gains the value, until the next save of the profile
--     rebuilds it.
--   * a clause is read as the SPA writes it: values joined by a comma (raw or %2C), or the key
--     repeated. Every other clause survives untouched.
--   * a search for postings of every category at once (category_mode=and) is skipped: a posting has
--     one category, so a second value would leave it empty.
--   * a query that would outgrow saved_searches_query_check (4000) is skipped: failing it would
--     fail the whole file.
--   * query_revision and updated_at are deliberately untouched. The new query finds everything the
--     old one did, so a match waiting for its digest is still a match, and none of this is an edit
--     by the user.
--
-- Idempotent: a list that already holds `financial_services` is skipped.

UPDATE public.user_profiles
SET specializations = specializations[:array_position(specializations, 'finance')]
                      || 'financial_services'::text
                      || specializations[array_position(specializations, 'finance') + 1:]
WHERE 'finance' = ANY (specializations)
  AND NOT 'financial_services' = ANY (specializations)
  AND cardinality(specializations) < 10;

WITH rewritten AS (
    SELECT id,
           regexp_replace(
               query,
               '((?:^|&)category(?:_exclude)?=(?:[^&]*(?:%2C|,))?finance)(?=%2C|,|&|$)',
               '\1%2Cfinancial_services',
               'gi') AS query
    FROM public.saved_searches
    WHERE query ~* '(?:^|&)category(?:_exclude)?=(?:[^&]*(?:%2C|,))?finance(?:%2C|,|&|$)'
      AND query !~* '(?:^|&)category(?:_exclude)?=(?:[^&]*(?:%2C|,))?financial_services(?:%2C|,|&|$)'
      AND query !~* '(?:^|&)category_mode=and(?:&|$)'
)
UPDATE public.saved_searches s
SET query = r.query
FROM rewritten r
WHERE s.id = r.id
  AND char_length(r.query) <= 4000;
