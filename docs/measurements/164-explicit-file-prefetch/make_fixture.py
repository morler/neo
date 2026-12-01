#!/usr/bin/env python3
"""Generate #164's paired, synthetic benchmark fixture. No Neo changes."""

import argparse
import json
from pathlib import Path
import re

MAX_BYTES = 1024
MAX_LINES = 12
MAX_SCAN_BYTES = 64 * 1024

CONFIG = """provider: commandcode
model: deepseek/deepseek-v4.1-flash
reasoning_effort: low
providers:
  commandcode:
    endpoint: https://api.commandcode.ai/provider/v1
    api_key_env: COMMANDCODE_API_KEY
    default_model: deepseek/deepseek-v4.1-flash
features:
  script: true
  codemode: codemode
"""

SMALL = Path("config/dispatch.conf")
LARGE = Path("logs/startup.log")
# A ref is (workspace-relative path, optional inclusive 1-based line range).
CASES = (
    ("small", "Read config/dispatch.conf lines 3–5. What is the value of dispatch_label?",
     (SMALL, (3, 5)), "lumen-fox-821"),
    ("over-budget", "In logs/startup.log, what is the value of handshake_id on the READY line?",
     (LARGE, None), "reed-cobalt-583"),
    ("no-reference", "What is 19 times 23?", None, "437"),
)


def preview(workspace, ref):
    if ref is None:
        return ""
    relative, span = ref
    try:
        root = workspace.resolve(strict=True)
        file = (root / relative).resolve(strict=True)
        if relative.is_absolute() or not file.is_relative_to(root) or not file.is_file():
            return ""
        with file.open("rb") as source:
            limit = MAX_BYTES if span is None else MAX_SCAN_BYTES
            data = source.read(limit + 1)
        if len(data) > limit or b"\x00" in data:
            return ""
        lines = data.decode("utf-8").splitlines()
    except (OSError, UnicodeError, RuntimeError):
        return ""
    first, last = span or (1, len(lines))
    if not (1 <= first <= last <= len(lines) and last - first + 1 <= MAX_LINES):
        return ""
    numbered = "\n".join(f"{i}: {lines[i - 1]}" for i in range(first, last + 1))
    head = f"Attached evidence from {relative.as_posix()}, lines {first}–{last} of {len(lines)}:"
    result = f"{head}\n~~~text\n{numbered}\n~~~\n"
    return result if len(result.encode("utf-8")) <= MAX_BYTES else ""


def write(path, text):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(text, encoding="utf-8")


def generate(fixture):
    fixture.mkdir(parents=True, exist_ok=False)
    workspace = fixture / "workspace"
    write(workspace / "neo.yaml", CONFIG)
    write(workspace / SMALL, "# Main dispatch\nenabled=true\nqueue_limit=53\ndispatch_label=lumen-fox-821\nretries=8\nregion=west\n")
    noise = [f"DEBUG component=bootstrap stage={i:03d} status=waiting\n" for i in range(1, 201)]
    noise[131] = "INFO component=bootstrap status=READY handshake_id=reed-cobalt-583\n"
    write(workspace / LARGE, "".join(noise))
    write(fixture / "notes.md", """#164 paired comparison: same synthetic workspace, model, effort, and grading in both arms. Only small-prefetch adds an excerpt. Over-budget and no-reference both leave the prompt byte-identical to their control. Fresh Neo process and workspace per run; no attempt to flush provider-side caches. The runner groups trials by arm, so timings and cache usage may be influenced by run order. Here Neo emits zero for omitted cache counters; unless the provider's cache usage is independently confirmed, treat those zeros as unreported, not proof of no cache activity.
""")
    for case, question, ref, answer in CASES:
        prompt = f"{question}\nReturn only the requested value, with no explanation.\n"
        evidence = preview(workspace, ref)
        suffix = "\n" + evidence if evidence else ""
        for arm, text in (("control", prompt), ("prefetch", prompt + suffix)):
            directory = fixture / f"{case}-{arm}"
            write(directory / "prompt.md", text)
            rule = {"output_regex": rf"\A\s*{re.escape(answer)}\s*\Z"}
            write(directory / "success.json", json.dumps(rule) + "\n")
        print(f"{case}: {'evidence attached' if evidence else 'unchanged prompt'}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("fixture", type=Path, help="directory to create")
    args = parser.parse_args()
    generate(args.fixture)


if __name__ == "__main__":
    main()
