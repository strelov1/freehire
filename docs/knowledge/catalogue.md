---
type: Reference
title: Catalogue and search flow
description: Locate ingestion, enrichment and search ownership without guessing runtime state.
generated:
  by: claude-code/sonnet-5.6
  at: 2026-12-29T11:37:34Z
sources:
  - resource: ../../cmd/build-suggestions/main.go
  - resource: ../../cmd/reindex-companies/main.go
  - resource: ../../internal/search/search/client_rebuild.go
  - resource: ../../internal/search/search/job_writers.go
  - resource: ../../cmd/search-drain/rollback.go
  - resource: ../../cmd/backfill-derive/search.go
  - resource: ../../cmd/rollup-views/main.go
  - resource: ../../cmd/reindex/time_crossings.go
  - resource: ../../cmd/server/search_backend.go
  - resource: ../../internal/api/handler/facets.go
  - resource: ../../internal/search/search/native.go
  - resource: ../../internal/api/handler/search_searchdb.go
  - resource: ../../web/src/lib/facetModel.ts
  - resource: ../../cmd/search-drain/recovery.go
  - resource: ../../cmd/search-drain/rebuilt.go
  - resource: ../../cmd/search-drain/rebuilt_native_integration_test.go
  - resource: ../../cmd/search-drain/recovery_integration_test.go
  - resource: ../../internal/search/search/jobs_position.go
  - resource: ../../cmd/reindex/main.go
  - resource: ../../cmd/reindex/handover.go
  - resource: ../../migrations/0359_searchdb_recovery.sql
  - resource: ../../migrations/0360_searchdb_bluegreen.sql
  - resource: ../../cmd/search-rollout/main.go
  - resource: ../../cmd/search-rollout/handoff.go
  - resource: ../../cmd/search-rollout/check.go
  - resource: ../../cmd/search-drain/main.go
  - resource: ../../cmd/search-drain/follow.go
  - resource: ../../cmd/search-drain/bluegreen_integration_test.go
  - resource: ../agents/workers/searchdb.md
  - resource: ../agents/workers/search.md
  - resource: ../../internal/api/handler/search_first_page.go
  - resource: ../../internal/search/feed/indexed.go
  - resource: ../../internal/search/search/closure.go
  - resource: ../../docs/agents/public-figures.md
  - resource: ../../internal/platform/db/queries/insights_role_demand.sql
  - resource: ../../internal/ingest/sources/providers/jobsacuk.md
  - resource: ../../internal/ingest/sources/providers/charityjob.md
  - resource: ../../internal/dict/classify/AGENT-REFERENCE-LANGUAGES.md
  - resource: ../../tools/gen-contracts/vocab.go
  - resource: ../../internal/dict/classify/learning.go
  - resource: ../../internal/dict/classify/executive.go
  - resource: ../../internal/ingest/pipeline/pipeline_stream.go
  - resource: ../../internal/dict/classify/finance_tail.go
  - resource: ../../web/src/lib/filterSections.ts
  - resource: ../../internal/job/job/upsert.go
  - resource: ../../internal/platform/db/queries/jobs_linkedin_identity.sql
  - resource: ../../cmd/harvest-linkedin/register.go
  - resource: ../../harvest/linkedin-queries.yml
  - resource: ../../internal/ingest/sources/linkedin_search_options.go
  - resource: ../../internal/ingest/sources/aggregators/wantapply.go
  - resource: ../../internal/ingest/pipeline/pipeline_write.go
  - resource: ../../internal/ingest/sources/providers/linkedin.md
  - resource: ../../internal/ingest/linkimport/native_write.go
  - resource: ../../internal/ingest/linkimport/native_resolve.go
  - resource: ../../internal/ingest/linkimport/native_employer.go
  - resource: ../../internal/ingest/boardcatalog/repository.go
  - resource: ../../internal/ingest/linkimport/linkedin.go
  - resource: ../../internal/api/handler/intake_linkedin.go
  - resource: ../../internal/api/handler/intake_sources.go
  - resource: ../../internal/ingest/contribution/contribution.go
  - resource: ../../cmd/ingest/native_ownership.go
  - resource: ../../internal/job/job/upsert.go
  - resource: ../../internal/ingest/sources/linkedin_related.go
  - resource: ../../internal/ingest/sources/scraplingtier.go
  - resource: ../../internal/platform/scraplingfetch/AGENTS.md
  - resource: ../../cmd/ingest/native_discovery_company.go
  - resource: ../../cmd/ingest/native_discovery.go
  - resource: ../../internal/ingest/boardresolve/company.go
  - resource: ../../cmd/reindex/summary.go
  - resource: https://github.com/strelov1/freehire/blob/c0fc3518d5f25c66f39b069c943fe7a1fab840b9/AGENTS.md
  - resource: https://github.com/strelov1/freehire/blob/c0fc3518d5f25c66f39b069c943fe7a1fab840b9/internal/ingest/AGENTS.md
  - resource: https://github.com/strelov1/freehire/blob/c0fc3518d5f25c66f39b069c943fe7a1fab840b9/internal/search/AGENTS.md
