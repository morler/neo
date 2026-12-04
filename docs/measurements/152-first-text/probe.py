"""Measurement-only SSE probe. Never prints response bodies or credentials."""

import argparse
import csv
import http.client
import json
import os
import time

HOST = "api.commandcode.ai"
PATH = "/provider/v1/chat/completions"
MODEL = "deepseek/deepseek-v4.1-flash"
TASKS = {
    "short": "Give exactly the word OK and nothing else.",
    "review": (
        "Review this synthetic Go billing code in 3 short findings, including "
        "edge cases. Contract: discount one cent per unit at 10 units or more; "
        "shipping is 7 cents under 90 cents after discount, except empty orders. "
        "Code: func total(n int) int { p:=10*n; if n>10 {p-=n}; "
        "if p<=90 {p+=7}; return p }."
    ),
    "long": (
        "Write a 450-word implementation plan for a fictional public library "
        "book reservation queue. Cover ordering, duplicate requests, expiry, "
        "accessibility, migration, and tests. Use no external data or tools."
    ),
}


def rows():
    names = tuple(TASKS)
    for repeat in range(5):
        for offset in range(len(names)):
            yield names[(repeat + offset) % len(names)], repeat + 1


def frames(lines):
    data = []
    for raw in lines:
        line = raw.rstrip(b"\r\n")
        if not line:
            if data:
                yield b"\n".join(data)
                data = []
        elif line.startswith(b"data:"):
            data.append(line[5:].lstrip(b" "))
    if data:
        yield b"\n".join(data)


def measure(lines, start, clock=time.monotonic):
    first = None
    complete = False
    for frame in frames(lines):
        if frame == b"[DONE]":
            complete = True
            break
        event = json.loads(frame)
        if event.get("error"):
            return "provider_error", None, clock() - start
        for choice in event.get("choices", []):
            content = choice.get("delta", {}).get("content")
            if first is None and isinstance(content, str) and content.strip():
                first = clock() - start
    total = clock() - start
    if not complete:
        return "truncated", first, total
    if first is None:
        return "no_visible_text", None, total
    return "ok", first, total


def request(key, prompt):
    conn = http.client.HTTPSConnection(HOST, timeout=45)
    body = json.dumps({"model": MODEL, "stream": True, "reasoning_effort": "low",
                       "messages": [{"role": "user", "content": prompt}]})
    start = time.monotonic()
    try:
        conn.request("POST", PATH, body, {"Authorization": "Bearer " + key,
                     "Content-Type": "application/json", "Accept": "text/event-stream"})
        response = conn.getresponse()
        if response.status != 200:
            return f"http_{response.status}", None, time.monotonic() - start
        return measure(response, start)
    except (OSError, http.client.HTTPException, ValueError):
        return "transport_or_parse_error", None, time.monotonic() - start
    finally:
        conn.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("output")
    args = parser.parse_args()
    key = os.environ.get("COMMANDCODE_API_KEY")
    if os.environ.get("NEO_152_LIVE") != "1" or not key:
        parser.error("live runs require authorization, NEO_152_LIVE=1 and COMMANDCODE_API_KEY")
    with open(args.output, "x", encoding="utf-8", newline="") as stream:
        out = csv.writer(stream, lineterminator="\n")
        out.writerow(("task", "repeat", "outcome", "first_text_ms", "total_ms", "ratio"))
        for task, repeat in rows():
            outcome, first, total = request(key, TASKS[task])
            ratio = first / total if outcome == "ok" and total > 0 else None
            out.writerow((task, repeat, outcome, None if first is None else round(first * 1000),
                          round(total * 1000), None if ratio is None else f"{ratio:.6f}"))
            stream.flush()
            if outcome in ("http_401", "http_403", "http_404", "http_400", "http_429"):
                break


if __name__ == "__main__":
    main()
