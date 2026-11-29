# Benchmark: 142-fixture-benchmark

- Neo: neo version nightly-20261129-c8c3367
- Host: Linux/x86_64
- Per-run timeout: 2m
- Backend (provider / model / effort) observed in Neo's JSON:
  - evidence: commandcode / deepseek/deepseek-v4.1-flash / low
  - full: commandcode / deepseek/deepseek-v4.1-flash / low

## Environment and comparison notes

This replays the `narrow-read` negative control from [#132](../132-evidence-only-script-results/README.md). The workspace links to the same `limits.conf` and `neo.yaml`; both arm prompts are unchanged, and grading requires both `57` and `42` as before.

The comparison uses the same CommandCode endpoint, model, low effort, and code-mode settings. #132 used `nightly-20261127-da511a0-2-gcd84837` and an 8-minute timeout; the Neo revision, host, provider load, and cache state are not pinned to that run. No cache usage is inferred from zero counters. Compare medians and ranges, not exact counts or latency.

Historical #132 medians (ranges), five runs per arm:

| Arm | Requests | Prompt tokens | Tool-result bytes |
| --- | ---: | ---: | ---: |
| evidence | 3 (2–3) | 5,732 (5,349–7,372) | 5,073 (109–5,570) |
| full | 2 (2–3) | 4,115 (4,016–6,415) | 902 (827–1,030) |

## Results

Successful runs only: median (min–max). A dash means no successful run.
Prompt tokens sum input, cache creation, and cache read tokens.

| Arm | Success | requests | input_tokens | output_tokens | cache_read_tokens | cache_creation_tokens | elapsed_ms | tool_result_bytes | prompt_tokens |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| evidence | 5/5 | 2 (2–5) | 5160 (5099–11616) | 94 (69–873) | 0 (0–0) | 0 (0–0) | 6849 (4699–43201) | 5148 (5073–5214) | 5160 (5099–11616) |
| full | 5/5 | 4 (2–5) | 7945 (3843–11012) | 837 (492–1393) | 0 (0–0) | 0 (0–0) | 13970 (9408–23847) | 1395 (845–2100) | 7945 (3843–11012) |
