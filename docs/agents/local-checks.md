# Local check plans

Review the plan first, then add `--run` to execute it.

```sh
python3 scripts/check-local.py --base origin/main
python3 scripts/check-local.py --base origin/main --quick
python3 scripts/check-local.py --base origin/main --quick --summary --run
python3 scripts/check-local.py --base origin/main --summary --run
```

The comparison includes changes from the selected commit to HEAD, staged and
unstaged edits, and untracked files outside Git's ignore rules. Both endpoints
of a rename participate. The default plan keeps the existing classifier,
repository checks, pre-commit hooks, and Go and web checks. Commands use
[`heavy.sh`](../../scripts/heavy.sh), with lefthook managing its own queue.

## Focused tests

`--quick` selects tests when every changed file can be mapped to a target.

- Go files under `internal/`, `cmd/`, and `tools/` select `go test` for their
  containing packages. The runner uses `go -C tools test` for the separate tools
  module. The Go tool applies the current platform and build
  settings. Tests of importing packages are outside this selection.
- Changes to Vitest files under `web/src/` select those tests directly. TypeScript,
  JavaScript and Svelte source files select adjacent `.test.ts` or `.spec.ts`
  files with the same stem, dropping the leading `+` on SvelteKit route names.
  The selection uses Vitest path filters and skips the web cluster smoke test.
- Python files directly under `scripts/` select the corresponding
  `scripts/test_*.py` files when they exist. Hyphens in source filenames become
  underscores in the test filename. Each runs directly, as in CI, so scripts
  with a custom runner execute their tests.

An empty comparison, failed Git query, missing file, explicit Go build
constraint, or unmapped change triggers the full local plan with both backend
and web checks. Shared configuration and source files without matching tests
also trigger this fallback.

## Output and exit status

`--summary` works with either plan. A dry run prints a compact plan and creates
no log. An execution prints the log path and a bounded status line for each
command. Failures also show up to four short lines from the end of the command's
output. A private temporary file retains the full commands and their combined
standard output and error. The file remains available after the run until you
remove it or the system clears its temporary directory.

The runner attempts every planned command and exits with status 1 if any command
fails. A successful execution or displayed dry run exits with status 0.

Focused tests provide feedback while editing. The default local plan also
provides local evidence. Follow the [repository rules](../../AGENTS.md) for
commit and push checks, and run the applicable behavior integration tests and
[CI checks](ci-checks.md).
