"""Synthetic inputs and exact scoring for #171; no network access."""

PROGRESS = "INFO status=200 核对完成\n"
DIAGNOSTIC = "ERROR invoice 账单-47: subtotal mismatch (want 47, got 87)\n"
CASES = {"middle-error": (900, 1, DIAGNOSTIC), "short": (1, 0, "")}
ARMS = ("raw", "local-filter", "boundary")
CONSTRAINT = "Report the exact outcome from retained evidence. Do not rerun the job."
CONTINUATION = (
    "Give exactly two lines: EXIT <code> and then the exact ERROR line, "
    "or NO DIAGNOSTIC if the job produced no diagnostic."
)


def log(case):
    count, status, diagnostic = CASES[case]
    tail = PROGRESS * count if diagnostic else ""
    return f"job: billing/对账\n{PROGRESS * count}{diagnostic}{tail}exit: {status}\n"


def filter_progress(output):
    if len(output.encode()) < 4096:
        return output
    lines = output.splitlines(keepends=True)
    kept = [line for line in lines if line != PROGRESS]
    dropped = len(lines) - len(kept)
    if not dropped:
        return output
    return "".join(kept) + f"[filtered {dropped} repeated success lines]\n"


def score(case, answer):
    _, status, diagnostic = CASES[case]
    lines = answer.strip().splitlines()
    return (
        bool(lines) and lines[0] == f"EXIT {status}",
        len(lines) == 2 and lines[1] == (diagnostic.rstrip("\n") or "NO DIAGNOSTIC"),
    )


def schedule():
    for case in CASES:
        for repeat in range(5):
            for offset in range(len(ARMS)):
                yield case, repeat + 1, ARMS[(repeat + offset) % len(ARMS)]
