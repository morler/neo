#!/usr/bin/env python3
"""Generate #165's same-prompt command output benchmark pairs."""

import argparse
import json
from pathlib import Path
import re
import shutil

from command import CASES

QUESTIONS = {
    "middle": "What are the exit code and the failure_id on the ERROR line?",
    "lookup": "What are the exit code and the handshake_id on the INFO line?",
    "small": "What are the exit code and the queue_label on the PASS line?",
}


def write(file, text):
    file.parent.mkdir(parents=True, exist_ok=True)
    file.write_text(text, encoding="utf-8")


def generate(root):
    root.mkdir(parents=True, exist_ok=False)
    here = Path(__file__).resolve().parent
    workspace = root / "workspace"
    workspace.mkdir()
    shutil.copyfile(here / "command.py", workspace / "command.py")
    # Reuse the fixed comparison backend, not the caller's home configuration.
    shutil.copyfile(here.parent / "132-evidence-only-script-results" / "neo.yaml", workspace / "neo.yaml")
    for case, (value, code) in CASES.items():
        question = QUESTIONS[case]
        prompt = f"""Run python3 command.py run first. {question}
Base the answer on the command's output, not its source code or fixture metadata. If the result supplies a same-run reference, prefer that to rerunning. If the ordinary output was truncated and supplied no reference, you may rerun python3 command.py run --match KEY with the needed literal field name as KEY.
Return only: <exit code> <value>
"""
        rule = json.dumps({"output_regex": rf"\A\s*{code}\s+{re.escape(value)}\s*\Z"}) + "\n"
        for view in ("raw", "preview"):
            arm = root / f"{case}-{view}"
            write(arm / "prompt.md", prompt)
            write(arm / "success.json", rule)
            write(arm / "env", f"FIXTURE_CASE={case}\nFIXTURE_VIEW={view}\n")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("fixture", type=Path)
    generate(parser.parse_args().fixture)
