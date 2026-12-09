# CI gates and linters

What each check beyond `go build`/`go vet`/`go test` enforces, how to pass it, and its
escape hatch. Read the entry before touching what it guards. The root
[AGENTS.md](../../AGENTS.md) keeps a one-line summary of each.

## Migrations: `pnpm check:sql`

Never edit an applied migration; add a new file. `pnpm check:sql`
(`scripts/check-migrations.mjs`) fails when a change modifies, deletes or renames a migration
main already holds, unless a commit in the change carries a `Migration-Edit: <reason>`
trailer — for the rare edit that is right (a comment, a file that never ran anywhere). A
migration the branch itself added is new at the merge base, so editing it is never caught.
With no arguments it compares the merge base with `HEAD`, so before a commit it sees neither
uncommitted edits nor a new file; the pre-commit hook passes staged paths, which lints them
but skips the immutability check. Lint a new file explicitly with
`node scripts/check-migrations.mjs migrations/<file>.sql`.

The same script lints (squawk) only the migrations a change ADDS — the applied history holds
many findings that stay, because rewriting an applied file is a worse hazard than any of
them. Whether a file runs inside a transaction is a property of the FILE (the
`migrate: no-transaction` marker, which must be a comment line of its OWN in the leading
comment block, before the first statement — quoted inside a sentence it does not count), so the check runs two passes; `.squawk.toml` carries the
argument. Suppress a rule with `-- squawk-ignore <rule-name>` on the line before the
statement, with the reason beside it.

## Migration numbers: `pnpm check:migration-numbers`

A migration's numeric prefix is how people name it, and 69 prefixes were already shared
when the check landed (`0144` seven times, `0135` five times, and the rest of that set).
Initdb and `cmd/migrate` order by the whole filename and record that filename, so the
history is applied and must not be renumbered. `pnpm check:migration-numbers`
(`scripts/check-migration-numbers.mjs`, the `migrations` CI job) reads every
`migrations/*.sql` and fails when a prefix is used more times than
`ALLOWED_DUPLICATE_COUNTS` records. The map is those existing duplicate prefixes, each
with its file count, so the current tree passes and one more file on `0144` — or two
new files sharing a fresh number — does not. A prefix used once is not listed. The
escape hatch for a corrective file that must sort beside an immutable migration is to
update that count in the same change and say why; [the SQL notes](../../internal/platform/db/AGENTS.md)
still require the filename order and forbid repeating a data copy.

**What it cannot see: another pull request's file.** The job reads the tree it is checked
out with, so two pull requests that each add `0309_*.sql` both pass, and the second to
merge lands a duplicate on main (0309 on 2026-11-24, 0283 on 2026-11-18). Fix the file that
second pull request added, never the one already on main: the latter may have run in
production, and a red run on main does not hold back a deploy. Check `schema_migrations`
for the added file before choosing how. Rename it to the next free number while it has run
nowhere; once it has run somewhere, keep its filename and raise its count in
`ALLOWED_DUPLICATE_COUNTS`, saying why. The check stays red until that count is raised,
because both files remain in the tree. If the migration did something wrong, undo it in a
new migration. On a push to main the failure names that file, and only it: an unrelated
migration the same push added is not named. A pull request run passes no base and so names
none; the verdict is the same either way.

Closing the window is a repository setting, not code, and is not on yet: make `migrations`
a required check on main and turn on "Require branches to be up to date before merging",
so a pull request is re-checked against the main it merges into.

## Generated SQL layer: `make sqlc`

`internal/platform/db/` is generated: edit `internal/platform/db/queries/*.sql` and run
`make sqlc`. The pre-commit hook and the `sqlc` CI job regenerate and diff, so a query
edited without regenerating fails. Both use `make sqlc`, which holds the only version pin —
a second pin would drift and look exactly like stale code.

## Dead JS code: `pnpm check:dead`

knip (the `dead-code` CI job) gates **everything it reports — files, dependencies, binaries
AND exports** across `web/`, `design-system/` and the root scripts. An exported name nothing
imports fails the build, an exported *type* included; `knip.config.js` argues why. The
deliberate exemptions carry a JSDoc `@public` tag beside the code rather than an entry in the
config. CI only: knip needs both packages' dependencies installed, and a fresh worktree
usually has neither.

