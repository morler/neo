This replays the `narrow-read` negative control from [#132](../132-evidence-only-script-results/README.md). The workspace links to the same `limits.conf` and `neo.yaml`; both arm prompts are unchanged, and grading requires both `57` and `42` as before.

The comparison uses the same CommandCode endpoint, model, low effort, and code-mode settings. #132 used `nightly-20261127-da511a0-2-gcd84837` and an 8-minute timeout; the Neo revision, host, provider load, and cache state are not pinned to that run. No cache usage is inferred from zero counters. Compare medians and ranges, not exact counts or latency.

Historical #132 medians (ranges), five runs per arm:

| Arm | Requests | Prompt tokens | Tool-result bytes |
| --- | ---: | ---: | ---: |
| evidence | 3 (2–3) | 5,732 (5,349–7,372) | 5,073 (109–5,570) |
| full | 2 (2–3) | 4,115 (4,016–6,415) | 902 (827–1,030) |
