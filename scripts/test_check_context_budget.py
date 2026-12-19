"""Tests for the inherited instruction-chain budget checker."""

import runpy
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).with_name("check-context-budget.py").resolve()
HELPER = runpy.run_path(str(SCRIPT))


class ContextBudgetTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name).resolve()
        (self.root / "AGENTS.md").write_text("root rules\n")
        package = self.root / "internal" / "pkg"
        package.mkdir(parents=True)
        (self.root / "internal" / "AGENTS.md").write_text("block\n")
        (package / "AGENTS.md").write_text("package rules here\n")

    def test_chain_sums_root_to_leaf(self):
        rows = HELPER["collect"](self.root)
        leaf = next(r for r in rows if r["path"].endswith("pkg/AGENTS.md"))
        self.assertEqual(leaf["depth"], 3)
        self.assertEqual(
            leaf["chain_bytes"],
            len(b"root rules\n") + len(b"block\n") + len(b"package rules here\n"),
        )
        root_row = next(r for r in rows if r["path"] == "AGENTS.md")
        self.assertEqual(root_row["depth"], 1)

    def test_invalid_root_fails(self):
        import subprocess
        import sys

        for target in (self.root / "missing", self.root / "AGENTS.md"):
            with self.subTest(target=target):
                result = subprocess.run(
                    [sys.executable, str(SCRIPT), "--root", str(target)],
                    capture_output=True,
                )
                self.assertEqual(result.returncode, 2)
                self.assertIn(b"not a directory", result.stderr)

    def test_ancestor_named_node_modules_still_audits(self):
        nested = self.root / "node_modules" / "repo"
        nested.mkdir(parents=True)
        (nested / "AGENTS.md").write_text("rules\n")
        rows = HELPER["collect"](nested)
        self.assertEqual([row["path"] for row in rows], ["AGENTS.md"])

    def test_skips_vendored_trees(self):
        vendored = self.root / "node_modules" / "dep"
        vendored.mkdir(parents=True)
        (vendored / "AGENTS.md").write_text("vendored\n")
        paths = [r["path"] for r in HELPER["collect"](self.root)]
        self.assertFalse(any("node_modules" in p for p in paths))


if __name__ == "__main__":
    unittest.main()
