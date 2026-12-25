"""Tests for the historical-fix benchmark harness."""

import json
import runpy
import subprocess
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).with_name("agent-bench.py").resolve()
HELPER = runpy.run_path(str(SCRIPT))


def run(repo, *args):
    subprocess.run(["git", "-C", str(repo), *args], check=True, capture_output=True)


def commit_all(repo, message):
    run(repo, "add", "-A")
    run(
        repo,
        "-c",
        "user.name=Fixture",
        "-c",
        "user.email=f@example.invalid",
        "-c",
        "commit.gpgsign=false",
        "commit",
        "-qm",
        message,
    )
    return subprocess.run(
        ["git", "-C", str(repo), "rev-parse", "HEAD"],
        check=True,
        capture_output=True,
        text=True,
    ).stdout.strip()


class AgentBenchTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.repo = Path(temporary.name).resolve()
        run(self.repo, "init", "-q")
        (self.repo / "pkg").mkdir()
        (self.repo / "pkg" / "__init__.py").write_text("")
        (self.repo / "pkg" / "calc.py").write_text("def add(a, b):\n    return a - b\n")
        (self.repo / "scripts").mkdir()
        (self.repo / "pkg" / "test_calc.py").write_text(
            "import unittest\nfrom pkg.calc import add\n\n"
            "class AddTest(unittest.TestCase):\n"
            "    def test_add(self):\n        self.assertEqual(add(1, 1), 2)\n"
        )
        self.base = commit_all(self.repo, "feat: add calc")
        (self.repo / "pkg" / "calc.py").write_text("def add(a, b):\n    return a + b\n")
        (self.repo / "pkg" / "test_calc.py").write_text(
            "import unittest\nfrom pkg.calc import add\n\n"
            "class AddTest(unittest.TestCase):\n"
            "    def test_add(self):\n        self.assertEqual(add(1, 1), 2)\n"
            "    def test_add_negative(self):\n        self.assertEqual(add(-1, 1), 0)\n"
        )
        self.fix = commit_all(
            self.repo, "fix(calc): add instead of subtract\n\nAdding must not subtract."
        )

    def test_candidate_and_prepare(self):
        info = HELPER["candidate"](self.repo, self.fix)
        self.assertIsNotNone(info)
        self.assertEqual(info["sources"], ["pkg/calc.py"])
        bundle = self.repo / "bundle"
        prepared = HELPER["prepare"](self.repo, self.fix, bundle)
        self.assertIn("test_add_negative", prepared["withheld_tests"])
        task = (bundle / "task.md").read_text()
        self.assertIn(self.base, task)
        self.assertNotIn("return a + b", task)
        withheld = (bundle / "withheld-test.patch").read_text()
        self.assertIn("test_add_negative", withheld)
        meta = json.loads((bundle / "meta.json").read_text())
        self.assertEqual(meta["fix"], self.fix)

    def test_rejects_feature_and_cross_package(self):
        self.assertIsNone(HELPER["candidate"](self.repo, self.base))
        (self.repo / "other").mkdir()
        (self.repo / "other" / "x.py").write_text("X = 1\n")
        (self.repo / "pkg" / "calc.py").write_text(
            "def add(a, b):\n    return a + b + 1\n"
        )
        cross = commit_all(self.repo, "fix: cross package change")
        self.assertIsNone(HELPER["candidate"](self.repo, cross))

    def test_standalone_python_tree_uses_discovery(self):
        command = HELPER["python_check"](".github/scripts/test_ci_changes.py")
        self.assertIn("discover", command)
        self.assertIn(".github/scripts", command)

    def test_verify_and_evaluate_with_python_check(self):
        bundle = self.repo / "bundle"
        prepared = HELPER["prepare"](self.repo, self.fix, bundle)
        # The generated command must run the fixture tests unmodified.
        self.assertIn("pkg.test_calc", prepared["check"])
        self.assertIn("-m", prepared["check"])
        self.assertIn("test_add_negative", prepared["check"])
        result = HELPER["verify"](self.repo, bundle)
        self.assertTrue(result["sound"], result)
        good = HELPER["diff_text"](self.repo, self.base, self.fix, ["pkg/calc.py"])
        patch_file = self.repo / "candidate.patch"
        patch_file.write_text(good)
        judged = HELPER["evaluate"](self.repo, bundle, patch_file)
        self.assertTrue(judged["pass"], judged)
        self.assertEqual(judged["out_of_scope"], [])
        empty = self.repo / "empty.patch"
        empty.write_text("")
        refused = HELPER["evaluate"](self.repo, bundle, empty)
        self.assertFalse(refused["pass"], refused)
        outside = self.repo / "outside.patch"
        outside.write_text(
            good
            + "diff --git a/outside.txt b/outside.txt\n"
            + "new file mode 100644\n"
            + "--- /dev/null\n+++ b/outside.txt\n@@ -0,0 +1 @@\n+extra\n"
        )
        judged = HELPER["evaluate"](self.repo, bundle, outside)
        self.assertFalse(judged["pass"], judged)
        self.assertEqual(judged["out_of_scope"], ["outside.txt"])


if __name__ == "__main__":
    unittest.main()
