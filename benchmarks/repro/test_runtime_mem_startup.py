#!/usr/bin/env python3
"""Unit tests for benchmarks/repro/runtime-mem-startup.py (no GUI required).

Run with:
    python3 -I -m unittest benchmarks/repro/test_runtime_mem_startup.py
"""

import importlib.util
import sys
import unittest
from pathlib import Path

MOD_PATH = Path(__file__).resolve().parent / "runtime-mem-startup.py"
spec = importlib.util.spec_from_file_location("runtime_mem_startup", MOD_PATH)
rms = importlib.util.module_from_spec(spec)
sys.modules[spec.name] = rms
spec.loader.exec_module(rms)


class RuntimeMemStartupTests(unittest.TestCase):
    def test_parse_ps_output(self) -> None:
        sample = (
            "  123  45678 /System/Library/Frameworks/WebKit.framework/XPCServices/com.apple.WebKit.WebContent.xpc/Contents/MacOS/com.apple.WebKit.WebContent\n"
            "  bad  line\n"
            "  456  12345 /Applications/Test.app/Contents/MacOS/Test\n"
            "  789  23456 /System/Library/Frameworks/WebKit.framework/XPCServices/com.apple.WebKit.Networking.xpc/Contents/MacOS/com.apple.WebKit.Networking\n"
        )
        procs = rms.parse_ps_output(sample)
        self.assertEqual(len(procs), 3)
        wk = rms.webkit_pids(procs)
        self.assertEqual(set(wk.keys()), {123, 789})
        self.assertEqual(wk[123][0], 45678)
        self.assertEqual(wk[123][1], "com.apple.WebKit.WebContent")

    def test_parse_footprint_bytes(self) -> None:
        self.assertEqual(rms.parse_footprint_bytes("    phys_footprint: 100 MB\n"), 100 * 1024**2)
        self.assertEqual(rms.parse_footprint_bytes("    phys_footprint: 12.5 MB\n"), int(round(12.5 * 1024**2)))
        self.assertEqual(rms.parse_footprint_bytes("    phys_footprint: 512 KB\n"), 512 * 1024)
        self.assertEqual(rms.parse_footprint_bytes("    phys_footprint: 1.5 GB\n"), int(round(1.5 * 1024**3)))
        self.assertEqual(rms.parse_footprint_bytes("    phys_footprint: 2048 B\n"), 2048)
        self.assertIsNone(rms.parse_footprint_bytes("no footprint line here"))

    def test_validate_webkit_valid_cases(self) -> None:
        ok, reason, counts = rms.validate_webkit_processes([
            {"name": "com.apple.WebKit.WebContent"},
            {"name": "com.apple.WebKit.Networking"},
            {"name": "com.apple.WebKit.GPU"},
        ])
        self.assertTrue(ok)
        self.assertIsNone(reason)
        self.assertEqual(counts, {"webcontent": 1, "networking": 1, "gpu": 1, "other": 0})

        ok2, reason2, counts2 = rms.validate_webkit_processes([
            {"name": "com.apple.WebKit.WebContent"},
        ])
        self.assertTrue(ok2)
        self.assertIsNone(reason2)
        self.assertEqual(counts2["webcontent"], 1)

    def test_validate_webkit_invalid_cases(self) -> None:
        # Seven WebKit processes like Tauri run 1 in CI run 52910245290.
        seven = [
            {"name": "com.apple.WebKit.WebContent"},
            {"name": "com.apple.WebKit.WebContent"},
            {"name": "com.apple.WebKit.WebContent"},
            {"name": "com.apple.WebKit.Networking"},
            {"name": "com.apple.WebKit.Networking"},
            {"name": "com.apple.WebKit.Networking"},
            {"name": "com.apple.WebKit.GPU"},
        ]
        ok, reason, counts = rms.validate_webkit_processes(seven)
        self.assertFalse(ok)
        self.assertIn("3", reason)
        self.assertEqual(counts["webcontent"], 3)
        self.assertEqual(counts["networking"], 3)

        # Missing WebContent.
        ok0, reason0, _ = rms.validate_webkit_processes([
            {"name": "com.apple.WebKit.Networking"},
        ])
        self.assertFalse(ok0)
        self.assertIn("0", reason0)

        # Duplicate GPU.
        okg, reasong, _ = rms.validate_webkit_processes([
            {"name": "com.apple.WebKit.WebContent"},
            {"name": "com.apple.WebKit.GPU"},
            {"name": "com.apple.WebKit.GPU"},
        ])
        self.assertFalse(okg)
        self.assertIn("GPU", reasong)

        # Unknown WebKit helper.
        oko, reasono, _ = rms.validate_webkit_processes([
            {"name": "com.apple.WebKit.WebContent"},
            {"name": "com.apple.WebKit.SomethingElse"},
        ])
        self.assertFalse(oko)
        self.assertIn("other", reasono)

    def test_round_order_alternates(self) -> None:
        self.assertEqual(rms.round_order(1), ("gouri", "tauri"))
        self.assertEqual(rms.round_order(2), ("tauri", "gouri"))
        self.assertEqual(rms.round_order(3), ("gouri", "tauri"))
        self.assertEqual(rms.round_order(4), ("tauri", "gouri"))

    def test_summarize(self) -> None:
        s = rms.summarize([300.0, 100.0, 200.0])
        self.assertEqual(s, {"values": [300.0, 100.0, 200.0], "median": 200.0, "min": 100.0, "max": 300.0, "count": 3})
        self.assertIsNone(rms.summarize([]))


if __name__ == "__main__":
    unittest.main()
