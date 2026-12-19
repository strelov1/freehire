#!/usr/bin/env python3
"""Replay small historical fixes as small-context benchmark tasks.

The bundle for one fix keeps the solution and its regression test with the
evaluator. The model sees only the task card and the code at the base
revision. See docs/agents/agent-bench.md.
"""

import argparse
import json
import re
import subprocess
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
TEST_SUFFIXES = ("_test.go", ".test.ts", ".spec.ts", "_test.py")
GENERATED_PARTS = ("apigen/", "/generated/", "web/src/lib/docs/generated/")


def git(repo, *args, check=True):
    result = subprocess.run(
        ["git", "-C", str(repo), *args], capture_output=True, text=True
    )
    if check and result.returncode:
        raise ValueError(result.stderr.strip() or f"git {' '.join(args)} failed")
    return result


def is_test_file(path):
    name = Path(path).name
    return path.endswith(TEST_SUFFIXES) or (
        name.startswith("test_") and name.endswith(".py")
    )


def is_excluded(path):
    return (
        path.startswith("migrations/")
        or path.endswith(".sql.go")
        or any(part in path for part in GENERATED_PARTS)
        or path in ("pnpm-lock.yaml", "package-lock.json", "go.sum")
    )


def commit_files(repo, commit):
    out = git(repo, "show", "--numstat", "--format=", commit).stdout
    files = []
    for line in out.splitlines():
        if not line.strip():
            continue
        added, deleted, path = line.split("\t", 2)
        files.append((path, added, deleted))
    return files


def line_count(files):
    total = 0
    for _, added, deleted in files:
        for value in (added, deleted):
            if value != "-":
                total += int(value)
    return total


def candidate(repo, commit, max_files=5, max_lines=250):
    """Return bundle metadata for a suitable fix commit, else None."""
    subject = git(repo, "show", "-s", "--format=%s", commit).stdout.strip()
    if not subject.lower().startswith("fix"):
        return None
    files = commit_files(repo, commit)
    paths = [path for path, _, _ in files]
    if any("=>" in path for path in paths):
        return None
    if not files or len(files) > max_files or any(is_excluded(p) for p in paths):
        return None
    tests = [p for p in paths if is_test_file(p)]
    sources = [p for p in paths if not is_test_file(p)]
    if not (1 <= len(sources) <= 3 and tests):
        return None
    if line_count(files) > max_lines:
        return None
    if len({str(Path(p).parent) for p in paths}) != 1:
        return None
    base = git(repo, "rev-parse", f"{commit}^").stdout.strip()
    return {
        "fix": commit,
        "base": base,
        "subject": subject,
        "sources": sources,
        "tests": tests,
        "package": str(Path(paths[0]).parent),
        "lines": line_count(files),
    }


def list_candidates(repo, limit, scan=500):
    commits = git(repo, "log", "--no-merges", f"-n{scan}", "--format=%H").stdout.split()
    found = []
    for commit in commits:
        info = candidate(repo, commit)
        if info:
            found.append(info)
            if len(found) >= limit:
                break
    return found


def diff_text(repo, base, commit, paths):
    return git(repo, "diff", base, commit, "--", *paths).stdout


def test_names(patch):
    names = set()
    names.update(re.findall(r"^\+\s*func (Test\w+)\(", patch, re.MULTILINE))
    names.update(re.findall(r"^\+\s*def (test_\w+)\(", patch, re.MULTILINE))
    names.update(re.findall(r"\b(?:it|test)\(\s*['\"]([^'\"]+)['\"]", patch))
    return sorted(names)


def python_check(test, names=()):
    # scripts/ tests carry their own runner, as in CI; package tests need
    # unittest so their package imports resolve. Standalone trees such as
    # .github/scripts have no package name, so discover them by directory.
    # Named tests select only themselves, so a withheld regression that
    # passes at the base cannot hide behind unrelated failures.
    selected = [
        flag
        for name in names
        if re.fullmatch(r"test_\w+", name)
        for flag in ("-k", name)
    ]
    if test.startswith("scripts/"):
        return [sys.executable, "-B", test]
    if any(part.startswith(".") for part in Path(test).parts):
        directory = str(Path(test).parent)
        return [
            sys.executable,
            "-B",
            "-m",
            "unittest",
            "discover",
            "-s",
            directory,
            "-t",
            directory,
            "-p",
            Path(test).name,
            *selected,
        ]
    module = test.removesuffix(".py").replace("/", ".")
    return [sys.executable, "-B", "-m", "unittest", module, *selected]


def web_relative(test):
    return test[len("web/") :] if test.startswith("web/") else test


def focused_check(info, names):
    package = info["package"]
    if any(p.endswith(".go") for p in info["tests"]):
        command = ["sh", "scripts/heavy.sh", "go", "test", f"./{package}"]
        if names and all(re.fullmatch(r"Test\w+", n) for n in names):
            command += ["-run", f"^({'|'.join(names)})$"]
        return [*command, "-count=1"]
    if any(p.endswith((".test.ts", ".spec.ts")) for p in info["tests"]):
        return [
            "pnpm",
            "--dir",
            "web",
            "exec",
            "vitest",
            "run",
            web_relative(info["tests"][0]),
        ]
    return python_check(info["tests"][0], names)