---

The crawl reads boards from PostgreSQL's `boards` catalogue. Source adapters live
in `internal/ingest/sources`; a directory of YAML board files is not the catalogue.
Postings are normalized and upserted with `(source, external_id)` as the dedup key.

Background enrichment uses `enrichment_outbox`; embedding uses `semantic_outbox`.
Search indexing has its own drain and rebuild paths. PostgreSQL stores the
catalogue. Meilisearch serves search documents by default.

The [API](../../cmd/server/search_backend.go) selects its own SearchDB endpoint
and key at startup with `FREEHIRE_SEARCHDB=1`. It bypasses facetd and isolates
cached counts. Restarting with the flag off restores Meilisearch and its facet
routing. Workers keep their own settings and only one drain consumes the queue.
The [native client](../../internal/search/search/native.go) sends search reads
over TCP when `FREEHIRE_NATIVE_ADDR` is set. The web client preserves
`q_prefix` when changing facets and clears it when replacing the query.

An optional [rollback mirror](../../cmd/search-drain/rollback.go) requires
receipts from both jobs indexes before acknowledging a wave. The same
[worker settings](../../internal/search/search/job_writers.go) send direct
view updates and fresh-class expiry to both engines. The daily
[company](../../cmd/reindex-companies/main.go) and
[suggestion](../../cmd/build-suggestions/main.go) workers stream each batch
to both staging indexes in this mode. [Promotion](../../internal/search/search/client_rebuild.go)
waits for both engines before swapping each independently. Rerun the worker
after a partial publication before moving reads.

A bounded [facet backfill](../../cmd/backfill-derive/search.go) reaches the index
through the same queue: `BACKFILL_DERIVE_SEARCH=1` corrects a posting and queues it
for the drain in one transaction.

The [drain](../../cmd/search-drain/recovery.go) records acknowledged job IDs
in PostgreSQL in the same transaction that completes their queue entries.
A restarted or restored search node gets the newer revisions written straight
to its index before reads open. Later runs compare both catalogues for missed
changes. A [full rebuild](../../cmd/reindex/handover.go) loads a second jobs
index and saves the position it started from. The
[drain](../../cmd/search-drain/rebuilt.go) replays the newer IDs into it and
publishes it. See the [rollout guide](../agents/workers/searchdb.md)
for prerequisites, readiness checks and rollback.

