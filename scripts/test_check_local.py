"""Behavior fixtures for the local check planner."""

import importlib.util
import io
import stat
import subprocess
import tempfile
import unittest
from contextlib import redirect_stdout
from pathlib import Path
from unittest.mock import patch

spec = importlib.util.spec_from_file_location(
    "check_local", Path(__file__).with_name("check-local.py")
)
helper = importlib.util.module_from_spec(spec)
spec.loader.exec_module(helper)


class LocalChecks(unittest.TestCase):
    def test_quick_selects_and_deduplicates_matching_tests(self):
        paths = [
            "internal/pkg/code.go",
            "internal/pkg/code_test.go",
            "tools/gen-contracts/main.go",
            "web/src/routes/[slug]/+page.server.ts",
            "web/src/routes/[slug]/page.server.spec.ts",
            "scripts/check-local.py",
            "scripts/test_check_local.py",
            "scripts/discover_boards.py",
            "scripts/test_discover_boards.py",
        ]
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            for name in paths:
                path = root / name
                path.parent.mkdir(parents=True, exist_ok=True)
                path.touch()
            with patch.object(helper, "ROOT", root):
                commands, reason = helper.quick_plan(paths)
        self.assertIsNone(reason)
        self.assertEqual(
            commands,
            [
                ["go", "test", "./internal/pkg"],
                ["go", "-C", "tools", "test", "./gen-contracts"],
                [
                    "pnpm",
                    "--dir",
                    "web",
                    "exec",
                    "vitest",
                    "run",
                    "src/routes/[slug]/page.server.spec.ts",
                ],
                [helper.sys.executable, "-B", "scripts/test_check_local.py"],
                [helper.sys.executable, "-B", "scripts/test_discover_boards.py"],
            ],
        )

    def test_quick_fallback_dry_run_covers_full_plan(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            for name in ("go.mod", "web/src/unmatched.ts", "scripts/unmatched.py"):
                path = root / name
                path.parent.mkdir(parents=True, exist_ok=True)
                path.touch()
            tagged = root / "internal/tagged_test.go"
            tagged.parent.mkdir()
            tagged.write_text("//go:build integration\n\npackage internal\n")
            for paths in (
                [],
                ["go.mod"],
                ["deleted.go"],
                ["internal/tagged_test.go"],
                ["web/src/unmatched.ts"],
                ["scripts/unmatched.py"],
            ):
                with self.subTest(paths=paths):
                    output = io.StringIO()
                    with (
                        patch.object(helper, "ROOT", root),
                        patch.object(
                            helper.sys,
                            "argv",
                            [
                                "check-local.py",
                                "--base",
                                "main",
                                "--quick",
                                "--summary",
                            ],
                        ),
                        patch.object(helper, "changes", return_value=("abc", paths)),
                        patch.object(helper, "execute") as execute,
                        patch.object(helper.tempfile, "NamedTemporaryFile") as log,
                        redirect_stdout(output),
                    ):
                        self.assertEqual(helper.main(), 0)
                    execute.assert_not_called()
                    log.assert_not_called()
                    self.assertIn("full fallback", output.getvalue())
                    self.assertIn(
                        "PLAN go vet -tags=integration ./...", output.getvalue()
                    )
                    self.assertIn("PLAN pnpm --dir web run test", output.getvalue())
                    if paths:
                        self.assertIn(f"--file {paths[0]}", output.getvalue())
                        self.assertNotIn("--all-files", output.getvalue())

    def test_unknown_base_falls_back_even_when_git_is_unavailable(self):
        output = io.StringIO()
        with (
            patch.object(helper.sys, "argv", ["check-local.py", "--base", "missing"]),
            patch.object(helper, "git", side_effect=FileNotFoundError("git")),
            redirect_stdout(output),
        ):
            self.assertEqual(helper.main(), 0)
        self.assertIn("full fallback", output.getvalue())
        self.assertIn("PLAN pnpm --dir web run test", output.getvalue())

    def test_successful_focused_summary(self):
        output = io.StringIO()
        with (
            tempfile.TemporaryDirectory() as directory,
            patch.object(
                helper.sys,
                "argv",
                ["check-local.py", "--base", "main", "--quick", "--run", "--summary"],
            ),
            patch.object(
                helper, "changes", return_value=("abc", ["scripts/check-local.py"])
            ),
            patch.object(helper.tempfile, "tempdir", directory),
            patch.object(
                helper.subprocess,
                "run",
                return_value=subprocess.CompletedProcess([], 0),
            ) as run,
            redirect_stdout(output),
        ):
            self.assertEqual(helper.main(), 0)
            run.assert_called_once()
            self.assertEqual(
                run.call_args.args[0],
                [
                    "sh",
                    "scripts/heavy.sh",
                    helper.sys.executable,
                    "-B",
                    "scripts/test_check_local.py",
                ],
            )
        self.assertIn("Focused local tests", output.getvalue())
        self.assertIn("PASS (0)", output.getvalue())

    def test_summary_captures_output_and_reports_all_statuses(self):
        output = io.StringIO()
        large = b"A" * 20000

        def run(command, *, cwd, check, stdout, stderr):
            self.assertFalse(check)
            self.assertEqual(cwd, helper.ROOT)
            self.assertEqual(stderr, subprocess.STDOUT)
            stdout.write(large)
            if command[-1] == "missing":
                raise FileNotFoundError("missing launcher")
            if command[-1] == "fail":
                stdout.write(b"\nAssertionError: expected 42, got 0\n")
            return subprocess.CompletedProcess(
                command, 5 if command[-1] == "fail" else 0
            )

        commands = [["first", "x" * 300, "fail"], ["second", "missing"], ["third"]]
        with (
            tempfile.TemporaryDirectory() as directory,
            patch.object(
                helper.sys,
                "argv",
                ["check-local.py", "--base", "main", "--run", "--summary"],
            ),
            patch.object(helper, "changes", return_value=("abc", ["internal/file.go"])),
            patch.object(
                helper, "plan", return_value=(helper.ci.Scope(True, False), commands)
            ),
            patch.object(helper.tempfile, "tempdir", directory),
            patch.object(helper.subprocess, "run", side_effect=run),
            redirect_stdout(output),
        ):
            self.assertEqual(helper.main(), 1)
            (log,) = Path(directory).iterdir()
            self.assertEqual(stat.S_IMODE(log.stat().st_mode), 0o600)
            content = log.read_bytes()
            self.assertEqual(content.count(large), 3)
            self.assertIn(b"missing launcher", content)
            self.assertIn(b"x" * 300, content)
            self.assertIn(str(log), output.getvalue())
        report = output.getvalue()
        self.assertLess(len(report), 1000)
        for status in ("FAIL (5)", "FAIL (127)", "PASS (0)"):
            self.assertIn(status, report)
        self.assertNotIn("A" * 20, report)
        self.assertIn("AssertionError: expected 42, got 0", report)

    def test_fixtures(self):
        for path in (
            "internal/api/handler/signature.go",
            "migrations/999.sql",
            "typespec/main.tsp",
            "web/src/Page.svelte",
            "scripts/run.sh",
            "docs/example.md",
        ):
            with self.subTest(path=path):
                scope, commands = helper.plan([path], "selected-base")
                self.assertIn(path, commands[2])
                self.assertIn(["go", "test", "./..."], commands)
                if scope.backend:
                    self.assertIn(["go", "vet", "-tags=integration", "./..."], commands)
        self.assertTrue(helper.plan(["unknown.xyz"], "selected-base")[0].backend)
        self.assertTrue(helper.plan(None, "selected-base")[0].web)

    def test_committed_go_checks_use_selected_base(self):
        _, commands = helper.plan(["internal/example.go"], "abc123")
        lint = next(command for command in commands if command[0] == "golangci-lint")
        self.assertIn("--new-from-rev=abc123", lint)

    def test_dirty_secret_inputs_are_explicitly_unscanned(self):
        output = io.StringIO()
        with (
            patch.object(helper.sys, "argv", ["check-local.py", "--base", "main"]),
            patch.object(
                helper,
                "changes",
                return_value=("abc", ["unstaged.env", "untracked.env"]),
            ),
            patch.object(
                helper, "git", return_value=b" M unstaged.env\n?? untracked.env\n"
            ),
            redirect_stdout(output),
        ):
            self.assertEqual(helper.main(), 0)
        self.assertIn("staged diff only", output.getvalue())
        self.assertIn("NOT scanned for secrets", output.getvalue())

    def test_change_sources_and_rename_endpoints(self):
        with patch.object(
            helper,
            "git",
            side_effect=[
                b"abc\n",
                b"old.go\0new.go\0",
                b"unstaged.sh\0",
                b"staged.sql\0",
                b"untracked.svelte\0",
            ],
        ) as git:
            base, paths = helper.changes("main")
        self.assertEqual(base, "abc")
        self.assertEqual(len(paths), 5)
        self.assertIn("old.go", paths)
        self.assertIn("new.go", paths)
        self.assertIn("--no-renames", git.call_args_list[1].args)

    def test_failures_propagate_and_remaining_checks_run(self):
        with patch.object(
            helper.subprocess,
            "run",
            side_effect=[
                subprocess.CompletedProcess([], 1),
                subprocess.CompletedProcess([], 0),
            ],
        ) as run:
            self.assertEqual(helper.execute([["first"], ["lefthook", "run"]]), 1)
            self.assertEqual(run.call_count, 2)
        # Ordinary commands queue for a heavy slot; lefthook's hooks queue themselves.
        self.assertEqual(
            run.call_args_list[0].args[0], ["sh", "scripts/heavy.sh", "first"]
        )
        self.assertEqual(run.call_args_list[1].args[0], ["lefthook", "run"])


if __name__ == "__main__":
    unittest.main()
