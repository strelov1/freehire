# internal/platform

Infrastructure with no opinion about jobs, candidates or hiring: the generated SQL layer and pool, the cron-worker plumbing, outbox and cache primitives, HTTP and blob clients, the LLM transport, and the small shared utilities. Nothing here knows what a vacancy is.

**Layer 1 of 8.**

May import: nothing else under `internal/`. This is the bottom.

Must NOT import: `dict`, `ai`, `identity`, `candidate`, `job`, `application`, `search`, `engage`, `ingest`, `api`.

Both directions are enforced. `depguard` in `.golangci.yml` fails on the
offending import line; `internal/platform/arch/layering` holds the same table and
reports the whole graph at once, including imports that exist only in test files.

## Packages

`aigateway` `arch/layering` `blobstore` `cache` `config` `database` `db` `externalid` `flexjson` `htmltext` `isoweek` `jev` `json` `llm` `llmschema` `llmschematest` `mailmeta` `migrate` `modroot` `observability` `outbox` `pgconv` `pgerr` `regexp` `safehttp` `stringset` `testdb` `tokencrypt` `tracerlink` `worker`

`regexp` and `json` are the only place the repository picks its regexp engine and JSON codec
(moego today); every other package imports them instead of `regexp`, `encoding/json` or moego,
and `depguard` (`regexp-json-facades`) enforces it. Swapping the engine back to the standard
library is a one-line import change in each.

`tracerlink` names a CV in its vocabulary and reads as the exception to the line above. It is not one, and the argument for keeping it here sits beside its entry in [arch/layering/blocks.go](arch/layering/blocks.go) — read it before moving the package.
