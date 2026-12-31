-- Two filter words were split (internal/dict/vocab). The category `finance` keeps a company's own
-- books, and `financial_services` takes the work of banks, insurers, payment and investment firms.
-- The level `c_level` keeps the C-suite, and `head`, `director` and `vp` are levels of their own.
-- Whoever chose the old word chose all of it, so this file gives them the new ones. Without it their
-- feed and their alerts would lose those postings in silence once the title rules use the new words.
--
-- The new words also take titles that nothing recognised before: a plain "Director" stated no level,
-- a "Private Equity Associate" had no category. They are added on purpose, to what a search asks for
-- and to what it leaves out: a search from senior up to C-level wants the director in between, and
-- one that leaves out everything above senior does not.
--
-- Scope and rule:
--   * the `category`, `category_exclude`, `seniority` and `seniority_exclude` clauses of every saved
--     search, and user_profiles.specializations and .seniorities. A manually saved search is the
--     user's own query and is normally never rewritten (0221). Here a word in it changed its
--     meaning.
--   * the searches come before the profiles. Deleting an account locks them in that order, and the
--     opposite one could deadlock with it.
--   * the new category goes right after `finance` and the new levels right before `c_level`, the order
--     the SPA writes them in (filtersFromProfile). A profile's alert stays the query the SPA builds
--     from that profile, so its next sync is not an edit. A profile with every level chosen still has
--     every level, which means no filter.
--   * a profile that already holds ten specializations, the cap, keeps its ten, so its feed narrows
--     to a company's own books. Its alert still gains the value, until the next save of the profile
--     rebuilds it.
--   * a clause is read as the SPA writes it: values joined by a comma (raw or %2C), or the key
--     repeated. Every other clause survives untouched.
--   * under `_mode=and` a posting must carry every included value, and it has one category and one
--     level. So only the excluded values are widened there: they apply one by one in every mode.
--   * a query that would outgrow saved_searches_query_check (4000) is skipped: failing it would
--     fail the whole file.
--   * a saved search keeps its query_revision and updated_at: none of this is an edit by the user.
--     A widened include finds everything the old query did, so a match waiting for its digest is
--     still a match. A widened exclude finds less, and such a waiting match may go out once more. A profile's updated_at moves: it is the version that an open feed page and a résumé
--     merge compare before they go on with what they read.
--   * the searches are locked as they are read, so an edit of one of them that lands meanwhile is
--     widened, not overwritten.
--
-- Idempotent: a search or a profile that already holds a new value is skipped. Whoever has one chose
-- it from the new list, so the rest of that choice is theirs too.

WITH widened AS (
    SELECT id,
           regexp_replace(
               query,
               '((?:^|&)' ||
               CASE WHEN query ~* '(?:^|&)category_mode=and(?:&|$)' THEN 'category_exclude' ELSE 'category(?:_exclude)?' END ||
               '=(?:[^&]*(?:%2C|,))?finance)(?=%2C|,|&|$)',
               '\1%2Cfinancial_services',
               'gi') AS query
    FROM public.saved_searches
    WHERE query ~* '(?:^|&)category(?:_exclude)?=(?:[^&]*(?:%2C|,))?finance(?:%2C|,|&|$)'
      AND query !~* '(?:^|&)category(?:_exclude)?=(?:[^&]*(?:%2C|,))?financial_services(?:%2C|,|&|$)'
    FOR NO KEY UPDATE
)
UPDATE public.saved_searches s
SET query = w.query
FROM widened w
WHERE s.id = w.id
  AND s.query <> w.query
  AND char_length(w.query) <= 4000;

WITH widened AS (
    SELECT id,
           regexp_replace(
               query,
               '((?:^|&)' ||
               CASE WHEN query ~* '(?:^|&)seniority_mode=and(?:&|$)' THEN 'seniority_exclude' ELSE 'seniority(?:_exclude)?' END ||
               '=(?:[^&]*(?:%2C|,))?)c_level(?=%2C|,|&|$)',
               '\1head%2Cdirector%2Cvp%2Cc_level',
               'gi') AS query
    FROM public.saved_searches
    WHERE query ~* '(?:^|&)seniority(?:_exclude)?=(?:[^&]*(?:%2C|,))?c_level(?:%2C|,|&|$)'
      AND query !~* '(?:^|&)seniority(?:_exclude)?=(?:[^&]*(?:%2C|,))?(?:head|director|vp)(?:%2C|,|&|$)'
    FOR NO KEY UPDATE
)
UPDATE public.saved_searches s
SET query = w.query
FROM widened w
WHERE s.id = w.id
  AND s.query <> w.query
  AND char_length(w.query) <= 4000;

UPDATE public.user_profiles
SET specializations = specializations[:array_position(specializations, 'finance')]
                      || 'financial_services'::text
                      || specializations[array_position(specializations, 'finance') + 1:],
    updated_at = now()
WHERE 'finance' = ANY (specializations)
  AND NOT 'financial_services' = ANY (specializations)
  AND cardinality(specializations) < 10;

UPDATE public.user_profiles
SET seniorities = seniorities[:array_position(seniorities, 'c_level') - 1]
                  || ARRAY['head', 'director', 'vp']
                  || seniorities[array_position(seniorities, 'c_level'):],
    updated_at = now()
WHERE 'c_level' = ANY (seniorities)
  AND NOT seniorities && ARRAY['head', 'director', 'vp'];
