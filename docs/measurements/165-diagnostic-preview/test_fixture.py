"""Offline checks for #165; no model, credentials, or network."""

import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

from command import CASES, LIMIT

COMMAND = Path(__file__).with_name("command.py").resolve()


class FixtureTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.cwd = Path(temp.name)

    def call(self, case, view, *args):
        return subprocess.run([sys.executable, COMMAND, *args], cwd=self.cwd,
                              env=os.environ | {"FIXTURE_CASE": case, "FIXTURE_VIEW": view},
                              capture_output=True, check=False)

    def audit(self):
        return [json.loads(row) for row in (self.cwd / ".fixture-audit.jsonl").read_text().splitlines()]

    def test_middle_error_survives_preview_and_is_absent_from_head_tail(self):
        raw = self.call("middle", "raw", "run")
        view = self.call("middle", "preview", "run")
        value = CASES["middle"][0].encode()
        self.assertEqual(raw.returncode, 7)
        self.assertEqual(view.returncode, 7)
        self.assertGreater(len(raw.stdout), 65536)
        self.assertNotIn(value, raw.stdout[:32768] + raw.stdout[-32768:])
        self.assertIn(b"1801: ERROR test_schema", view.stdout)
        self.assertIn(value, view.stdout)
        self.assertIn(b"1: FAIL test_schema", view.stderr)
        self.assertIn(b"showing 1 of 3600 lines", view.stdout)
        self.assertLess(len(view.stdout) + len(view.stderr), 1024)

    def test_retrieval_returns_omitted_evidence_from_original_stream(self):
        view = self.call("lookup", "preview", "run")
        value = CASES["lookup"][0].encode()
        self.assertEqual(view.returncode, 7)
        self.assertNotIn(value, view.stdout + view.stderr)
        self.assertIn(b"saved as r1", view.stdout)
        lookup = self.call("lookup", "preview", "read", "r1", "stdout", "--match", "handshake_id")
        self.assertEqual(lookup.returncode, 0)
        self.assertIn(value, lookup.stdout)
        miss = self.call("lookup", "preview", "read", "r1", "stdout", "--lines", "1:3600")
        self.assertIn(b"more matches omitted", miss.stdout)
        self.assertNotIn(value, miss.stdout)
        stderr = self.call("lookup", "preview", "read", "r1", "stderr", "--lines", "1:1")
        self.assertIn(b"1: FAIL", stderr.stdout)
        rows = self.audit()
        self.assertEqual([r["event"] for r in rows], ["execution", "receipt", "retrieval", "retrieval", "retrieval"])
        self.assertTrue(rows[2]["target_found"])
        self.assertFalse(rows[3]["target_found"])
        self.assertFalse(rows[4]["target_found"])

    def test_short_and_failed_snapshot_are_byte_identical_to_raw(self):
        for case in ("small", "middle"):
            if case == "middle":
                (self.cwd / ".fixture-runs").touch()
            raw = self.call(case, "raw", "run")
            view = self.call(case, "preview", "run")
            self.assertEqual((raw.returncode, raw.stdout, raw.stderr), (view.returncode, view.stdout, view.stderr))
        self.assertNotIn("receipt", [r["event"] for r in self.audit()])

    def test_fixed_emitter_stays_within_snapshot_limit(self):
        for case in CASES:
            raw = self.call(case, "raw", "run")
            self.assertLessEqual(len(raw.stdout) + len(raw.stderr), LIMIT)


if __name__ == "__main__":
    unittest.main()
