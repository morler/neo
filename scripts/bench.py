#!/usr/bin/env python3
"""Run a trusted fixture against Neo and report per-run measurements."""

import argparse
import csv
import json
import os
from pathlib import Path
import platform
import re
import shutil
from statistics import median
import subprocess
import tempfile


METRICS = (
    "requests", "input_tokens", "output_tokens", "cache_read_tokens",
    "cache_creation_tokens", "elapsed_ms", "tool_result_bytes",
)
TOKEN_FIELDS = METRICS[1:5]
MEASUREMENTS = Path(__file__).resolve().parents[1] / "docs/measurements"


def read_env(path):
    env = {}
    if path.exists():
        for i, line in enumerate(path.read_text(encoding="utf-8").splitlines(), 1):
            if not line.strip() or line.lstrip().startswith("#"):
                continue
            name, _, value = line.partition("=")
            if "=" not in line or not re.fullmatch(r"[A-Za-z_][A-Za-z0-9_]*", name):
                raise ValueError(f"{path}:{i}: expected NAME=value")
            env[name] = value
    return env


def read_rules(path):
    rules = json.loads(path.read_text(encoding="utf-8")) if path.exists() else {}
    if not isinstance(rules, dict) or rules.keys() - {"exit_code", "output_regex"}:
        raise ValueError(f"{path}: expected exit_code and/or output_regex")
    code = rules.get("exit_code", 0)
    pattern = rules.get("output_regex")
    if type(code) is not int or not 0 <= code <= 255:
        raise ValueError(f"{path}: exit_code must be an integer from 0 to 255")
    if "output_regex" in rules and not isinstance(pattern, str):
        raise ValueError(f"{path}: output_regex must be a string")
    try:
        return code, re.compile(pattern) if pattern is not None else None
    except re.error as err:
        raise ValueError(f"{path}: invalid output_regex: {err}") from err


def collect_arms(fixture):
    arms = []
    for arm in sorted(fixture.iterdir()):
        if not arm.is_dir() or arm.name in {"workspace", "results"} or arm.name.startswith("."):
            continue
        if not re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9_-]*", arm.name):
            raise ValueError(f"{arm}: invalid arm name")
        prompt = (arm / "prompt.md").read_bytes()
        if not prompt.decode("utf-8").strip():
            raise ValueError(f"{arm}/prompt.md: empty prompt")
        arms.append((arm, prompt, read_env(arm / "env"), read_rules(arm / "success.json")))
    if not arms:
        raise ValueError(f"{fixture}: no arms")
    return arms


def usage_number(value):
    if type(value) is not int or value < 0:
        raise ValueError("expected a non-negative integer")
    return value


def read_stats(stdout):
    summary = json.loads(stdout)
    stats = {key: usage_number(summary[key]) for key in ("requests", "elapsed_ms")}
    # Zero-valued usage fields can be omitted by Neo's JSON encoder.
    usage = summary["usage"]
    stats.update({key: usage_number(usage.get(key, 0)) for key in TOKEN_FIELDS})
    final = summary.get("final", "")
    backend = tuple(summary.get(key, "") for key in ("provider", "model", "effort"))
    if not all(isinstance(value, str) for value in (*backend, final)):
        raise ValueError("expected string metadata and final answer")
    return stats, backend, final


def tool_result_bytes(log):
    # Same as #132: sum top-level result events, not script sub-calls or
    # the final answer. Neo counts bytes after log redaction.
    with log.open(encoding="utf-8") as events:
        total = 0
        for line in events:
            event = json.loads(line)
            if event["msg"] == "tool result":
                total += usage_number(event["output"]["bytes"])
        return total


def run_one(neo, timeout, fixture, arm, prompt, overrides, rules):
    with tempfile.TemporaryDirectory(prefix="neo-bench-") as tmp:
        work = Path(tmp) / "work"
        workspace = fixture / "workspace"
        if workspace.is_dir():
            shutil.copytree(workspace, work)
        else:
            work.mkdir()
        config = arm / "neo.yaml"
        if config.is_file():
            shutil.copyfile(config, work / "neo.yaml")
        log = work.parent / "neo.jsonl"
        env = os.environ | overrides | {"NEO_LOG": str(log), "NEO_LOG_VERBOSE": ""}
        cmd = [neo, "run", "--json", "--timeout", timeout]
        stats, backend, reasons = {}, (), []
        final = ""
        try:
            process = subprocess.run(cmd, cwd=work, env=env, input=prompt, capture_output=True)
            stdout, stderr = process.stdout, process.stderr
            code, pattern = rules
            if process.returncode != code:
                reasons.append(f"exit {process.returncode}, expected {code}")
        except OSError as err:
            stdout, stderr = b"", str(err).encode("utf-8", errors="replace")
            pattern = None
            reasons.append("could not start Neo")
        try:
            stats, backend, final = read_stats(stdout)
        except (AttributeError, KeyError, TypeError, ValueError):
            reasons.append("invalid or missing Neo JSON summary")
        if pattern is not None and not pattern.search(final):
            reasons.append("final answer did not match output_regex")
        try:
            stats["tool_result_bytes"] = tool_result_bytes(log)
        except (OSError, KeyError, TypeError, ValueError):
            reasons.append("invalid or missing Neo tool log")
        return stats, backend, reasons, stdout, stderr


