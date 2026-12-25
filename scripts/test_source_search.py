"""Behavior fixtures for scoped source search."""

import subprocess
import tempfile
import unittest
from pathlib import Path

HELPER = Path(__file__).with_name("source-search.py").resolve()


def search(scope, pattern, *flags):
    return subprocess.run(
        ["python3", str(HELPER), *flags, scope, pattern],
        capture_output=True,
    )


def write_fixture(root, name, content="fixture_marker\n"):
    path = root / name
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(content, encoding="utf-8")


class SourceSearchTest(unittest.TestCase):
    def test_scope_inputs_and_escape_hatch(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            for name in (
                "queries/jobs.sql",
                "migrations/001.sql",
                "typespec/main.tsp",
                "apigen/generated.go",
                "history/old.go",
                "openspec/changes/archive/old/spec.md",
                "AGENTS.md",
            ):
                write_fixture(root, name)

            result = search(root, "fixture_marker")
            full = search(root, "fixture_marker", "--full")
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(full.returncode, 0, full.stderr)
            for name in (b"jobs.sql", b"001.sql", b"main.tsp", b"old.go"):
                self.assertIn(name, result.stdout)
            for name in (b"generated.go", b"spec.md", b"AGENTS.md"):
                self.assertNotIn(name, result.stdout)
                self.assertIn(name, full.stdout)

    def test_generated_web_paths_in_nested_scope(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            write_fixture(root, "web/src/lib/generated/api.ts")
            write_fixture(root, "web/src/lib/docs/generated/api.json")
            write_fixture(root, "web/src/lib/docs/filters.ts", "fixture_marker\n" * 2)
            write_fixture(root, "web/src/lib/filters.ts")
            write_fixture(root, "web/src/lib/unrelated.ts", "different\n")

            for scope in (root, root / "web/src"):
                result = search(scope, "fixture_marker", "--files-only")
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(
                    result.stdout.decode().splitlines(),
                    [
                        str(root / "web/src/lib/docs/filters.ts"),
                        str(root / "web/src/lib/filters.ts"),
                    ],
                )
                full = search(scope, "fixture_marker", "--files-only", "--full")
                self.assertEqual(full.returncode, 0, full.stderr)
                self.assertIn(b"/lib/generated/api.ts\n", full.stdout)
                self.assertIn(b"/lib/docs/generated/api.json\n", full.stdout)

    def test_byte_limit_on_one_large_utf8_line(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            write_fixture(root, "large.txt", "markeré" + "x" * 1_000_000 + "\n")
            path = root / "large.txt"
            for limit, expected in (
                (0, b""),
                (9, b"1:marker"),
                (10, "1:markeré".encode()),
            ):
                with self.subTest(limit=limit):
                    result = search(path, "marker", "--max-bytes", str(limit))
                    self.assertEqual(result.returncode, 0, result.stderr)
                    self.assertEqual(result.stdout, expected)
                    self.assertIn(b"truncated", result.stderr)
                    self.assertIn(b"omit it", result.stderr)

    def test_byte_limit_on_sorted_paths_and_exact_boundary(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            write_fixture(root, "z.txt")
            write_fixture(root, "a.txt")
            flags = ("--files-only", "--full")
            first = f"{root / 'a.txt'}\n".encode()
            expected = first + f"{root / 'z.txt'}\n".encode()
            truncated = search(
                root, "fixture_marker", *flags, "--max-bytes", str(len(first))
            )
            exact = search(
                root, "fixture_marker", *flags, "--max-bytes", str(len(expected))
            )
            self.assertEqual(truncated.returncode, 0, truncated.stderr)
            self.assertEqual(truncated.stdout, first)
            self.assertIn(b"truncated", truncated.stderr)
            self.assertEqual(exact.returncode, 0, exact.stderr)
            self.assertEqual(exact.stdout, expected)
            self.assertEqual(exact.stderr, b"")

    def test_exit_codes_and_diagnostics(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            write_fixture(root, "source.txt")
            flags = ("--files-only", "--max-bytes", "0")
            missing = search(root, "absent", *flags)
            self.assertEqual(missing.returncode, 1)
            self.assertEqual(missing.stderr, b"")
            invalid_pattern = search(root, "[", *flags)
            self.assertEqual(invalid_pattern.returncode, 2)
            self.assertIn(b"regex parse error", invalid_pattern.stderr)
            invalid_scope = search(root / "missing", "fixture_marker", *flags)
            self.assertEqual(invalid_scope.returncode, 2)
            self.assertIn(b"missing", invalid_scope.stderr)
            invalid_limit = search(root, "fixture_marker", "--max-bytes", "-1")
            self.assertEqual(invalid_limit.returncode, 2)
            self.assertIn(b"--max-bytes must be nonnegative", invalid_limit.stderr)


if __name__ == "__main__":
    unittest.main()