## Dead Go code: `deadcode`

`deadcode -test -tags=integration,llmlive ./...` (the `dead-code-go` CI job) builds the whole
call graph and reports what no binary and no test can reach. **Both flags are
load-bearing.** Without the tags it does not parse the build-tagged tests and calls their
helpers dead — the same blindness `.golangci.yml`'s `run.build-tags` documents for depguard.
Without `-test` every test-only helper is dead. It cannot see a function whose only caller is
its own test; that still needs a reviewer. Locally:
`go install golang.org/x/tools/cmd/deadcode@v0.52.0` — with a toolchain at least as new as
go.mod's `go` directive, or it reports "package requires newer Go version" instead of
findings.

## Workflows: actionlint and zizmor

`.github/workflows/` is linted by `actionlint` (the `workflows` CI job, which also runs
shellcheck over every `run:` block) and audited by `zizmor --offline` in the same job. Every
`uses:` is pinned to a commit SHA with a `# vX.Y.Z` comment, which Dependabot moves together;
a new action goes in the same way or zizmor fails. `actions/checkout` takes
`persist-credentials: false` unless a later step pushes. A finding wrong for one line carries
`# zizmor: ignore[<audit>]` with the reason beside it. Nothing else reads a workflow until
GitHub runs it, so a mistake in one that fires on a tag or a schedule surfaces late.

### Automated code review

`code-review.yml` runs OpenCodeReview on new non-draft PRs and pushes. A repository
owner, member or collaborator can request another review with a standalone `@codereview`
mention in a PR comment. Manual dispatch accepts an open PR number, including a draft.
Unrelated comments never cancel a running review. Findings appear with file/line locations
in a sticky PR summary; they do not approve or merge the PR.

Actions secrets `OCR_LLM_URL` (the complete chat-completions endpoint) and
`OCR_LLM_AUTH_TOKEN` supply the private gateway connection. The optional Actions variable
`OCR_LLM_MODEL` defaults to `mid`. Never put the endpoint or credential in this repository.
The CLI version is pinned. Checkout uses the trusted workflow commit; PR changes are read
from git objects without executing PR code. The runner captures all provider output,
redacts connection settings from findings, and publishes a generic message on failure.
Incomplete reviews fail the check. No raw result/log artifacts are uploaded. Automatic
and comment triggers only become active after the workflow is on the default branch.

## Instruction files and Markdown: agnix, rumdl, `pnpm check:links`

- **agnix** `--strict` (the `docs` CI job) lints every AGENTS.md: an unclosed code fence
  turns the rest of the file into one code block, invisible to a reader skimming the
  rendered file. CDX-AG-009 caps each AGENTS.md at 32 KiB. `.agnix.toml` argues every rule
  it turns off.
- **[rumdl](https://github.com/rvben/rumdl)** (the `docs` CI job, and a pre-commit hook on
  staged `*.md` that steps aside when the binary is missing; `.mise.toml` pins the version)
  catches an unclosed fence, a skipped heading level, a malformed table or list, a duplicate
  heading. `.rumdl.toml` excludes `openspec/changes/archive/**` and the generated
  `docs/API*.md` and argues every rule it turns off; turn a rule off there, with the reason,
  not per file. `rumdl fmt` repairs only some findings and gets others wrong (it turns a
  wrapped line beginning `#659` into a heading), so run `rumdl check` and read the diff of a
  `fmt`.
- **`pnpm check:links`** (the `docs` CI job and a pre-commit hook) resolves every relative
  Markdown link in the repository. A dead link in the module table sends a reader somewhere
  confidently. The hook carries no glob on purpose: what breaks a link is renaming its
  **target**, usually a `.go` or `.svelte` file. It strips `#fragment` before resolving, so a link to a
  renamed heading still passes: check section links by hand.

## Syntax rules: ast-grep

