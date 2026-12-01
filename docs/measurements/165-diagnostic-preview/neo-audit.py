#!/usr/bin/env python3
"""Delegate to Neo and retain only synthetic fixture audit counters."""

import json
import os
from pathlib import Path
import subprocess
import sys


if __name__ == "__main__":
    result = subprocess.run([os.environ["AUDIT_NEO"], *sys.argv[1:]], check=False)
    if sys.argv[1:2] == ["run"]:
        path = Path(".fixture-audit.jsonl")
        events = [json.loads(line) for line in path.read_text(encoding="utf-8").splitlines()] if path.exists() else []
        receipts = {event["run"] for event in events if event["event"] == "receipt"}
        row = dict(case=os.environ["FIXTURE_CASE"], view=os.environ["FIXTURE_VIEW"],
                   executions=sum(event["event"] == "execution" for event in events),
                   retrievals=sum(event["event"] == "retrieval" for event in events),
                   receipt_hits=sum(event["event"] == "retrieval" and event["run"] in receipts
                                    and event["stream"] == "stdout" and event["target_found"]
                                    for event in events))
        with open(os.environ["AUDIT_LOG"], "a", encoding="utf-8") as audit:
            audit.write(json.dumps(row) + "\n")
    raise SystemExit(result.returncode)
