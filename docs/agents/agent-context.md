# Declaration context

From the checkout root, run:

```sh
python3 scripts/agent-context.py --file internal/dict/location/location.go --symbol detectWorkMode --budget 4000
python3 scripts/agent-context.py --file web/src/lib/accountCompleteness.ts --symbol accountSteps --budget 2000
```

The budget must be a positive integer. Standard output uses at most four UTF-8
bytes per budget unit. The helper prints whole sections and reports when any
are omitted. At very small budgets, `...` indicates omitted sections. Missing
or ambiguous names in the selected file, generated inputs and paths outside
the checkout fail with a diagnostic on standard error.

Start with the exact declaration, the package check command and the inherited
instruction paths. Follow the applicable references before editing. The helper
lists linked requirement sections so you can decide which ones apply to the
change. It does not execute the package check.

For Go, the scanner uses Go tokens and delimiters to locate file-scope
declarations, including methods and grouped declarations. A name in a
declaration group selects the whole group. The output excludes leading
documentation comments. Package context uses lexical references and calls,
including tests that call through same-package callers. It does not resolve
types, receivers, shadowed names or build tags. Generic calls written with
explicit type arguments may be missed.

For TypeScript, JavaScript and Svelte, the scanner reads top-level
`function`, `const`, `let`, `var`, `class`, `interface`, `type` and `enum`
declarations; Svelte code comes from the `<script>` block, and a function
body after a destructured signature is included. Callers and tests come from
the same directory, with a raw call-site window when a component calls the
symbol outside any declaration. The check is the adjacent Vitest file when
one exists, otherwise the web type check. This is lexical too: imports from
other directories, re-exports and dynamic calls are not followed, so widen
with [scoped search](source-search.md) when ownership is uncertain.
Generated siblings and symlinked siblings are excluded. The
[repository rules](../../AGENTS.md) apply when using this navigation aid.
