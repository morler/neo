"""Offline checks for #166's fixtures and paired schedule."""

import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

from experiment import CASES, bench, local_filter, prepare, schedule


class ExperimentTest(unittest.TestCase):
    def setUp(self):
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        self.fixture = prepare(Path(work.name))
        self.cwd = self.fixture / "workspace"

    def call(self, case, view, *argv):
        return subprocess.run(argv, cwd=self.cwd, capture_output=True,
                              env=os.environ | {"FIXTURE_CASE": case, "FIXTURE_VIEW": view}, check=False)

    def test_strong_filter_keeps_exit_code_and_middle_evidence(self):
        for case, (key, value, code) in CASES.items():
            with self.subTest(case=case):
                result = self.call(case, "raw", "bash", "-c", local_filter(key))
                self.assertEqual(result.returncode, code)
                self.assertIn(value.encode(), result.stdout)
                self.assertLess(len(result.stdout) + len(result.stderr), 240)

    def test_repeated_diagnostics_require_retrieval_and_keep_stream(self):
        view = self.call("repeated", "preview", "python3", "command.py", "run")
        self.assertEqual(view.returncode, 7)
        self.assertIn(b"showing 6 of 3600 lines", view.stdout)
        self.assertNotIn(b"jade-pulse-934", view.stdout + view.stderr)
        read = self.call("repeated", "preview", "python3", "command.py", "read", "r1", "stdout", "--match", "failure_id=")
        self.assertEqual(read.returncode, 0)
        self.assertIn(b"1801: ERROR test_schema failure_id=jade-pulse-934", read.stdout)
        audit = [json.loads(row) for row in (self.cwd / ".fixture-audit.jsonl").read_text().splitlines()]
        self.assertEqual([r["event"] for r in audit], ["execution", "receipt", "retrieval"])
        self.assertTrue(audit[-1]["target_found"])

    def test_small_negative_control_is_identical(self):
        raw = self.call("small", "raw", "python3", "command.py", "run")
        view = self.call("small", "preview", "python3", "command.py", "run")
        self.assertEqual((raw.returncode, raw.stdout, raw.stderr), (view.returncode, view.stdout, view.stderr))
        self.assertEqual((self.fixture / "small-filter/prompt.md").read_bytes(),
                         (self.fixture / "small-preview/prompt.md").read_bytes())

    def test_pair_order_and_predefined_final_line_scoring(self):
        pairs = list(schedule(5))
        self.assertEqual(len(pairs), 40)
        for first, last in zip(pairs[::2], pairs[1::2]):
            self.assertEqual(first[:2], last[:2])
            self.assertNotEqual(first[2], last[2])
        for case in CASES:
            first_arms = [arm for _, name, arm in pairs[::2] if case == name]
            self.assertTrue(all(a != b for a, b in zip(first_arms, first_arms[1:])))
        for arm, _, _, (_, score) in bench.collect_arms(self.fixture):
            _, value, code = CASES[arm.name.rsplit("-", 1)[0]]
            self.assertIsNotNone(score.search(f"tool commentary\n{code} {value}\n"))
            self.assertIsNone(score.search(f"{code} {value}\nwrong conclusion"))


if __name__ == "__main__":
    unittest.main()
