#!/usr/bin/env python3
"""Join #165 usage and audit, and rescore final answer lines explicitly."""

import argparse
import csv
import json
from pathlib import Path
import re

from command import CASES


def grade(report, audit, output):
    with (report / "results/runs.csv").open(encoding="utf-8", newline="") as source:
        reader = csv.DictReader(source)
        rows = list(reader)
        columns = list(reader.fieldnames)
    events = [json.loads(line) for line in audit.read_text(encoding="utf-8").splitlines()]
    if len(rows) != len(events) or not rows:
        raise ValueError("runner and audit counts differ, or no rows")
    failures = (report / "summary.md").read_text(encoding="utf-8").splitlines()
    for row, event in zip(rows, events):
        case, view = row["arm"].rsplit("-", 1)
        if (case, view) != (event["case"], event["view"]):
            raise ValueError("runner and audit row order differs")
        correct = row["success"] == "1"
        label = f"- {row['arm']}/r{row['run']}: final answer did not match output_regex ("
        if not correct and any(line.startswith(label) for line in failures):
            captures = list((report / "results").glob(f"raw-*/{row['arm']}/r{row['run']}/stdout"))
            if len(captures) != 1:
                raise ValueError("expected exactly one raw capture per failed run")
            summary = json.loads(captures[0].read_bytes())
            final = summary.get("final", "").strip().splitlines()
            value, code = CASES[case]
            correct = bool(final and re.fullmatch(rf"\s*{code}\s+{re.escape(value)}\s*", final[-1]))
        row.update(correct_answer=int(correct), executions=event["executions"],
                   retrievals=event["retrievals"], receipt_hits=event["receipt_hits"])
    with output.open("w", encoding="utf-8", newline="") as target:
        writer = csv.DictWriter(target, columns + ["correct_answer", "executions", "retrievals", "receipt_hits"],
                                lineterminator="\n")
        writer.writeheader()
        writer.writerows(rows)
    return rows


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("report", type=Path)
    parser.add_argument("audit", type=Path)
    parser.add_argument("output", type=Path)
    args = parser.parse_args()
    count = grade(args.report, args.audit, args.output)
    print(f"{sum(r['correct_answer'] for r in count)}/{len(count)} correct final lines")
