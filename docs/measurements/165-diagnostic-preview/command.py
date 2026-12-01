"""Trusted synthetic command and opt-in preview wrapper for #165 only."""

import argparse
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile

LIMIT = 512 * 1024
SHORT = 4096
MAX_LINES = 12
ROW_BYTES = 240
STORE = Path(".fixture-runs")
AUDIT = Path(".fixture-audit.jsonl")
CASES = {
    "middle": ("opal-drift-419", 7),
    "lookup": ("ivory-signal-613", 7),
    "small": ("amber-queue-275", 0),
}


def audit(event, **fields):
    with AUDIT.open("a", encoding="utf-8") as log:
        log.write(json.dumps(dict(event=event, **fields)) + "\n")


def emit():
    case = os.environ["FIXTURE_CASE"]
    value, code = CASES[case]
    audit("execution")
    if case == "small":
        print(f"PASS test_queue queue_label={value}")
        print("warning: timings are synthetic", file=sys.stderr)
        return code
    for index in range(3600):
        if index == 1800:
            if case == "middle":
                print(f"ERROR test_schema failure_id={value}")
            else:
                print(f"INFO test_schema handshake_id={value}")
        else:
            print(f"DEBUG test_schema step={index:04d} phase=warmup payload=synthetic-noise")
    print("FAIL test_schema (see stdout for run details)", file=sys.stderr)
    return code


def view_lines(lines, match=None, span=None, maximum=MAX_LINES):
    first, last = span or (1, len(lines))
    selected = ((i, line) for i, line in enumerate(lines, 1)
                if first <= i <= last and (match is None or match in line))
    count = 0
    target_found = False
    target = CASES[os.environ["FIXTURE_CASE"]][0]
    for i, line in selected:
        if count == maximum:
            print("[more matches omitted; narrow the selection]")
            break
        display = line[:ROW_BYTES]
        print(f"{i}: {display}" + (" [line clipped]" if len(line) > len(display) else ""))
        count += 1
        target_found |= target in display
    return target_found


def snapshot(stdout, stderr, code):
    STORE.mkdir(mode=0o700, exist_ok=True)
    # Sequential, within a fresh fixture workspace. Never overwrite a receipt.
    run_id = f"r{1 + sum(1 for _ in STORE.glob('r*.json'))}"
    fd, name = tempfile.mkstemp(dir=STORE)
    try:
        with os.fdopen(fd, "w", encoding="utf-8") as out:
            json.dump(dict(stdout=stdout, stderr=stderr, code=code), out)
        os.link(name, STORE / f"{run_id}.json")
    finally:
        os.unlink(name)
    return run_id


def command(mode, match):
    # Only the fixed synthetic emitter is executable here. Its maximum output
    # is below LIMIT; use temporary files so the preview can read a bounded copy.
    with tempfile.TemporaryFile() as out, tempfile.TemporaryFile() as err:
        child = subprocess.run([sys.executable, __file__, "emit"], stdout=out, stderr=err, check=False)
        code = child.returncode
        def passthrough():
            for stream, destination in ((out, sys.stdout.buffer), (err, sys.stderr.buffer)):
                stream.seek(0)
                shutil.copyfileobj(stream, destination)
            return code

        if mode == "raw" and match is None:
            return passthrough()
        out.seek(0)
        err.seek(0)
        out_data, err_data = out.read(LIMIT + 1), err.read(LIMIT + 1)
        size = len(out_data) + len(err_data)
        if size > LIMIT or (mode == "preview" and size <= SHORT):
            return passthrough()
        try:
            stdout, stderr = out_data.decode("utf-8"), err_data.decode("utf-8")
            if match is not None:
                view_lines(stdout.splitlines(), match)
                return code
            ref = snapshot(stdout, stderr, code)
        except (OSError, UnicodeError):
            return passthrough()
        audit("receipt", run=ref)
        print(f"[diagnostic preview: exit {code}; original stdout/stderr saved as {ref}]")
        for name, text, destination in (("stdout", stdout, sys.stdout), ("stderr", stderr, sys.stderr)):
            lines = text.splitlines()
            kept = [(i, line) for i, line in enumerate(lines, 1) if re.match(r"^(ERROR|FAIL|WARN)\b", line)][:6]
            print(f"[{name}: showing {len(kept)} of {len(lines)} lines]", file=destination)
            for i, line in kept:
                print(f"{i}: {line[:ROW_BYTES]}" + (" [line clipped]" if len(line) > ROW_BYTES else ""), file=destination)
        print(f"Read the same run without rerunning: python3 command.py read {ref} stdout --match TEXT (or --lines FIRST:LAST; stderr also accepted).")
        return code


def retrieve(args):
    if not re.fullmatch(r"r[1-9][0-9]*", args.run):
        raise ValueError("invalid run reference")
    span = None
    if args.lines:
        first, last = (int(n) for n in args.lines.split(":"))
        if not 1 <= first <= last:
            raise ValueError("invalid line range")
        span = first, last
    saved = json.loads((STORE / f"{args.run}.json").read_text(encoding="utf-8"))
    found = view_lines(saved[args.stream].splitlines(), args.match, span)
    audit("retrieval", run=args.run, stream=args.stream, target_found=found)
    return 0


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="action", required=True)
    sub.add_parser("emit")
    start = sub.add_parser("run")
    start.add_argument("--match")
    read = sub.add_parser("read")
    read.add_argument("run")
    read.add_argument("stream", choices=("stdout", "stderr"))
    selection = read.add_mutually_exclusive_group(required=True)
    selection.add_argument("--match")
    selection.add_argument("--lines")
    args = parser.parse_args()
    try:
        if args.action == "emit":
            return emit()
        if args.action == "read":
            return retrieve(args)
        return command(os.environ.get("FIXTURE_VIEW", "raw"), args.match)
    except (ValueError, OSError) as error:
        parser.error(str(error))


if __name__ == "__main__":
    raise SystemExit(main())
