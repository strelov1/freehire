# Scoped source search

Run `python3 scripts/source-search.py SCOPE PATTERN` from the repository root.
Choose the smallest owning scope first and widen it if ownership is uncertain.
The helper uses ripgrep's normal ignore rules and omits instruction references,
dependencies, generated SQL query implementations and API code, lockfiles, archived
OpenSpec changes, and the generated trees under `web/src/lib/generated` and
`web/src/lib/docs/generated`. Live application code in a directory named `history` remains visible.
It changes no global or repository ignore settings.

Use `--full` to search hidden, ignored, generated and history files too.
SQL queries, migrations, TypeSpec and other generation inputs stay visible by default.
Ripgrep returns 0 for matches, 1 for no matches, and 2 for errors.

Use `--files-only` to print each matching file path once. Use `--max-bytes N`
with a nonnegative integer to cap stdout, even for a single long line. Either
option sorts results by path. The cap may cut a line short and drops incomplete
UTF-8 characters at the boundary. If stdout is truncated, a notice appears on
stderr. Increase or omit `--max-bytes` to recover the rest, or narrow the scope
to inspect a specific result. Ripgrep finishes the search and reports any
diagnostics on stderr, which is outside the byte limit.

## Examples

```sh
python3 scripts/source-search.py internal/api/handler paidAI
python3 scripts/source-search.py internal/platform/db/queries UpsertJob
python3 scripts/source-search.py internal/ai WithPaidAI
python3 scripts/source-search.py --files-only web/src ignored_params
python3 scripts/source-search.py --max-bytes 2048 web/src ignored_params
python3 scripts/source-search.py cmd DATABASE_URL
python3 scripts/source-search.py --full internal/platform/db UpsertJob
```