A [blue-green engine upgrade](../agents/workers/searchdb.md#blue-green-engine-upgrade)
is a separate mode with two engines and one writer. Clients go through its
[gateway](../../cmd/search-rollout/main.go), only the writer release may claim
queue entries, and the standby runs its own
[follower](../../cmd/search-drain/follow.go), which rebuilds changed documents
from PostgreSQL. The mode does not combine with the rollback mirror. A
[handover](../../cmd/search-rollout/handoff.go), in either direction, checks that
the releases are compatible, pauses writes and moves the writer once the new one
has caught up; reads continue. A promotion also needs the standby to have served
all reads and passed a full audit.

Unfiltered anonymous job search can reuse its first page during Meilisearch
overload. PostgreSQL rechecks cached job visibility before the response.
The search drain timestamps closure markers for Meilisearch retention. A closed
job remains in PostgreSQL for direct links and history.

Matches opens each new feed session at the
[newest job the index holds](../../internal/search/feed/indexed.go). The drain
takes the freshest postings first, so a new posting reaches Matches with its wave,
an hour or two after the crawl. A job that waits longer, usually an old posting on
a newly added board, opens among the rest instead of the new ones.

The [weekly hiring-demand figures](../agents/public-figures.md#weekly-hiring-demand)
use a PostgreSQL snapshot of publication counts by specialty.

## Title classification

The [title dictionaries](../../internal/dict/classify/AGENT-REFERENCE-LANGUAGES.md)
resolve role categories and seniority during ingestion. The [web contract generator](../../tools/gen-contracts/vocab.go)
builds role picker search terms from the shared alias tables.

Work with money has two categories. `finance` is a company's own books, and
`financial_services` is the work of banks, insurers, payment and investment firms.
The [money-word table](../../internal/dict/classify/finance_tail.go) runs after every
other table, so it files only a title that nothing else placed.

C-suite, VP, director and head are four levels. A title that names somebody else's
executive, such as an assistant to a CEO, states none of them; the
[rules](../../internal/dict/classify/AGENT-REFERENCE.md#executive-levels) list the rest.
A crawled posting takes these four levels from its own text: platforms file a sales executive
or a cook under "executive", so the crawl [drops the level they state](../../internal/ingest/pipeline/pipeline_stream.go).

The Specialization picker groups L&D programs, instructional design, digital
learning, and learning strategy under Learning & Development. Selecting the
entire group sends the four category values in one filter change. The skill
dictionary separately tags explicit methods and tools in the description.

## Investigating a missing posting

1. Read [ingest ownership](../../internal/ingest/AGENTS.md) and the relevant adapter.
2. Read [search visibility rules](../../internal/search/AGENTS.md): an open row
   alone does not guarantee index eligibility. Category, body, duplication,
   privacy and source liveness matter.
3. Read [job lifecycle](../agents/job-lifecycle.md) for closing and liveness rules.
4. Find the relevant command in [workers](../agents/workers.md), then inspect its
   implementation and the deployed schedule through [operations](operations.md).

Use current source and observations for a diagnosis; these documents do not
assert queue health, current catalogue size or timer status.

## Summary duplicates

The existing fuzzy marker pass handles conservative WhatJobs summary matching as
well as near-identical descriptions. Its rules and operational limits are in
[the search worker reference](../agents/workers/search.md#whatjobs-summary-duplicates).
This describes the checkout implementation, not a deployed deduplication run.

## LinkedIn as discovery

LinkedIn owns only postings with confirmed on-site application. External applications
resolve to their native ATS identity; verified transfers preserve the Freehire job id and
public slug. Employer website discovery onboards native boards for the existing scheduler,
so the ATS adapter owns subsequent updates and closure. See the
[LinkedIn provider reference](../../internal/ingest/sources/providers/linkedin.md) and
[ownership curator](../agents/workers/ops.md#promote-job-source).

Search the ingest journal for `linkedin_ats_unresolved` to investigate missing ATS
coverage. The reason distinguishes an unresolved Apply destination, an unresolved career
site, a missing employer website, and a detected provider without a usable adapter.
The event includes the LinkedIn posting ID and stores only the hostnames from URLs.
Use observed career hosts as leads when checking coverage.

The shared link intake accepts LinkedIn job URLs. Configured Scrapling transport is applied
only to its LinkedIn adapter; other URL resolvers keep their guarded client. It verifies
the application method before importing, attributes a discovered native board and its
region to the signed-in contributor, and queues unreadable or unverified destinations
without publishing them. A recorded board adopts its provider even after a failed posting
read, while an existing operator pause remains unchanged.

## WantApply partner feed

WantApply (`wantapply`) is read from its keyed partner feed, which covers both of its sites; the
sites themselves are no longer crawled, and the separate Cyprus source is gone. The feed carries
summaries instead of descriptions, and its postings close when it has not been refreshed for about
an hour. See the [provider note](../../internal/ingest/sources/providers/wantapply.md).

## LinkedIn source identity and related discovery

New LinkedIn catalogue rows use the numeric posting id across search keywords and regions.
The shared writer preserves an existing public legacy row's id, slug and saved history by
its exact normalized native URL, including closed rows subject to ordinary rediscovery
policy. A LinkedIn-only URL index covers that closed history. The shared transaction
serializes writes for the same numeric LinkedIn posting before resolving its legacy key;
concurrent discoveries therefore preserve one identity and its original public slug.

A completed bounded search may supplement its primary results with at most twenty
first-level recommendations from one verified public posting page. Each candidate is read
through the normal detail and application-ownership checks, with the same request limiter.
LinkedIn uses the existing Scrapling HTTP proxy route when configured. The provider
reference records the bounded access probes and their limits.

Ownership reconciliation accepts both numeric LinkedIn posting keys and legacy
keyword-scoped keys, so a later external-application transition can reach its native ATS.

## Recurring LinkedIn harvest

`harvest-linkedin --register-searches harvest/linkedin-queries.yml` previews the existing
keyword/market worklist; `--apply` registers pending search boards. The regular ingest
scheduler then owns those searches, using the existing oldest-run-first admission when a
run cannot reach every board. Worklist page/depth and age settings travel with each board; registration can explicitly
override these budgets for new searches using `--pages` and `--jobage`. Repeated registration preserves existing live operator settings. See the
[worker reference](../agents/workers/ingest.md).

## Jobs.ac.uk and CharityJob catalogue identity

[Jobs.ac.uk](../../internal/ingest/sources/providers/jobsacuk.md) uses the posting reference as
its external ID and verifies coverage of the unfiltered listing before reading details.
[CharityJob](../../internal/ingest/sources/providers/charityjob.md) uses its own job ID, verifies
the page sequence and reads descriptions through the crawl-host browser. Both preserve the
listed identity when a detail is temporarily unreadable.
