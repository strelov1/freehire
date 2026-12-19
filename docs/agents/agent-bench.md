# Replaying historical fixes

`scripts/agent-bench.py` turns a small historical `fix` commit into a task a
weak local model can attempt without seeing the solution. The regression test
from the fix stays with the evaluator.

```sh
python3 scripts/agent-bench.py list --limit 20
python3 scripts/agent-bench.py prepare <fix-commit> --out /tmp/bench-task
python3 scripts/agent-bench.py verify --bundle /tmp/bench-task
python3 scripts/agent-bench.py evaluate --bundle /tmp/bench-task --patch candidate.patch
```

`list` only offers fixes that touch one directory, change at most five files
and 250 lines, and add a test beside the source. Generated code, migrations
and renames are excluded, because none of them fit a small context.

`prepare` writes three files. `task.md` is the only prompt material: the base
revision, the goal from the commit message, the scope, an entry point and the
package check. `meta.json` records the checks and both input sizes, so a
full-file prompt can be compared with a focused one. `withheld-test.patch`
holds the fix's test changes; keep it out of the prompt and out of the
model's checkout.

Give the model an isolated checkout at the base revision with no later
history. The candidate saves its work as a patch (`git diff <base> >
candidate.patch`). `evaluate` applies that patch at the base, adds the
withheld test, and runs the focused test plus the whole package. A patch
that edits files outside the scope fails even when its tests pass, and test
files it touched are reported for a weakened-assertion review.

`verify` proves a bundle is sound before any model run: the withheld test
must fail at the base for the recorded reason, and the recorded fix must
make it and the package pass. Record setup failures separately from model
failures, and compare first-attempt passes, corrections, prompt overflows
and out-of-scope edits across identical model settings. See the
[small-context workflow](small-context.md).

## Verified bundles

Each row passed `verify` on its own base (withheld test red before, green
after, package suite green). Task bytes are the prompt card; full-file
bytes are the same files read whole at the base.

| Fix | Task | Full files |
| --- | ---: | ---: |
| `3dcd3e773` location work-mode boundary | 821 | 27,092 |
| `95a51d195` normalize German legal forms | 1,027 | 39,987 |
| `a75c9f2a9` mcpapp UK country filter | 1,006 | 18,611 |
| `20e01f4a9` atsboard vendor label suffix | 1,050 | 30,528 |
| `6a47083f9` skilltag HTML-escaped skills | 995 | 23,981 |
| `d162d8805` jobvite posting age at ingest | 931 | 15,069 |
