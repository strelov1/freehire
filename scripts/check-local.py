"""Explain and optionally execute local checks for an explicit base plus dirty files."""

import argparse
import importlib.util
import os
import re
import shlex
import subprocess
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location(
    "ci_changes", ROOT / ".github/scripts/ci_changes.py"
)
ci = importlib.util.module_from_spec(spec)
sys.modules[spec.name] = ci
spec.loader.exec_module(ci)


def git(*args):
    return subprocess.check_output(["git", *args], cwd=ROOT, stderr=subprocess.PIPE)


def changes(base):
    """Disable rename detection so both endpoints participate in classification."""
    resolved = (
        git("rev-parse", "--verify", "--end-of-options", f"{base}^{{commit}}")
        .decode()
        .strip()
    )
    paths = set()
    for args in (
        ("diff", "--no-renames", "--name-only", "-z", resolved, "HEAD", "--"),
        ("diff", "--no-renames", "--name-only", "-z", "--"),
        ("diff", "--cached", "--no-renames", "--name-only", "-z", "--"),
        ("ls-files", "--others", "--exclude-standard", "-z"),
    ):
        paths.update(os.fsdecode(p) for p in git(*args).split(b"\0") if p)
    return resolved, sorted(paths)


def plan(paths, base, *, full=False):
    # A fallback widens checks, but hooks still need the actual changed paths,
    # including untracked additions that --all-files does not see.
    scope = ci.classify(None if full else paths)
    commands = [["pnpm", "check:links"], ["pnpm", "check:size"]]
    # Hooks own file-specific rules; passing paths also includes untracked edits.
    if paths:
        commands.append(
            [
                "lefthook",
                "run",
                "pre-commit",
                *[arg for path in paths for arg in ("--file", path)],
            ]
        )
    else:
        commands.append(["lefthook", "run", "pre-commit", "--all-files"])
    if scope.backend:
        commands.append(
            [
                "golangci-lint",
                "run",
                *([f"--new-from-rev={base}"] if base else []),
                "--allow-parallel-runners",
                "./...",
            ]
        )
        commands.extend(
            shlex.split(command)
            for command in (
                "go build ./...",
                "go vet ./...",
                "go test ./...",
                "go vet -tags=integration ./...",
            )
        )
    else:
        commands.append(["go", "test", "./..."])
    if scope.web:
        commands.extend(
            ["pnpm", "--dir", "web", "run", task]
            for task in ("format:check", "lint", "check", "test")
        )
    return scope, commands


WEB_TEST_SUFFIXES = (".test.ts", ".spec.ts")


def quick_plan(paths):
    """Return focused commands, or a reason to use the full plan."""
    if not paths:
        return None, "no changed paths to focus on"
    packages, tools, web_tests, python_tests = set(), set(), set(), set()
    for name in paths:
        path = Path(name)
        if not (ROOT / path).is_file() or (ROOT / path).is_symlink():
            return None, f"missing changed file {name!r}"
        if path.parts[0] in ("internal", "cmd", "tools") and path.suffix == ".go":
            if "..." in path.parent.as_posix():
                return None, f"ambiguous Go package path for {name!r}"
            try:
                source = (ROOT / path).read_bytes()
            except OSError:
                return None, f"cannot read {name!r}"
            if re.search(rb"(?m)^\s*//\s*(?:go:build|\+build)\b", source):
                return None, f"build-constrained Go file {name!r}"
            if path.parts[0] == "tools":
                tools.add(f"./{path.parent.relative_to('tools').as_posix()}")
            else:
                packages.add(f"./{path.parent.as_posix()}")
        elif (
            name.startswith("web/src/")
            and not name.startswith("web/src/lib/generated/")
            and path.suffix in (".ts", ".js", ".svelte")
        ):
            candidates = (
                [path]
                if name.endswith(WEB_TEST_SUFFIXES)
                else [
                    path.with_name(path.stem.removeprefix("+") + suffix)
                    for suffix in WEB_TEST_SUFFIXES
                ]
            )
            matches = [
                test.relative_to("web").as_posix()
                for test in candidates
                if (ROOT / test).is_file()
            ]
            if not matches:
                return None, f"no matching web test for {name!r}"
            web_tests.update(matches)
        elif path.parent == Path("scripts") and path.suffix == ".py":
            stem = path.stem.replace("-", "_")
            test = stem if stem.startswith("test_") else f"test_{stem}"
            if (
                not re.fullmatch(r"test_\w+", test)
                or not (ROOT / "scripts" / f"{test}.py").is_file()
            ):
                return None, f"no matching Python test for {name!r}"
            python_tests.add(f"scripts/{test}.py")
        else:
            return None, f"no focused check for {name!r}"

    commands = []
    if packages:
        commands.append(["go", "test", *sorted(packages)])
    if tools:
        commands.append(["go", "-C", "tools", "test", *sorted(tools)])
    if web_tests:
        commands.append(
            ["pnpm", "--dir", "web", "exec", "vitest", "run", *sorted(web_tests)]
        )
    # Match CI. Several scripts use their own runner and unittest finds zero tests.
    commands.extend([sys.executable, "-B", test] for test in sorted(python_tests))
    return commands, None