def package_check(info):
    checks = package_checks(info)
    return checks[0]


def package_checks(info):
    """Run every test in the bundle's package, not only the focused file."""
    if any(p.endswith(".go") for p in info["tests"]):
        return [
            ["sh", "scripts/heavy.sh", "go", "test", f"./{info['package']}", "-count=1"]
        ]
    if any(p.endswith((".test.ts", ".spec.ts")) for p in info["tests"]):
        return [
            [
                "pnpm",
                "--dir",
                "web",
                "exec",
                "vitest",
                "run",
                *[web_relative(test) for test in info["tests"]],
            ]
        ]
    return [python_check(test) for test in info["tests"]]


def changed_symbols(repo, base, commit, sources):
    """Name the declaration the fix touched, from diff hunk headers.

    A helper the fix introduces is part of the solution, so it must not
    become the task's entry point.
    """
    patch = diff_text(repo, base, commit, sources)
    symbols = []
    for name in re.findall(r"^@@.*?\bfunc (?:\([^)]*\) )?(\w+)", patch, re.MULTILINE):
        if name not in symbols:
            symbols.append(name)
    if symbols:
        return symbols
    for name in re.findall(r"^[- ]func (?:\([^)]*\) )?(\w+)", patch, re.MULTILINE):
        if name not in symbols:
            symbols.append(name)
    return symbols


def file_size_at(repo, revision, path):
    result = git(repo, "show", f"{revision}:{path}", check=False)
    return len(result.stdout.encode()) if result.returncode == 0 else 0


def prepare(repo, commit, out):
    info = candidate(repo, commit)
    if info is None:
        raise ValueError(f"{commit} is not a suitable small fix; run list first")
    base, fix = info["base"], info["fix"]
    withheld = diff_text(repo, base, fix, info["tests"])
    names = test_names(withheld)
    body = git(repo, "show", "-s", "--format=%b", fix).stdout
    goal_lines = [
        line
        for line in body.splitlines()
        if line.strip() and not line.startswith(("Signed-off-by:", "Co-authored-by:"))
    ]
    symbols = changed_symbols(repo, base, fix, info["sources"])
    full_bytes = sum(
        file_size_at(repo, base, p) for p in info["sources"] + info["tests"]
    )
    check = focused_check(info, names)
    info.update(
        {
            "withheld_tests": names,
            "check": check,
            "package_check": package_check(info),
            "package_checks": package_checks(info),
            "full_file_bytes": full_bytes,
        }
    )
    out.mkdir(parents=True, exist_ok=True)
    (out / "withheld-test.patch").write_text(withheld, encoding="utf-8")
    (out / "meta.json").write_text(json.dumps(info, indent=2) + "\n", encoding="utf-8")
    scope = "\n".join(f"  - {p}" for p in info["sources"] + info["tests"])
    entry = ", ".join(f"`{s}`" for s in symbols) or "the changed declaration"
    goal = "\n".join(goal_lines[:4]) or info["subject"]
    task = (
        f"# {info['subject']}\n\n"
        f"Base: `{base}`\n\n"
        f"Goal: {goal}\n\n"
        f"Scope:\n{scope}\n\n"
        f"Entry point: inspect {entry} in `{info['sources'][0]}`.\n\n"
        "Preserve: existing behaviour outside the goal, public signatures and "
        "Unicode handling in the package.\n\n"
        f"Agent check: `{' '.join(info['package_check'])}`\n\n"
        "Handoff: record the revision, files touched, the last failing "
        "assertion or passing check, and any remaining checks. Keep the "
        "evaluator's withheld-test.patch out of the model prompt.\n"
    )
    (out / "task.md").write_text(task, encoding="utf-8")
    info["task_bytes"] = len(task.encode())
    (out / "meta.json").write_text(json.dumps(info, indent=2) + "\n", encoding="utf-8")
    return info


class Worktree:
    def __init__(self, repo, revision):
        self.repo = repo
        self.revision = revision
        self.path = Path(tempfile.mkdtemp(prefix="freehire-bench-"))

    def __enter__(self):
        # mkdtemp created the directory; worktree needs a fresh path.
        self.path.rmdir()
        git(self.repo, "worktree", "add", "--detach", str(self.path), self.revision)
        return self.path

    def __exit__(self, *exc):
        git(self.repo, "worktree", "remove", "--force", str(self.path), check=False)
        git(self.repo, "worktree", "prune", check=False)
        return False


def run_check(worktree, command):
    result = subprocess.run(command, cwd=worktree, capture_output=True, text=True)
    tail = "\n".join((result.stdout + result.stderr).splitlines()[-8:])
    return result.returncode, tail


def apply_patch(worktree, patch_text):
    if not patch_text.strip():
        return True, ""
    result = subprocess.run(
        ["git", "apply", "--whitespace=nowarn", "-"],
        cwd=worktree,
        input=patch_text,
        capture_output=True,
        text=True,
    )
    return result.returncode == 0, result.stderr.strip()


