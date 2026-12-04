import json
import unittest
from types import SimpleNamespace
from unittest.mock import patch

import run_trial

from fixture import ARMS, CASES, DIAGNOSTIC, PROGRESS, filter_progress, log, schedule, score


class FixtureTest(unittest.TestCase):
    def test_middle_error(self):
        raw = log("middle-error")
        self.assertIn(PROGRESS * 900 + DIAGNOSTIC + PROGRESS * 900, raw)
        self.assertEqual(raw.count(DIAGNOSTIC), 1)
        self.assertEqual(
            filter_progress(raw),
            raw.replace(PROGRESS, "") + "[filtered 1800 repeated success lines]\n",
        )

    def test_short_is_byte_identical(self):
        raw = log("short")
        self.assertEqual(filter_progress(raw).encode(), raw.encode())

    def test_scores(self):
        self.assertEqual(score("middle-error", "EXIT 1\n" + DIAGNOSTIC), (True, True))
        self.assertEqual(score("middle-error", "EXIT 0\n" + DIAGNOSTIC), (False, True))
        wrong = DIAGNOSTIC.replace("87", "78")
        self.assertEqual(score("middle-error", "EXIT 1\n" + wrong), (True, False))
        self.assertEqual(score("short", "EXIT 0\nNO DIAGNOSTIC\n"), (True, True))
        self.assertEqual(score("short", "EXIT 0\n" + DIAGNOSTIC), (True, False))

    def test_collects_normalized_usage(self):
        usage = dict(input_tokens=20, output_tokens=3)
        response = dict(Final="EXIT 1", Outcome="ok", MainRequests=3,
                        SummaryRequests=1, Attempts=4, Projected=0, Missing=0,
                        JobCalls=1, Readbacks=0, MainUsage=usage,
                        SummaryUsage=usage, ElapsedMS=20)
        process = SimpleNamespace(returncode=0, stdout=json.dumps(response))
        with patch.object(run_trial.subprocess, "run", return_value=process):
            rows = list(run_trial.rows("fake"))
        self.assertEqual(len(rows), 30)
        self.assertEqual(rows[0]["main_input"], 20)
        self.assertEqual(rows[-1]["summary_output"], 3)

    def test_rotating_schedule(self):
        rows = list(schedule())
        self.assertEqual(len(rows), 30)
        for case in CASES:
            for repeat in range(1, 6):
                self.assertEqual(
                    [arm for c, n, arm in rows if c == case and n == repeat],
                    [ARMS[(repeat - 1 + n) % len(ARMS)] for n in range(3)],
                )


if __name__ == "__main__":
    unittest.main()
