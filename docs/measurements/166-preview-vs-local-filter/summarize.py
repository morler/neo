#!/usr/bin/env python3
"""Summarize #166's recorded pairs, retaining guard failures in the medians."""

import argparse
import csv
from pathlib import Path
from statistics import median

from experiment import CASES, MAX_TOOL_BYTES, schedule


def evidence_ok(row):
    needs_receipt = row["arm"] == "preview" and row["case"] in {"lookup", "repeated"}
    return (row["success"] == 1 and row["executions"] == 1
            and row["tool_result_bytes"] is not None and row["tool_result_bytes"] <= MAX_TOOL_BYTES
            and (not needs_receipt or row["receipt_hits"] >= 1))


def summarize(path):
    with path.open(encoding="utf-8", newline="") as source:
        rows = [{key: value if key in {"case", "arm"} else int(value) if value else None
                 for key, value in row.items()} for row in csv.DictReader(source)]
    if not rows or len(rows) % (2 * len(CASES)):
        raise ValueError("expected a complete set of adjacent pairs")
    n = len(rows) // (2 * len(CASES))
    if [(r["pair"], r["case"], r["arm"]) for r in rows] != list(schedule(n)):
        raise ValueError("unexpected pair order")
    for r in rows:
        counters = [r[k] for k in ("input_tokens", "cache_read_tokens", "cache_creation_tokens")]
        r["prompt"] = sum(counters) if None not in counters else None

    def series(group, metric):
        return [r[metric] for r in group if r[metric] is not None]

    for case in CASES:
        raw, short = ([r for r in rows if (r["case"], r["arm"]) == (case, arm)]
                      for arm in ("filter", "preview"))
        print(case, "answer/evidence", [(sum(r["success"] for r in group), sum(map(evidence_ok, group)))
                                        for group in (raw, short)], f"out of {n} per arm")
        for metric in ("requests", "prompt", "output_tokens", "elapsed_ms", "executions", "retrievals", "receipt_hits"):
            a, b = series(raw, metric), series(short, metric)
            delta = [y[metric] - x[metric] for x, y in zip(raw, short) if None not in (x[metric], y[metric])]
            print(f"  {metric}: {median(a) if a else '-'} -> {median(b) if b else '-'}; paired deltas {delta}")
        for r in raw + short:
            if not evidence_ok(r):
                print(f"  guard failed: {r['arm']} pair {r['pair']}, tool bytes={r['tool_result_bytes']}, "
                      f"executions={r['executions']}, hits={r['receipt_hits']}, answer={r['success']}")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("csv", type=Path)
    summarize(parser.parse_args().csv)
