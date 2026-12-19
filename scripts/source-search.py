#!/usr/bin/env python3
"""Search an explicit source scope without hiding generation inputs."""

import argparse
import subprocess
import sys

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument(
    "--full",
    action="store_true",
    help="Include hidden, ignored, generated and history files",
)
parser.add_argument(
    "--files-only", action="store_true", help="Print only paths to matching files"
)
parser.add_argument(
    "--max-bytes", type=int, metavar="N", help="Limit standard output to N bytes"
)
parser.add_argument("scope", help="Explicit directory or file to search")
parser.add_argument("pattern")
args = parser.parse_args()
if args.max_bytes is not None and args.max_bytes < 0:
    parser.error("--max-bytes must be nonnegative")

command = ["rg", "--line-number"]
if args.files_only:
    command.append("--files-with-matches")
if args.files_only or args.max_bytes is not None:
    command += ["--sort", "path"]
if args.full:
    command += ["--hidden", "--no-ignore"]
else:
    for glob in (
        "!**/AGENTS.md",
        "!**/AGENT-REFERENCE*.md",
        "!**/node_modules/**",
        "!**/vendor/**",
        "!**/.git/**",
        "!**/apigen/**",
        "!**/web/src/lib/generated/**",
        "!**/web/src/lib/docs/generated/**",
        "!**/*.sql.go",
        "!**/pnpm-lock.yaml",
        "!**/package-lock.json",
        "!**/go.sum",
        "!**/openspec/changes/archive/**",
    ):
        command += ["--glob", glob]
command += ["--", args.pattern, args.scope]
if args.max_bytes is None:
    raise SystemExit(subprocess.call(command))

with subprocess.Popen(command, stdout=subprocess.PIPE) as search:
    prefix = bytearray()
    while len(prefix) <= args.max_bytes:
        chunk = search.stdout.read(min(65536, args.max_bytes + 1 - len(prefix)))
        if not chunk:
            break
        prefix.extend(chunk)
    if len(prefix) > args.max_bytes:
        del prefix[args.max_bytes :]
        print(
            "Search output truncated. Increase --max-bytes or omit it for all results.",
            file=sys.stderr,
        )
        # Drain the pipe so ripgrep can finish and report errors from later files.
        while search.stdout.read(65536):
            pass
    # The limit can fall inside a UTF-8 character. Keep only valid UTF-8 bytes.
    sys.stdout.buffer.write(prefix.decode("utf-8", errors="ignore").encode("utf-8"))
    raise SystemExit(search.wait())