`sgconfig.yml`, the `ast-grep` CI job, a pre-commit hook, `mise run check:ast-grep`. A rule
the code's SHAPE can show — no types needed — gets a rule in `ast-grep/rules/<id>.yml` and a
test in `ast-grep/tests/<id>-test.yml` with `valid` and `invalid` snippets;
`ast-grep test -U` refreshes the snapshots beside them. The rule's `message` names what is
wrong and how to fix it, its `note` says why. A rule is turned on with every violation fixed,
never with a baseline. A `.svelte` file is read as HTML whose `<script>` is TypeScript, so a
TypeScript rule covers the components too. A rule that needs types stays in golangci-lint or
a Go test (the `llmkey` binding, the layering table).

## Public API contract: oasdiff

`scripts/check-openapi-breaking.sh` (the `api-breaking` CI job) runs oasdiff over
`web/static/openapi.yaml` against main and fails on a change that would break an existing
client — a removed field, a narrowed bound, a weaker response promise. The file is generated
from the contract (`pnpm run gen:api-docs`), so a break there starts in `typespec/`,
`web/src/lib/docs/filters.ts` or the supplement. A deliberate break
passes with an `API-Break: <reason>` commit trailer.

## Contract fuzzing: Schemathesis

`.github/workflows/contract.yml` starts the API on an empty database (`docker compose up
app`) and runs Schemathesis over `openapi/api.openapi.json`, the TypeSpec contract: every
answer must carry a status, content type and body the contract declares, and no request
may make the server fail. `schemathesis.toml` names the refusals a valid request may still
get (404 for a token or handle that names nothing, 401 without a session). Run it locally
against a running server: `uvx schemathesis==4.33.2 run openapi/api.openapi.json --url
http://localhost:<port>/api/v1`. The signed-in routes answer 401 until the run gets a session.

## MCP protocol conformance: `@modelcontextprotocol/conformance`

The `mcp-conformance` job in `.github/workflows/contract.yml` boots the API like the
Schemathesis job and runs the official MCP conformance suite (`server` mode, spec 2025-06-18
and 2025-11-25 scenarios) against `/api/v1/ojcp/mcp`. It checks the
protocol: initialize, ping, logging, completion, `tools/list` and `prompts/list` structure,
and the rest of what a client depends on. It does not exercise sign-in: the suite's `auth/*`
scenarios test CLIENTS. It cannot send a credential either, and since 2026-11-13 `/api/v1/mcp`
answers every request without one 401, so the hosted MCP is not covered.

Many scenarios call the suite's reference "everything-server" tools, prompts and resources,
which a product server does not have. `.github/mcp-conformance/ojcp.yml`
lists the scenarios that cannot apply, with the reason beside each. The suite exits non-zero
on a failure that is not listed and on a listed scenario that now passes, so remove an entry
the moment its scenario passes. To exclude a scenario, add it to `server:` in that file with
a comment saying why; never to hide a real failure. The package version is pinned in the
workflow; bump it deliberately, since a new release adds scenarios. Scenarios the suite marks
"pending" are not in its active set and do not run — notably `json-schema-2020-12`, which checks
`$schema`/`$defs` handling in tool schemas; pick it up when a bump graduates it.

Run it locally against a server of your own (never production: scenarios call tools):
`npx @modelcontextprotocol/conformance@0.1.16 server --url http://localhost:<port>/api/v1/ojcp/mcp
--expected-failures .github/mcp-conformance/ojcp.yml`.

## Changed-line coverage: diff-cover