def display(value, summary):
    if summary:
        if not value.isprintable():
            value = repr(value)[1:-1]
        if len(value) > 160:
            return value[:157] + "..."
    return value


def failure_excerpt(log, start):
    """Read only this command's tail, even if it wrote a single huge line."""
    end = log.seek(0, os.SEEK_END)
    log.seek(max(start, end - 4096))
    tail = log.read().decode(errors="replace")
    if end - start > 4096:
        tail = tail.partition("\n")[2]
    lines = [line.strip() for line in tail.splitlines() if line.strip()]
    for line in lines[-4:]:
        print(f"  {display(line, True)}")


def execute(commands, log=None):
    failed = False
    for command in commands:
        # The hooks queue their own heavy commands.
        if command[0] != "lefthook":
            command = ["sh", "scripts/heavy.sh", *command]
        label = shlex.join(command)
        output = {}
        if log is None:
            print(f"RUN {label}", flush=True)
        else:
            log.write(f"\nRUN {label}\n".encode(errors="backslashreplace"))
            log.flush()
            start = log.tell()
            output = {"stdout": log, "stderr": subprocess.STDOUT}
        try:
            result = subprocess.run(command, cwd=ROOT, check=False, **output)
            code = result.returncode
        except OSError as error:
            if log is None:
                print(error, file=sys.stderr)
            else:
                log.write(f"{error}\n".encode(errors="backslashreplace"))
            code = 127
        status = f"{'FAIL' if code else 'PASS'} ({code}):"
        print(f"{status} {display(label, log is not None)}", flush=True)
        if log is not None:
            if code:
                failure_excerpt(log, start)
            log.write(f"\n{status}\n".encode())
            log.flush()
        failed |= code != 0
    return int(failed)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--base", required=True, help="exact comparison commit or ref")
    parser.add_argument("--run", action="store_true")
    parser.add_argument(
        "--quick", action="store_true", help="select focused tests when possible"
    )
    parser.add_argument(
        "--summary",
        action="store_true",
        help="limit console output and log check output on execution",
    )
    args = parser.parse_args()
    try:
        base, paths = changes(args.base)
        print(display(f"Base: {args.base!r} -> {base}", args.summary))
        if not args.summary:
            print("Dirty status (index/worktree/untracked):")
            print(os.fsdecode(git("status", "--short")), end="")
    except (OSError, subprocess.CalledProcessError) as error:
        detail = display(str(error), args.summary)
        print(f"Unknown change input ({detail}); full fallback")
        base = None
        paths = None
    print(
        f"Changed paths: {len(paths) if paths is not None else 'unknown'}"
        if args.summary
        else f"Changed paths: {paths!r}"
    )
    commands = None
    if args.quick and paths is not None:
        commands, reason = quick_plan(paths)
        if reason:
            print(
                f"Quick checks unavailable ({display(reason, args.summary)}); full fallback"
            )
        else:
            print("Focused local tests")
    if commands is None:
        scope, commands = plan(paths, base, full=args.quick)
        print(f"CI classifier: backend={scope.backend}, web={scope.web}")
        print(
            "Secret coverage: the hook scans the staged diff only. Committed changes, "
            "unstaged edits and untracked files are NOT scanned for secrets by this plan."
        )
    print(
        "Local evidence only; not final readiness. CI and behavior integration tests remain required."
    )
    if not args.run or not args.summary:
        for command in commands:
            print(f"PLAN {display(shlex.join(command), args.summary)}")
    if not args.run:
        return 0
    if args.summary:
        with tempfile.NamedTemporaryFile(
            prefix="freehire-check-local-", suffix=".log", delete=False
        ) as log:
            print(f"Check log: {log.name!r}", flush=True)
            return execute(commands, log)
    return execute(commands)


if __name__ == "__main__":
    sys.exit(main())
