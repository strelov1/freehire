#!/usr/bin/env python3
"""Report inherited AGENTS.md chain sizes against a byte budget.

A weak model loads every instruction file from the checkout root down to
the edited file. The per-file cap (CDX-AG-009) does not bound that sum, so
this checker measures the chain itself. See docs/agents/context-budget.md.
"""

import argparse
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
SKIP = {".git", "node_modules"}


def chain_for(root, agents_file):
    """Sum the AGENTS.md files from the root down to agents_file."""
    total = 0
    files = []
    directory = agents_file.parent
    chain = []
    while True:
        chain.append(directory)
        if directory == root or directory.parent == directory:
            break
        directory = directory.parent
    for directory in reversed(chain):
        candidate = directory / "AGENTS.md"
        if candidate.is_file():
            files.append(candidate)
            total += len(candidate.read_bytes())
    return total, files


def collect(root):
    rows = []
    for path in sorted(root.rglob("AGENTS.md")):
        if any(part in SKIP for part in path.relative_to(root).parts):
            continue
        total, files = chain_for(root, path)
        rows.append(
            {
                "path": str(path.relative_to(root)),
                "chain_bytes": total,
                "own_bytes": len(path.read_bytes()),
                "depth": len(files),
            }
        )
    rows.sort(key=lambda row: -row["chain_bytes"])
    return rows


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--max-bytes",
        type=int,
        default=24000,
        help="fail when an inherited chain exceeds N bytes",
    )
    parser.add_argument(
        "--top", type=int, default=20, help="how many largest chains to print"
    )
    parser.add_argument("--root", type=Path, default=ROOT)
    args = parser.parse_args()
    if args.max_bytes < 1:
        parser.error("--max-bytes must be a positive integer")
    root = args.root.resolve()
    if not root.is_dir():
        parser.error(f"--root is not a directory: {root}")
    rows = collect(root)
    over = [row for row in rows if row["chain_bytes"] > args.max_bytes]
    print(
        f"{len(rows)} instruction files; budget {args.max_bytes} bytes "
        f"(~{args.max_bytes // 4} tokens) per inherited chain."
    )
    for row in rows[: args.top]:
        mark = "OVER " if row["chain_bytes"] > args.max_bytes else "     "
        print(
            f"{mark}{row['chain_bytes']:6} bytes  own {row['own_bytes']:6}  "
            f"{row['path']}"
        )
    if over:
        print(f"{len(over)} chain(s) over budget; largest: {over[0]['path']}.")
        return 1
    print("All chains within budget.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
