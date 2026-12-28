-- name: ExistingExternalIDs :many
-- Seen-set for a hydrating source (see source-ingest): all external_ids stored for one
-- provider, so an adapter with expensive per-posting detail (justjoin, ~20k live offers)
-- fetches detail only for postings the catalogue does not already have. Closed rows are
-- included — a closed posting is still "seen" (no need to re-fetch its detail; a reappearance
-- reopens it via the upsert regardless). Keyed by source alone; the caller namespaces the
-- adapter's raw posting id to match the stored external_id.
--
-- is_tech rides along because a hydrating crawl re-lists a posting without its description: it is
-- the evidence the catalogue filter reads, and only the stored row still has it.
--
-- A row with NO description is not fully ingested — its one detail fetch failed and, because
-- being stored is what makes a posting "seen", nothing would ever retry it: the body would be
-- missing for the row's whole life (freehire#1866 found ~3.3k such live rows across the
-- hydrating sources). Such a row is therefore withheld from the seen-set until
-- hydration_cutoff, which re-offers it for detail exactly as if it were new; past the cutoff it
-- counts as seen again, so a posting the source genuinely publishes with no body stops costing
-- a detail request every crawl forever.
--
-- A row whose stored BODY has gone stale is withheld too, so the crawl re-reads a posting the
-- employer has since edited — the one way an edit reaches a catalogue where being stored is
-- what stops a posting from ever being fetched again. Stale means hydrated_at older than
-- body_refresh_cutoff, NULL (never checked) included. body_refresh_slot bounds the cost: a
-- posting belongs to one slot for its life (hashtext is deterministic within a database), so a
-- run re-reads roughly 1/body_refresh_slices of the stale rows instead of facing a hydrating
-- provider's whole catalogue at once — 1.27M postings on workday. A slot of -1 never matches
-- any row, which is how the caller expresses "disabled" without a second query.
--
-- hashtext is cast to bigint before abs(): abs() of int4's most negative value raises.
--
-- A row whose stored application deadline has passed, but no earlier than
-- deadline_recheck_from, is withheld as well. The listing carries no deadline (EURES states it
-- only on the detail), so a re-listed posting's touch would close it on the stored date even
-- when the employer has since extended it; re-reading the detail lets the upsert store the
-- current date and reopen the row. Bounded, because a source that keeps listing an expired
-- posting would otherwise cost a detail request on every crawl for good. Past the bound the row
-- is withheld on one day of the week, expired_reread_slot (hashed as the body slot is), until it
-- has been read that day (expired_reread_cutoff): employers republish a vacancy under its old id
-- weeks after the deadline. That stamp is read by a scalar subquery and not EXISTS, which the
-- planner may turn into a hash of all of job_activity (42M rows) for a large source. Written as an
-- OR over the kept cases rather than NOT over the withheld ones: a NULL deadline (most sources)
-- would make the NOT form NULL and drop the row from the set.
--
-- The read is shaped to stay index-only, because it covers the provider's every stored row
-- (linkedin's ~640k, closed ones included) and visiting the jobs heap for each made it the
-- heaviest disk reader on prod. Every jobs column it tests or returns is in
-- jobs_source_extid_seen_cover_idx (migration 0343) except description, so the body test is
-- turned around: the rows it withholds (this provider's, body-less, younger than
-- hydration_cutoff) are collected once from the small partial jobs_bodyless_source_created_idx
-- (0342) and excluded by id. description is NOT NULL and id never is, so that is exactly the
-- (description <> '' OR created_at < hydration_cutoff) it replaces. The
-- body-refresh and expired arms probe job_activity only for a row in this run's slot: hydrated_at
-- is job_activity's, and a missing activity row reads as never checked (stale), as the LEFT JOIN
-- this replaced did. Keep every predicate on j to indexed columns, or each row goes back to the
-- heap; re-EXPLAIN on linkedin-sized data.
SELECT j.external_id, j.is_tech FROM jobs j
WHERE j.source = sqlc.arg(source)
  AND j.id NOT IN (SELECT bodyless.id FROM jobs bodyless
                   WHERE bodyless.source = sqlc.arg(source)
                     AND bodyless.created_at >= sqlc.arg(hydration_cutoff)
                     AND bodyless.description = '')
  AND (abs(hashtext(j.external_id)::bigint) % sqlc.arg(body_refresh_slices)::bigint
          <> sqlc.arg(body_refresh_slot)::bigint
       OR EXISTS (SELECT 1 FROM job_activity a
                  WHERE a.job_id = j.id AND a.hydrated_at >= sqlc.arg(body_refresh_cutoff)))
  AND (j.application_deadline IS NULL
       OR j.application_deadline >= (now() AT TIME ZONE 'UTC')::date
       OR (j.application_deadline < sqlc.arg(deadline_recheck_from)::date
           AND (abs(hashtext(j.external_id)::bigint) % sqlc.arg(expired_reread_slices)::bigint
                   <> sqlc.arg(expired_reread_slot)::bigint
                OR (SELECT a.hydrated_at FROM job_activity a
                    WHERE a.job_id = j.id) >= sqlc.arg(expired_reread_cutoff))));

-- name: ExistingExternalIDsByBoard :many
-- Seen-set of ONE board of a multi-board provider. The lookup runs once per crawled board, so a
-- provider-wide read is unaffordable where the provider is large: on workday it returns 1.27M ids
-- in ~168s, against ~1.8s for a board's own 25k.
--
-- Matched as the byte-wise range ['<board>:', '<board>;') — exactly the ids starting with
-- '<board>:', as ';' follows ':' — written with text_pattern_ops' own operators so it rides
-- jobs_source_extid_pattern_idx (source, external_id text_pattern_ops). Not LIKE: pgx prepares the
-- statement, and once Postgres switches it to a generic plan a parameter LIKE yields no index
-- bounds, so a board's lookup filtered the provider's every row (minutes on workday). Not the
-- plain < and >= either: under the database's collation punctuation carries only a secondary
-- weight, so that range returns nothing at all.
--
-- hydration_cutoff withholds a still-body-less row from the seen-set so its detail is retried,
-- and the body_refresh_* arm withholds one whose stored body has gone stale so an employer's
-- edit is re-read, and the deadline arm re-reads a posting whose stored deadline has passed;
-- see ExistingExternalIDs for all three.
--
-- Index-only for the same reasons and in the same shape as ExistingExternalIDs; keep the two
-- predicates identical.
SELECT j.external_id, j.is_tech FROM jobs j
WHERE j.source = sqlc.arg(source)
  AND j.external_id ~>=~ (sqlc.arg(board)::text || ':')
  AND j.external_id ~<~ (sqlc.arg(board)::text || ';')
  AND j.id NOT IN (SELECT bodyless.id FROM jobs bodyless
                   WHERE bodyless.source = sqlc.arg(source)
                     AND bodyless.created_at >= sqlc.arg(hydration_cutoff)
                     AND bodyless.description = '')
  AND (abs(hashtext(j.external_id)::bigint) % sqlc.arg(body_refresh_slices)::bigint
          <> sqlc.arg(body_refresh_slot)::bigint
       OR EXISTS (SELECT 1 FROM job_activity a
                  WHERE a.job_id = j.id AND a.hydrated_at >= sqlc.arg(body_refresh_cutoff)))
  AND (j.application_deadline IS NULL
       OR j.application_deadline >= (now() AT TIME ZONE 'UTC')::date
       OR (j.application_deadline < sqlc.arg(deadline_recheck_from)::date
           AND (abs(hashtext(j.external_id)::bigint) % sqlc.arg(expired_reread_slices)::bigint
                   <> sqlc.arg(expired_reread_slot)::bigint
                OR (SELECT a.hydrated_at FROM job_activity a
                    WHERE a.job_id = j.id) >= sqlc.arg(expired_reread_cutoff))));

