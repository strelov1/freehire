# Instruction-chain budget

Editing a file loads every `AGENTS.md` from the checkout root down to that
file. `scripts/check-context-budget.py` measures that inherited sum, which
the per-file size cap does not bound.

```sh
python3 scripts/check-context-budget.py
python3 scripts/check-context-budget.py --max-bytes 12000 --top 30
```

The default budget is 24,000 bytes (about 6,000 tokens by the repository's
bytes-divided-by-four estimate). The command prints the largest chains and
fails when any chain exceeds the budget. Lower `--max-bytes` to audit how
far a package sits from a tighter target before splitting its instructions.

When a chain is too large, keep the safety invariants in the package file
and move worked detail to a linked reference, as the root instructions do
with the [module directory](../../AGENT-REFERENCE-MODULES.md). Measure again
after the move; a shorter chain that loses an auth, payment or ownership
rule is a regression, not an improvement. See the
[small-context workflow](small-context.md).