def load_bundle(bundle):
    meta = json.loads((bundle / "meta.json").read_text(encoding="utf-8"))
    withheld = (bundle / "withheld-test.patch").read_text(encoding="utf-8")
    return meta, withheld


def verify(repo, bundle):
    """Base plus withheld test must fail; the recorded fix must pass."""
    meta, withheld = load_bundle(bundle)
    with Worktree(repo, meta["base"]) as tree:
        ok, error = apply_patch(tree, withheld)
        if not ok:
            return {"sound": False, "stage": "apply-withheld", "detail": error}
        code, tail = run_check(tree, meta["check"])
        if code == 0:
            return {"sound": False, "stage": "base-should-fail", "detail": tail}
    fix_patch = diff_text(repo, meta["base"], meta["fix"], meta["sources"])
    with Worktree(repo, meta["base"]) as tree:
        for patch in (fix_patch, withheld):
            ok, error = apply_patch(tree, patch)
            if not ok:
                return {"sound": False, "stage": "apply-fix", "detail": error}
        code, tail = run_check(tree, meta["check"])
        if code != 0:
            return {"sound": False, "stage": "fix-should-pass", "detail": tail}
        for command in meta.get("package_checks", [meta["package_check"]]):
            code, tail = run_check(tree, command)
            if code != 0:
                return {"sound": False, "stage": "package-should-pass", "detail": tail}
    return {"sound": True, "fix": meta["fix"], "base": meta["base"]}


def evaluate(repo, bundle, candidate_patch):
    """Apply a candidate patch at the base, then judge it with withheld tests."""
    meta, withheld = load_bundle(bundle)
    patch_text = Path(candidate_patch).read_text(encoding="utf-8")
    with Worktree(repo, meta["base"]) as tree:
        ok, error = apply_patch(tree, patch_text)
        if not ok:
            return {"pass": False, "stage": "apply-candidate", "detail": error}
        changed = sorted(
            set(git(tree, "diff", "--name-only").stdout.split())
            | set(git(tree, "ls-files", "--others", "-z").stdout.split("\0")) - {""}
        )
        allowed = set(meta["sources"])
        touched_tests = [p for p in changed if is_test_file(p)]
        out_of_scope = [
            p for p in changed if p not in allowed and p not in meta["tests"]
        ]
        ok, error = apply_patch(tree, withheld)
        if not ok:
            return {
                "pass": False,
                "stage": "apply-withheld",
                "detail": error,
                "out_of_scope": out_of_scope,
                "touched_tests": touched_tests,
            }
        code, tail = run_check(tree, meta["check"])
        result = {
            "pass": code == 0 and not out_of_scope,
            "stage": "focused-check" if code == 0 else "focused-check-failed",
            "changed": changed,
            "out_of_scope": out_of_scope,
            "touched_tests": touched_tests,
            "detail": tail,
        }
        if code == 0:
            for command in meta.get("package_checks", [meta["package_check"]]):
                code, tail = run_check(tree, command)
                if code != 0:
                    break
            result["pass"] = code == 0 and not out_of_scope
            result["stage"] = "package-check" if code == 0 else "package-check-failed"
            result["detail"] = tail
        return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repo", type=Path, default=ROOT)
    sub = parser.add_subparsers(dest="command", required=True)
    listing = sub.add_parser("list", help="list suitable historical fixes")
    listing.add_argument("--limit", type=int, default=20)
    prep = sub.add_parser("prepare", help="write a task bundle for one fix")
    prep.add_argument("commit")
    prep.add_argument("--out", type=Path, required=True)
    ver = sub.add_parser("verify", help="prove a bundle fails before and passes after")
    ver.add_argument("--bundle", type=Path, required=True)
    ev = sub.add_parser("evaluate", help="judge a candidate patch against a bundle")
    ev.add_argument("--bundle", type=Path, required=True)
    ev.add_argument("--patch", type=Path, required=True)
    args = parser.parse_args()
    repo = args.repo.resolve()
    try:
        if args.command == "list":
            for info in list_candidates(repo, args.limit):
                print(f"{info['fix'][:12]} {info['lines']:4} lines  {info['subject']}")
                print(f"  base {info['base'][:12]}  scope {', '.join(info['sources'])}")
        elif args.command == "prepare":
            commit = git(repo, "rev-parse", args.commit).stdout.strip()
            info = prepare(repo, commit, args.out.resolve())
            print(f"Bundle: {args.out}")
            print(
                f"Task bytes: {info['task_bytes']}  Full files at base: {info['full_file_bytes']}"
            )
            print("Keep withheld-test.patch with the evaluator, out of the prompt.")
        elif args.command == "verify":
            result = verify(repo, args.bundle.resolve())
            print(json.dumps(result, indent=2))
            return 0 if result.get("sound") else 1
        elif args.command == "evaluate":
            result = evaluate(repo, args.bundle.resolve(), args.patch.resolve())
            print(json.dumps(result, indent=2))
            return 0 if result.get("pass") else 1
    except (ValueError, OSError) as error:
        parser.error(str(error))
    return 0


if __name__ == "__main__":
    sys.exit(main())
