import importlib.util
import pathlib
import tempfile
import unittest

MODULE_PATH = pathlib.Path(__file__).with_name("compare-init.py")
SPEC = importlib.util.spec_from_file_location("compare_init", MODULE_PATH)
assert SPEC and SPEC.loader
ci = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(ci)


def write(root: pathlib.Path, rel: str, text: str) -> None:
    p = root / rel
    p.parent.mkdir(parents=True, exist_ok=True)
    p.write_text(text, encoding="utf-8")


class CompareInitTest(unittest.TestCase):
    def setUp(self) -> None:
        self._tmp = tempfile.TemporaryDirectory()
        self.base = pathlib.Path(self._tmp.name)
        self.ref = self.base / "tauri"
        self.got = self.base / "gouri"
        self.ref.mkdir()
        self.got.mkdir()

    def tearDown(self) -> None:
        self._tmp.cleanup()

    def test_identical_passes(self) -> None:
        write(self.ref, "a.txt", "hello\n")
        write(self.got, "a.txt", "hello\n")
        _, code = ci.compare_trees(
            self.ref, self.got, "android", extra_files={}, normalize_rules=[], expected_diffs=[]
        )
        self.assertEqual(code, 0)

    def test_missing_file_fails(self) -> None:
        write(self.ref, "a.txt", "hello\n")
        write(self.ref, "only-tauri.txt", "missing\n")
        write(self.got, "a.txt", "hello\n")
        report, code = ci.compare_trees(
            self.ref, self.got, "android", extra_files={}, normalize_rules=[], expected_diffs=[]
        )
        self.assertEqual(code, 1)
        self.assertIn("UNEXPECTED only-tauri.txt", report)

    def test_extra_file_fails_unless_listed_and_stale_extra_fails(self) -> None:
        write(self.ref, "a.txt", "hello\n")
        write(self.got, "a.txt", "hello\n")
        write(self.got, "extra.txt", "extra\n")

        # Unlisted extra fails.
        report, code = ci.compare_trees(
            self.ref, self.got, "android", extra_files={}, normalize_rules=[], expected_diffs=[]
        )
        self.assertEqual(code, 1)
        self.assertIn("UNEXPECTED extra.txt", report)

        # Listed extra passes.
        _, code = ci.compare_trees(
            self.ref,
            self.got,
            "android",
            extra_files={"extra.txt": "expected helper"},
            normalize_rules=[],
            expected_diffs=[],
        )
        self.assertEqual(code, 0)

        # Listed extra that no longer occurs fails.
        (self.got / "extra.txt").unlink()
        report, code = ci.compare_trees(
            self.ref,
            self.got,
            "android",
            extra_files={"extra.txt": "expected helper"},
            normalize_rules=[],
            expected_diffs=[],
        )
        self.assertEqual(code, 1)
        self.assertIn("STALE EXTRA FILE extra.txt", report)

    def test_exact_line_diff_list_and_stale_entry(self) -> None:
        write(self.ref, "BuildTask.kt", "line1\nold2\nline3\n")
        write(self.got, "BuildTask.kt", "line1\nnew2\nline3\n")
        allowed = [
            ci.ExpectedDiff("BuildTask.kt", 2, "tauri", "Go hook"),
            ci.ExpectedDiff("BuildTask.kt", 2, "gouri", "Go hook"),
        ]
        # Exact listed lines pass.
        _, code = ci.compare_trees(
            self.ref, self.got, "android", extra_files={}, normalize_rules=[], expected_diffs=allowed
        )
        self.assertEqual(code, 0)

        # Unlisted change on another line of the same file fails.
        write(self.got, "BuildTask.kt", "line1\nnew2\nBROKEN\n")
        report, code = ci.compare_trees(
            self.ref, self.got, "android", extra_files={}, normalize_rules=[], expected_diffs=allowed
        )
        self.assertEqual(code, 1)
        self.assertIn("UNEXPECTED DIFF BuildTask.kt", report)

        # Same change at a different line fails.
        write(self.ref, "BuildTask.kt", "old2\nline2\nline3\n")
        write(self.got, "BuildTask.kt", "new2\nline2\nline3\n")
        _, code = ci.compare_trees(
            self.ref, self.got, "android", extra_files={}, normalize_rules=[], expected_diffs=allowed
        )
        self.assertEqual(code, 1)

        # Listed diff that no longer occurs fails.
        write(self.ref, "BuildTask.kt", "line1\nsame\nline3\n")
        write(self.got, "BuildTask.kt", "line1\nsame\nline3\n")
        report, code = ci.compare_trees(
            self.ref, self.got, "android", extra_files={}, normalize_rules=[], expected_diffs=allowed
        )
        self.assertEqual(code, 1)
        self.assertIn("STALE EXPECTED DIFF BuildTask.kt", report)

    def test_normalize_one_way_both_directions_and_stale(self) -> None:
        rule = [ci.NormalizeRule("x.kt", 1, "runGoBuild", "runTauriCli", "method rename")]

        # Forward direction (Gouri has runGoBuild, Tauri has runTauriCli) passes.
        write(self.ref, "x.kt", "fun runTauriCli()\n")
        write(self.got, "x.kt", "fun runGoBuild()\n")
        _, code = ci.compare_trees(
            self.ref, self.got, "android", extra_files={}, normalize_rules=rule, expected_diffs=[]
        )
        self.assertEqual(code, 0)

        # Reverse direction (Tauri has runGoBuild, Gouri has runTauriCli) MUST fail.
        write(self.ref, "x.kt", "fun runGoBuild()\n")
        write(self.got, "x.kt", "fun runTauriCli()\n")
        report, code = ci.compare_trees(
            self.ref, self.got, "android", extra_files={}, normalize_rules=rule, expected_diffs=[]
        )
        self.assertEqual(code, 1)
        self.assertIn("STALE NORMALIZE RULE x.kt:1", report)
        self.assertIn("UNEXPECTED DIFF x.kt", report)

        # Same replacement in an unlisted file MUST fail.
        write(self.ref, "other.kt", "fun runTauriCli()\n")
        write(self.got, "other.kt", "fun runGoBuild()\n")
        write(self.ref, "x.kt", "fun runTauriCli()\n")
        write(self.got, "x.kt", "fun runGoBuild()\n")
        report, code = ci.compare_trees(
            self.ref, self.got, "android", extra_files={}, normalize_rules=rule, expected_diffs=[]
        )
        self.assertEqual(code, 1)
        self.assertIn("UNEXPECTED DIFF other.kt", report)

        # Rule that no longer occurs (both sides identical) MUST fail.
        write(self.ref, "x.kt", "fun runTauriCli()\n")
        write(self.got, "x.kt", "fun runTauriCli()\n")
        report, code = ci.compare_trees(
            self.ref, self.got, "android", extra_files={}, normalize_rules=rule, expected_diffs=[]
        )
        self.assertEqual(code, 1)
        self.assertIn("STALE NORMALIZE RULE x.kt:1", report)


if __name__ == "__main__":
    unittest.main()
