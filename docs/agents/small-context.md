# Developing Freehire with a small context window

Start with a single observable change. Keep the task, its code and its test small
enough to leave room for a patch and a failed check. The [repository rules](../../AGENTS.md)
apply throughout. For background, see the [earlier workflow audit](ai-coding-audit.md).

## Working on one change

Start in the owning package. Find the declaration, collect its context and
check what the focused plan would run.

```sh
python3 scripts/source-search.py --files-only internal/dict/location 'func detectWorkMode'
python3 scripts/agent-context.py --file internal/dict/location/location.go --symbol detectWorkMode --budget 4000
python3 scripts/agent-context.py --file web/src/lib/accountCompleteness.ts --symbol accountSteps --budget 2000
python3 scripts/check-local.py --base origin/main --quick --summary
python3 scripts/check-context-budget.py
```

Read the applicable guides listed by the [Go helper](agent-context.md). After editing,
inspect the [check plan](local-checks.md) again. Add `--run` to execute it. Unmapped
changes can select the full plan, including hooks that regenerate files. If a check
fails, start with its diagnostic and read the full log as needed.

## Implementation plan

| Step | Change | Acceptance check |
| --- | --- | --- |
| 1 | Move the [module directory](../../AGENT-REFERENCE-MODULES.md) out of the root instructions. Keep the rules for changes that reach other packages. | The root fits in 3 KiB. Every existing module link still resolves. |
| 2 | Limit [source search](source-search.md) output. Keep generated results available on request. | Searching `web/src` for `ignored_params` finds handwritten code first. A very long line cannot exhaust a requested byte limit. |
| 3 | Collect the owning instructions, relevant source, callers and tests for a named Go symbol. | The location example below fits its requested budget or reports what is missing. A missing symbol fails clearly. |
| 4 | Separate focused feedback from final checks and keep full failure logs. | A failed test still fails the command. The default [check plan](../../scripts/check-local.py) keeps its existing coverage. |
| 5 | Replay small historical changes with the same local model settings, using the [benchmark harness](agent-bench.md). | Compare first-attempt passes, corrections, overflows and out-of-scope edits. Record setup failures separately. |
| 6 | Use recurring failures to choose the next package boundary or executable rule. Keep inherited instruction chains inside the [context budget](context-budget.md). | Each change addresses an observed failure and carries a regression test. |

For a change involving a contract or multiple modules, read all required
references. Split the work if the required material will not fit.

## A task that survives a fresh session

Use the following fields in the task description. Record the last result and
next unresolved step when handing off. Keep logs and large diffs outside the prompt.

| Field | Historical example |
| --- | --- |
| Base | `542d296e31ae24077f1f41d7ebc6514db47efd12` |
| Goal | A place such as `Berlin Office` alone must leave the work mode empty. |
| Scope | `internal/dict/location/location.go` and its test file |
| Entry point | `Parse` reads the job location. Inspect `detectWorkMode`. |
| Preserve | `Berlin (On-site)` stays onsite. Hybrid wins over remote. Preserve Unicode stems and geographic fields. |
| Focused check | `sh scripts/heavy.sh go test ./internal/dict/location -run '^TestParse' -count=1` |
| Handoff | Record the revision, files touched, last failing assertion or passing check, and any remaining checks. |

## Measuring the result

The [benchmark harness](agent-bench.md) prepares and judges these replays.
For this replay, give the model only the task and code from the base revision.
Keep the solution at `3dcd3e773` and its regression test with the evaluator.
Use an isolated copy of the base with no later history available to the model.
First confirm that the withheld test fails on the base for the expected reason.
Then check the proposed patch against that test and the package suite. Review
the diff for weakened assertions and changes outside the task.

Compare full-file and focused inputs in fresh sessions with the same model,
quantization, prompt template, output allowance and tools. Measure actual prompt
tokens in the inference runtime, including tool definitions. The repository's
bytes-divided-by-four estimate is useful for planning. Disable silent truncation
and count an oversized input as an overflow.

After the location case, try a provider-specific fix and a web component with
an existing test. Track failures by cause before growing the sample. A focused
test only covers its selected behavior. Keep the required repository checks,
behavior integration tests and CI for real changes.
