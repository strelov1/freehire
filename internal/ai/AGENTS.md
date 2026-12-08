# internal/ai

Model-backed features, the spend attribution around them, and the plan that bounds them: enrichment, embeddings, the in-app assistant, speech, plan limits. The LLM client itself is NOT here — it is transport, and lives in `platform`.

**Layer 3 of 8.**

May import: `platform`, `dict` — and itself.

Must NOT import: `identity`, `candidate`, `job`, `application`, `search`, `engage`, `ingest`, `api`.

`identity` share this layer, and the ban runs both ways: two blocks that can see each other are one block under two names.

Both directions are enforced. `depguard` in `.golangci.yml` fails on the
offending import line; `internal/platform/arch/layering` holds the same table and
reports the whole graph at once, including imports that exist only in test files.

## Packages

`aiarchetype` `assistant` `autofillagent` `browsertools` `embed` `enrich` `evalkit` `llmkey` `plan` `speech`

## Golden evals

`enrich` and `autofillagent` carry a golden set (`testdata/golden/*.json`): invented inputs, the model answer recorded for each, and the fields a correct answer holds. `golden_test.go` replays the recordings through the real parse and gate code in plain `go test`; `golden_live_test.go` (tag `llmlive`) asks the configured model the same questions and scores them with `evalkit`. `make eval` scores the model and changes nothing, `make eval-record` also rewrites the recordings and each case's score floor, and `EVAL_LIMIT=n` caps the spend. A prompt, schema or model change is checked by `make eval` before it ships; re-record after an intended change and review the fixture diff. Cases use invented people and postings only.
