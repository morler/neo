# #142 · Fixture-driven benchmark runner

This fixture replays the `narrow-read` negative control from
[#132](../132-evidence-only-script-results/README.md) through the reusable
[fixture runner](../README.md). The workspace links to the original files; the
two prompts and the grading facts are the same as in #132.

```sh
just build
BENCH_TIMEOUT=2m just bench docs/measurements/142-fixture-benchmark/fixture
```

See [summary.md](summary.md) and [results/runs.csv](results/runs.csv) for the
recorded sample. All ten runs passed. In both arms, median requests, prompt
tokens, and tool-result bytes stayed in the same order of magnitude as #132.
The evidence arm still returned more tool bytes than the full arm (5,148 vs.
1,395), but the request-count ordering reversed (2 vs. 4, formerly 3 vs. 2).
Treat the replay as a check of the measurement workflow, not evidence for a
change to Neo’s prompt or tools.
