# Freehire repository instructions

Freehire is a [job aggregator](AGENT-REFERENCE.md#what-this-is) with Go services and a SvelteKit client.
Read the applicable nested `AGENTS.md` files before editing. Before proposing or
starting work, check [declined ideas](.out-of-scope/README.md) and follow existing decisions.
Use English and make surgical, idiomatic changes. Avoid placeholders and speculative infrastructure.

## Module files

If ownership is unclear, look up the [module directory](AGENT-REFERENCE-MODULES.md).
Read the relevant [repository requirements](AGENT-REFERENCE.md) before implementation,
including [working principles](AGENT-REFERENCE.md#working-principles) and the sections below.

- API, auth or paid AI changes require [Conventions](AGENT-REFERENCE.md#conventions).
  Preserve authenticated caller ownership, email takeover defenses, paid AI middleware
  and context binding. Read their full requirements before touching them.
- Public counts, attribution and logos require Conventions and
  [public figures](docs/agents/public-figures.md). Serve counts from snapshots only.
- SQL changes require [Layout](AGENT-REFERENCE.md#layout) and [Commands](AGENT-REFERENCE.md#commands).
  Never edit applied migrations or generated DB/API code. Edit queries or TypeSpec inputs and regenerate.
- Cross-module changes require Layout and the [knowledge index](docs/knowledge/index.md).
  Update the affected concepts and their provenance.
- UI work requires [web](web/AGENTS.md) and [design system](design-system/AGENTS.md) instructions.
- Before running or editing a worker, read the [worker guide](docs/agents/workers.md).
  Host configuration belongs in `freehire-ops` and needs host application too.

## Commands

Use `python3 scripts/source-search.py SCOPE PATTERN` for [source searches](docs/agents/source-search.md).
Use `--full` for history and generated output. SQL queries, migrations and generation inputs stay searchable.
For one Go, TypeScript or Svelte symbol, use `python3 scripts/agent-context.py --file PATH --symbol NAME --budget 4000`.
See the [small-context workflow](docs/agents/small-context.md) for focused tasks and checks.

Run tests, type checks, linters and builds through `make lint`, `make build`, `make cover`,
hooks or `check-local.py`. Wrap other checks in `sh scripts/heavy.sh <command>` to share the machine queue.
Run `python3 scripts/check-local.py --base origin/main` for the plan. Add `--run` to execute it.
Keep behavior integration tests and CI.

Before committing Go, run `gofmt`, `go vet ./...` and `go test ./...`.
Before every push, run `go vet -tags=integration ./...`. Use Conventional Commits for PR titles.
