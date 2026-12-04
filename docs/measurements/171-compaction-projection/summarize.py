"""Summarize #171 run classifications without access to model text."""
import csv
import sys
from collections import defaultdict
from statistics import median


def summarise(rows):
    groups = defaultdict(list)
    for row in rows:
        groups[row["case"], row["arm"]].append(row)
    print("| Case | Arm | Correct | Evidence | Complete | Requests | Input | Output | ms | Readbacks | Reruns |")
    print("|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|")
    for (case, arm), runs in groups.items():
        good = [r for r in runs if r["outcome"] == "ok" and int(r["missing_usage"]) == 0
                and int(r["summary_requests"]) == 1]
        metrics = (
            ("main_requests", "summary_requests"), ("main_input", "summary_input"),
            ("main_output", "summary_output"), ("elapsed_ms",), ("readbacks",),
        )
        values = [median(sum(int(r[k]) for k in keys) for r in good) if good else "—"
                  for keys in metrics]
        values.append(median(max(0, int(r["job_calls"]) - 1) for r in good) if good else "—")
        counts = [f"{sum(int(r[k]) for r in runs)}/{len(runs)}" for k in ("correct", "evidence")]
        print("| " + " | ".join(map(str, [case, arm, *counts, f"{len(good)}/{len(runs)}", *values])) + " |")


if __name__ == "__main__":
    with open(sys.argv[1], encoding="utf-8", newline="") as source:
        summarise(csv.DictReader(source))
