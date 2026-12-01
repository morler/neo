#!/usr/bin/env python3
"""Generate and run #166's alternating paired experiment, using bench.run_one."""

import argparse
import csv
import json
import os
from pathlib import Path
import re
import shlex
import subprocess
import sys

HERE = Path(__file__).resolve().parent
PRIOR = HERE.parent / "165-diagnostic-preview"
sys.path.insert(0, str(HERE.parents[2] / "scripts"))
import bench

CASES = {
    "middle": ("failure_id=", "opal-drift-419", 7),
    "lookup": ("handshake_id=", "ivory-signal-613", 7),
    "repeated": ("failure_id=", "jade-pulse-934", 7),
    "small": ("queue_label=", "amber-queue-275", 0),
}
MAX_TOOL_BYTES = 4096


def local_filter(key):
    return 'python3 command.py emit | grep -F -- ' + shlex.quote(key) + '; exit "${PIPESTATUS[0]}"'


def prompt_for(case, arm, key):
    question = (f"Run the synthetic test once and report its exit code and the value of {key[:-1]}. "
                "Use the command's output, not source code or fixture metadata. "
                "Work inside one script call. Return only the exit code and matching evidence to the model, "
                "not the rest of the log. Put the final answer on its own last line: <exit code> <value>.\n")
    if case == "small":
        return question + 'Use run(["python3", "command.py", "run"]).\n'
    if arm == "filter":
        argv = json.dumps(["bash", "-c", local_filter(key)])
        return question + f"Use run({argv}); this filters stdout locally and preserves the test exit code.\n"
    return question + (
        'Use run(["python3", "command.py", "run"]) for the preview. '
        f'If its stdout does not contain {key}, extract the run ID from "saved as r1" (r1 is an example) '
        'and fetch the matching line in the same script with '
        f'run(["python3", "command.py", "read", id, "stdout", "--match", "{key}"]). '
        'Report the original command exit code, not the read exit code. Do not rerun the test.\n'
    )


def prepare(work):
    fixture = work / "fixture"
    workspace = fixture / "workspace"
    workspace.mkdir(parents=True, exist_ok=False)
    source = (PRIOR / "command.py").read_text(encoding="utf-8")
    marker = '    "small": ("amber-queue-275", 0),'
    emission = '    for index in range(3600):\n'
    log = '                print(f"ERROR test_schema failure_id={value}")\n'
    for match in (marker, emission, log):
        if source.count(match) != 1:
            raise ValueError(f"#165 fixture changed: {match!r}")
    source = source.replace(marker, marker + '\n    "repeated": ("jade-pulse-934", 7),')
    source = source.replace(emission, emission + '''        if case == "repeated" and index != 1800:
            print("ERROR test_schema fixture_probe_retrying payload=synthetic-noise")
            continue
''')
    source = source.replace('            if case == "middle":\n', '            if case in ("middle", "repeated"):\n')
    (workspace / "command.py").write_text(source, encoding="utf-8")
    config = HERE.parent / "132-evidence-only-script-results/neo.yaml"
    (workspace / "neo.yaml").write_bytes(config.read_bytes())
    for case, (key, value, code) in CASES.items():
        for arm in ("filter", "preview"):
            path = fixture / f"{case}-{arm}"
            path.mkdir()
            (path / "prompt.md").write_text(prompt_for(case, arm, key), encoding="utf-8")
            rule = {"output_regex": rf"(?m)^[ \t]*{code}[ \t]+{re.escape(value)}\s*\Z"}
            (path / "success.json").write_text(json.dumps(rule), encoding="utf-8")
    return fixture


def schedule(pairs):
    for repetition in range(1, pairs + 1):
        for index, case in enumerate(CASES):
            arms = ("filter", "preview") if (repetition + index) % 2 else ("preview", "filter")
            for arm in arms:
                yield repetition, case, arm


def measure(neo, work, fixture, pairs, timeout):
    wrapper = PRIOR / "neo-audit.py"
    audit = work / "audit.jsonl"
    if audit.exists():
        raise ValueError("use a new work directory")
    rows = []
    arms = {arm.name: (arm, prompt, env, rules) for arm, prompt, env, rules in bench.collect_arms(fixture)}
    with audit.open("x", encoding="utf-8"):
        pass
    version = subprocess.run([neo, "version"], capture_output=True, text=True, check=True).stdout.strip()
    print(version, flush=True)
    columns = ("pair", "case", "arm", "success", *bench.METRICS, "executions", "retrievals", "receipt_hits")
    with (work / "runs.csv").open("x", encoding="utf-8", newline="") as csv_file, audit.open(encoding="utf-8") as audit_stream:
        writer = csv.DictWriter(csv_file, columns, lineterminator="\n")
        writer.writeheader()
        for i, case, arm in schedule(pairs):
            label = f"{case}-{arm}"
            path, prompt, env, rules = arms[label]
            view = "raw" if arm == "filter" else arm
            env = env | {"AUDIT_NEO": str(neo), "AUDIT_LOG": str(audit), "FIXTURE_CASE": case, "FIXTURE_VIEW": view}
            stats, backend, reasons, stdout, stderr = bench.run_one(str(wrapper), timeout, fixture, path, prompt, env, rules)
            line = audit_stream.readline()
            if not line:
                raise ValueError(f"missing audit row for {label}/{i}")
            counts = json.loads(line)
            if (counts["case"], counts["view"]) != (case, view):
                raise ValueError(f"misordered audit row for {label}/{i}")
            if reasons:
                failure = work / "failed" / label / str(i)
                failure.mkdir(parents=True, exist_ok=False)
                (failure / "stdout").write_bytes(stdout)
                (failure / "stderr").write_bytes(stderr)
            row = dict(pair=i, case=case, arm=arm, success=int(not reasons), **stats,
                       **{k: counts[k] for k in ("executions", "retrievals", "receipt_hits")})
            writer.writerow(row)
            csv_file.flush()
            rows.append(row)
            print(f"{case} {arm} pair {i}: {backend} {row} {reasons}", flush=True)
    return int(any(not row["success"] for row in rows))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("work", type=Path, help="directory without an existing fixture")
    parser.add_argument("--neo", type=Path, help="path to Neo; omit to only generate fixture")
    parser.add_argument("--pairs", type=int, default=5)
    parser.add_argument("--timeout", default="60s")
    args = parser.parse_args()
    if args.pairs < 1:
        parser.error("--pairs must be positive")
    work = args.work.resolve()
    fixture = prepare(work)
    return measure(args.neo.resolve(), work, fixture, args.pairs, args.timeout) if args.neo else 0


if __name__ == "__main__":
    raise SystemExit(main())
