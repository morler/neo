"""Run the authorized #171 matrix; persist only numeric/classified rows."""
import argparse
import csv
import json
import subprocess
from pathlib import Path

from fixture import CONSTRAINT, CONTINUATION, filter_progress, log, schedule, score


def rows(binary):
    for case, repeat, arm in schedule():
        raw = log(case)
        fixture = dict(Raw=raw, Filtered=filter_progress(raw), Arm=arm,
                       Constraint=CONSTRAINT, Continuation=CONTINUATION)
        run = subprocess.run([binary], input=json.dumps(fixture), text=True,
                             capture_output=True, timeout=85, check=False)
        if run.returncode:
            raise SystemExit("Trial process failed; no retry was made.")
        r = json.loads(run.stdout)
        status, evidence = score(case, r["Final"])
        yield dict(case=case, repeat=repeat, arm=arm, outcome=r["Outcome"],
                   correct=int(status), evidence=int(evidence),
                   main_requests=r["MainRequests"], summary_requests=r["SummaryRequests"],
                   transport_attempts=r["Attempts"], projected=r["Projected"],
                   missing_usage=r["Missing"], job_calls=r["JobCalls"], readbacks=r["Readbacks"],
                   main_input=r["MainUsage"]["input_tokens"], summary_input=r["SummaryUsage"]["input_tokens"],
                   main_output=r["MainUsage"]["output_tokens"], summary_output=r["SummaryUsage"]["output_tokens"],
                   cache_read="unconfirmed", cache_write="unconfirmed", elapsed_ms=r["ElapsedMS"])


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("binary", type=Path)
    p.add_argument("output", type=Path)
    args = p.parse_args()
    with args.output.open("x", encoding="utf-8", newline="") as stream:
        writer = None
        for row in rows(str(args.binary.resolve())):
            if writer is None:
                writer = csv.DictWriter(stream, fieldnames=list(row), lineterminator="\n")
                writer.writeheader()
            writer.writerow(row)
            stream.flush()


if __name__ == "__main__":
    main()
