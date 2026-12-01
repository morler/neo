"""Exercise the branch and comparison contracts with local fixtures only."""
import json
from pathlib import Path
import unittest

from decide import EXAMPLE_STATE, compare_legacy, decide, fixture_transport, request_for

HERE = Path(__file__).resolve().parent
FIXTURES = json.loads((HERE / "fixtures.json").read_text(encoding="utf-8"))
REQUEST = json.loads((HERE / "request.json").read_text(encoding="utf-8"))


class OfflineTrial(unittest.TestCase):
    def test_generated_example_matches_request(self):
        self.assertEqual(request_for(EXAMPLE_STATE), REQUEST)

    def test_published_rubric_and_example(self):
        samples = json.loads((HERE / "cases.json").read_text(encoding="utf-8"))
        choice = REQUEST["questions"]["support_intent"]
        for sample in (row for row in samples if "question" in row):
            self.assertEqual(choice["criteria"], sample["question"]["criteria"])
            self.assertEqual(set(choice["criteria"]), set(sample["labels"]))
        self.assertEqual(REQUEST["state"], {"ticket": {"text": samples[0]["state"]}})

    def test_default_is_offline(self):
        self.assertEqual(decide(EXAMPLE_STATE), {
            "route": "review", "reason": "no_offline_transport", "label": None, "model": None,
        })

    def test_decision_branches(self):
        for case in FIXTURES["cases"]:
            with self.subTest(case=case["id"]):
                calls = []

                def transport(request):
                    calls.append(request)
                    return fixture_transport(case)(request)

                expected = case["expected"]
                state = {**case["state"], "expected": "must stay out of the request"}
                result = decide(state, transport)
                self.assertEqual(len(calls), expected["calls"])
                for sent in calls:
                    self.assertEqual(sent, {**REQUEST, "state": case["state"]})
                self.assertEqual(result, {
                    "route": "label" if expected["label"] is not None else "review",
                    "reason": expected["reason"],
                    "label": expected["label"],
                    "model": (case["response"] or {}).get("model"),
                })

    def test_legacy_comparison(self):
        for case in FIXTURES["comparisons"]:
            with self.subTest(case=case):
                self.assertEqual(compare_legacy({"label": case["label"]}, case["task_id"],
                                                case["legacy_record"]), case["expected"])


if __name__ == "__main__":
    unittest.main(verbosity=2)