def one_line(text):
    # Keep report metadata on one line.
    return " ".join(str(text).splitlines()).replace("\\", "\\\\").replace("|", "\\|")


def render_summary(fixture, neo_version, timeout, rows, backends, failures):
    lines = [
        f"# Benchmark: {one_line(fixture.parent.name if fixture.name == 'fixture' else fixture.name)}",
        "", f"- Neo: {one_line(neo_version)}",
        f"- Host: {platform.system()}/{platform.machine()}", f"- Per-run timeout: {one_line(timeout)}",
        "- Backend (provider / model / effort) observed in Neo's JSON:",
    ]
    for arm, names in backends.items():
        labels = [" / ".join(value or "(unset)" for value in name) for name in sorted(names)]
        lines.append(f"  - {arm}: {one_line('; '.join(labels) or '(not reported)')}")
    notes = fixture / "notes.md"
    if notes.is_file():
        lines.extend(["", "## Environment and comparison notes", "", notes.read_text(encoding="utf-8").strip()])
    lines.extend([
        "", "## Results", "", "Successful runs only: median (min–max). A dash means no successful run.",
        "Prompt tokens sum input, cache creation, and cache read tokens.", "",
        "| Arm | Success | " + " | ".join((*METRICS, "prompt_tokens")) + " |",
        "| --- | --- |" + " --- |" * (len(METRICS) + 1),
    ])
    for arm in backends:
        group = [row for row in rows if row["arm"] == arm]
        passed = [row for row in group if row["success"]]
        columns = [str(arm), f"{len(passed)}/{len(group)}"]
        series = [[row[key] for row in passed] for key in METRICS]
        series.append([sum(row[key] for key in TOKEN_FIELDS if key != "output_tokens") for row in passed])
        columns.extend(f"{str(median(v)).removesuffix('.0')} ({min(v)}–{max(v)})" if v else "—" for v in series)
        lines.append("| " + " | ".join(columns) + " |")
    if failures:
        lines.extend(["", "## Failed runs", ""])
        for label, reasons, raw in failures:
            lines.append(f"- {label}: {'; '.join(reasons)} ([stdout]({raw}/stdout), [stderr]({raw}/stderr))")
    return "\n".join(lines) + "\n"


def bench(args):
    fixture = args.fixture.resolve()
    slug = fixture.parent.name if fixture.name == "fixture" else fixture.name
    if args.output is None and not re.fullmatch(r"[0-9]+-[a-z0-9][a-z0-9-]*", slug):
        raise ValueError("name the fixture or its parent <id>-<slug>")
    output = (args.output or MEASUREMENTS / slug).resolve()
    runs = int(os.getenv("BENCH_RUNS", "5"))
    if runs < 1:
        raise ValueError("BENCH_RUNS must be a positive integer")
    timeout = os.getenv("BENCH_TIMEOUT", "10m")
    binary = os.getenv("BENCH_NEO", str(MEASUREMENTS.parents[1] / "neo"))
    neo = shutil.which(binary)
    if neo is None:
        raise ValueError(f"cannot execute {binary}; run just build or set BENCH_NEO")
    neo = str(Path(neo).resolve())
    arms = collect_arms(fixture)
    version = subprocess.run([neo, "version"], capture_output=True)
    neo_version = version.stdout.decode("utf-8", errors="replace").strip() or "(not reported)"
    results = output / "results"
    results.mkdir(parents=True, exist_ok=True)
    rows, failures, raw_dir = [], [], None
    backends = {arm.name: set() for arm, *_ in arms}
    for arm, prompt, env, rules in arms:
        for i in range(1, runs + 1):
            label = f"{arm.name}/r{i}"
            print(f"== {label}", flush=True)
            stats, backend, reasons, stdout, stderr = run_one(neo, timeout, fixture, arm, prompt, env, rules)
            row = dict(arm=arm.name, run=i, success=int(not reasons), **stats)
            rows.append(row)
            if backend and any(backend):
                backends[arm.name].add(backend)
            if reasons:
                if raw_dir is None:
                    raw_dir = Path(tempfile.mkdtemp(prefix="raw-", dir=results))
                raw = raw_dir / label
                raw.mkdir(parents=True)
                (raw / "stdout").write_bytes(stdout)
                (raw / "stderr").write_bytes(stderr)
                failures.append((label, reasons, raw.relative_to(output).as_posix()))
    with (results / "runs.csv").open("w", encoding="utf-8", newline="") as csv_file:
        writer = csv.DictWriter(csv_file, ("arm", "run", "success", *METRICS), lineterminator="\n")
        writer.writeheader()
        writer.writerows(rows)
    (output / "summary.md").write_text(
        render_summary(fixture, neo_version, timeout, rows, backends, failures), encoding="utf-8",
    )
    print(f"{len(rows) - len(failures)}/{len(rows)} successful; see {output / 'summary.md'}")
    return int(bool(failures))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("fixture", type=Path, help="directory containing benchmark arms")
    parser.add_argument("--output", type=Path, help="override the default measurement output directory")
    args = parser.parse_args()
    try:
        return bench(args)
    except (OSError, ValueError) as err:
        parser.exit(2, f"bench: {err}\n")


if __name__ == "__main__":
    raise SystemExit(main())
