# #164 · Explicit read-only file prefetch

Does attaching evidence to the initial user message save a model request compared with Neo's default code mode? This is a measurement-only prototype. It uses a fixture generator and the existing [benchmark runner](../README.md); it does not change Neo, install Fewer, or make file mentions a product feature.

## Design

| Case | User asks for | Prefetch arm |
| --- | --- | --- |
| Small | A value in a named three-line range | Attaches exactly that range, with its path and line numbers. |
| Over budget | A value in the middle of a named 200-line log | Adds nothing. The answer remains in the workspace for the existing tools to find. |
| No reference | An arithmetic result | Adds nothing. |

Both arms see the same question, synthetic workspace and exact-answer rule. The last two pairs have byte-identical prompts by design: they measure the fallback and no-op paths, not a model's ability to use a partial preview. The generator uses fixture-authored references rather than parsing a natural-language request. It limits the preview to 1 KiB and 12 lines, never walks directories, and does not attach out-of-workspace files or files it cannot read as bounded UTF-8 text. The runner sends one initial user message; any attached evidence stays part of that message on later calls. This isolates the model-side effect, not the latency or usability of a real attachment UI. Per-run latency excludes fixture generation.

The decision rule from [#164](../../../.issues/0164-benchmark-explicit-read-only-file-prefet.md): no lower success count in any pair; at least one fewer median request and lower median prompt tokens for the small case; no increase in median requests or prompt tokens for either negative control. Prompt tokens count input, cache creation, and cache read. Report latency separately. The samples are small, and a median change between identical prompts can come from model variance, cache state, or arm order.

## Reproduce

From the repository root, with `COMMANDCODE_API_KEY` set, run the following. This makes 30 potentially billable runs. Do not put credentials in the fixture. The generator refuses to overwrite an existing fixture.

~~~sh
scratch=$(mktemp -d)
go build -trimpath -o "$scratch/neo" ./cmd/neo
python3 docs/measurements/164-explicit-file-prefetch/make_fixture.py "$scratch/fixture"
BENCH_NEO="$scratch/neo" BENCH_RUNS=5 BENCH_TIMEOUT=60s \
  python3 scripts/bench.py "$scratch/fixture" --output "$scratch/report"
~~~

Use the report's per-run CSV and summary together. Inspect failed captures locally before sharing anything from their raw directories.

## Recorded result · 2026-12-01

- Neo: `dab6daf` (`neo version dev`; build marked dirty due to issue state and local files; no production source changed), Go 1.27.4, Linux x86_64.
- Backend: CommandCode / `deepseek/deepseek-v4.1-flash` / low effort, default code mode, five runs per arm, 60 s per-run timeout. Each run had a fresh workspace and process. Provider caches were neither flushed nor assigned to arms, and the runner groups runs by arm.
- All 30 runs passed exact-answer grading. The [per-run CSV](runs.csv) contains the raw reported counters; Neo emitted zero cache reads and writes in every run. The split between cached and uncached input is not independently verified. The input column is the observed prompt-token total under Neo's accounting, not an estimate of uncached billing. Dollar cost is unavailable: the run has no verified rates or billing breakdown.

| Case | Correct | Requests | Reported prompt tokens | Output tokens | End-to-end ms |
| --- | ---: | ---: | ---: | ---: | ---: |
| small | 5/5 → 5/5 | 2 → 2 | 3,755 → 3,844 | 76 → 125 | 5,418 → 3,883 |
| over-budget | 5/5 → 5/5 | 3 → 2 | 5,784 → 3,759 | 167 → 91 | 6,147 → 5,077 |
| no-reference | 5/5 → 5/5 | 2 → 2 | 3,679 → 3,679 | 44 → 44 | 5,382 → 6,483 |

Each cell compares control → prefetch; numeric cells show the median. In the small case, `2/5` prefetch runs answered in one request versus `0/5` control runs, but this was not enough to move the median. Reported prompt tokens increased by 89 (+2.4%). Median latency improved on this case, but the distributions overlap (4,171–6,013 ms vs. 2,972–9,470 ms). The no-reference case had a slower median despite identical input. The apparent improvement in the over-budget case cannot be attributed to prefetch: those prompts were byte-identical too.

**Decision: do not introduce prefetch on this evidence.** The target case missed both request and prompt-token gates. This sample measures one backend and one narrow question shape; it does not show that prefetch cannot work elsewhere.