Pull requests only. `.github/scripts/diff-cover-gate.sh` runs
[diff-cover](https://github.com/Bachmann1234/diff_cover) against `origin/main` and fails when
too small a share of the lines the PR changes is executed by a test; the old uncovered
backlog blocks nothing.

- Go runs in the `backend` aggregator job, the only place every shard's profile is visible:
  the unit and integration profiles are each converted to Cobertura and merged, so a line
  covered in any shard counts. Web runs as a step of `web-work`, on vitest's lcov.
- Excluded: `internal/platform/db` and files with a "Code generated" header,
  `cmd/*/main.go`, and on the web side tests, specs, `.d.ts`, `generated/` and `fixtures/`
  (the vitest `coverage.exclude`).
- A changed line missing from a report counts as not measured, not as uncovered, so both
  sides list every source file: Go includes a package with no test files at 0%, and
  `web/vitest.config.ts` sets `coverage.include` so a file no test imports shows at 0%. Keep
  both true.
- Thresholds: `GO_FAIL_UNDER` (60) and `WEB_FAIL_UNDER` (0, report-only) at the top of the
  script, picked from the last ~20 merged PRs (nine measurable for Go: three would have
  failed at 60 and at 70, five at 80); web stays at 0 because three of the four measurable
  PRs failed even at 60, so it needs a larger sample.
- No commit-trailer escape hatch: write the test, or, when the lines cannot honestly be
  tested, change the threshold or the exclusions in the script in the same PR with the
  reason in review.
- diff-cover is installed from `.github/requirements/diff-cover.txt` (hash-pinned, in a
  virtualenv); `COVERAGE_FAIL_UNDER=<n>` overrides both thresholds for one local run.

## Mutation testing: gremlins

`.github/workflows/mutation.yml` runs [gremlins](https://github.com/go-gremlins/gremlins)
nightly (and on manual dispatch) over four pure-logic packages: `internal/candidate/cvmatch`,
`internal/dict/normalize`, `internal/search/searchintent` and `internal/job/jobhash`. It
never runs on a pull request and gates nothing. The score table and every surviving mutant
land in the job summary; the per-package JSON is the `mutation-results` artifact.

A mutant is the code with one small change (a flipped comparison, a shifted bound). KILLED
means a test failed, TIMED OUT counts as caught (the change made a loop spin), and LIVED means
every test still passed, so no assertion depends on that line being right. NOT COVERED means
no test runs it. Efficacy is killed over killed plus lived. Read a LIVED entry as a missing
test case, usually a boundary (`>` against `>=`) the fixtures never sit on; a score is only
worth comparing with its own history. Boundary and arithmetic mutants in size hints or
capacities are often equivalent, behavior-preserving changes and need no test.

Locally: `make mutation` runs the nightly set, `make mutation PKG=./internal/dict/normalize`
one package (several are space-separated). It needs `gremlins` and `jq` on PATH (`mise install`
has the pinned gremlins) and writes `mutation/report.md` plus a JSON per package; a package
takes one to two minutes. Add a package to `DEFAULT_PKGS` in `scripts/mutation.sh` only while
its tests are unit-only and fast, since gremlins runs them once per mutant. Settings live in
`.gremlins.yaml`; the version is pinned in the workflow and `.mise.toml`, so bump both.

## Python lint: Ruff

Every tracked `.py` file (`services/scrapling-fetch`, `scripts/`,
`.github/scripts/`) is linted and format-checked by Ruff. `ruff.toml` at the root holds the
rules (`E4`/`E7`/`E9`/`F` plus `I`, `B`, `UP`; findings are fixed, never baselined), the
version is pinned in `.mise.toml` and in the `python-lint` CI job (`RUFF_VERSION` and
`RUFF_SHA256` there move with it), and the gates are the lefthook `ruff` command on staged
files and that job, which runs `ruff check .` and `ruff format --check .`.

## Python scripts

The `python-scripts` CI job runs every `scripts/test_*.py` as a script. These tests
have their own runner, so `unittest discover` would report "Ran 0 tests" and pass.

## Artifacts we hand to others

The `artifacts` CI job: `web/static/install.sh` is served at `freehire.me/install.sh` to be
piped into `sh`, so shellcheck covers every tracked `*.sh`; both Dockerfiles go through
hadolint (`.hadolint.yaml` argues its two exclusions, and a finding wrong for one line
carries `# hadolint ignore=` beside it); and `web/static/openapi.yaml` (generated from the
contract, see above) is linted with Redocly’s `recommended-strict` preset: the recommended
rules with warnings promoted to errors, including missing client-error responses and licence
metadata. The broader API references retain the `minimal` parsing gate.

## Shared JS dependencies: `pnpm check:deps`

See [design-system/AGENTS.md](../../design-system/AGENTS.md) — `scripts/check-shared-deps.mjs`
(the `shared-deps` CI job) holds `web/`, `extension/` and `design-system/` to the same
declared version for every package the design system imports as a type.

## Verbatim ports: `pnpm check:ports`

`scripts/check-assistant-ports.mjs` (a pre-commit hook with no glob, and a step in the `web`
and `extension` CI jobs) fails when `extension/lib/assistant/{sse,wire,chat,deck}.ts` —
tests included — stops matching `web/src/lib/assistant/`. Both sides fold the same server
stream through the same reducer, so a drifted port is a silent behaviour gap: the server's
`queued` event, attachments and `system` notes reached the web and not the panel, with every
test green on both sides. Only the import specifier may differ (`#lib/assistant/x.js` on the
web, `./x` in the extension) and the check rewrites that before comparing. A pair that is not
a port (`tool-formatters`) is listed with its reason, and fails once that reason stops being
true. No glob in the hook, like `check:links`: what breaks a port is editing either side.

## Secrets: Betterleaks

Install the pinned Betterleaks version with `mise install`. Lefthook scans the staged
patch and fails if the binary is missing or the scanner reports a finding. CI scans
the history of the checked-out revision (the PR merge ref, or main), including changes
later removed from the tree; other branches are scanned by their own PR runs. Both
explicitly load `.betterleaks.toml` and disable provider validation and analysis.

CI verifies that the configured scanner detects a planted GitHub token. It selects
the non-merge commits explicitly and verifies that the scan completed and inspected
content. Exceptions match specific findings, using a narrow text pattern or an
exact value fingerprint scoped to its rule. Historical third-party captures also
require the originating commit. Revoke any real credential that reached Git.

## Formatting: oxfmt

[oxfmt](https://oxc.rs/docs/guide/usage/formatter) formats TypeScript, JavaScript and Svelte with one config for all three packages. `.oxfmtrc.json` at the repository root is read by `web/`, `design-system/` and `extension/` alike; in each, `pnpm run format` (`npm run format` in `extension/`) rewrites the files and `format:check` is what CI and the lefthook hook run. The version is pinned exactly in each `package.json`, because a formatter that moves between releases rewrites code nobody touched. The config's `ignorePatterns` leave out `**/generated/**` (the `contracts` CI job compares it with a regeneration) and every file type that is not TypeScript, JavaScript or Svelte, so JSON, CSS and Markdown are not reformatted. `.svelte` is opt-in (`"svelte": true`) and runs through prettier-plugin-svelte inside oxfmt. The commit that first applied it is in `.git-blame-ignore-revs`; point blame at the file with `git config blame.ignoreRevsFile .git-blame-ignore-revs` (GitHub reads it by itself). There are no stylistic lint rules to keep in step: oxlint runs only correctness, suspicious and perf, and each `eslint.config.js` spreads `svelte.configs.prettier`. `pnpm run lint` runs `oxlint --deny-warnings`, so a warning from any of those categories fails it like an error does (plain oxlint exits 0 on warnings); a rule that does not fit the codebase is turned `off` in that package's `.oxlintrc.json` with a one-line reason, not silenced per line.

## Local check plan

Run `python3 scripts/check-local.py --base origin/main` to print a plan, or add
`--run` to execute it. The base is an explicit commit/ref, compared directly with
HEAD; staged, unstaged and untracked paths are added. Rename detection is disabled
so both endpoints and deleted paths participate. An unreadable base or unfamiliar
path selects the full classifier scope.

The helper imports `.github/scripts/ci_changes.py` and delegates file checks to
lefthook, keeping hook rules in one place. Install the pinned tools and package
dependencies first. Hooks can regenerate files; review the resulting diff. Deleted
paths remain in hook input so deletions cannot silently narrow the plan.

Go scope always includes whole-module build, vet, unit tests and integration-tagged
compilation, plus lint against the resolved comparison base (unfiltered on fallback).
The delegated secret hook scans only the staged diff; committed changes, unstaged
edits and untracked files remain unscanned for secrets by this helper. Other scopes retain CI's whole-module unit guards. Every command and
outcome is printed; failures return nonzero after the remaining checks run. A plan
alone executes nothing. This is local evidence, not final readiness: behavior
changes still need applicable integration tests and CI gates beyond these checks.

Planner fixtures: `python3 scripts/test_check_local.py`.
