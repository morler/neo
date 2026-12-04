# #171: Stop after the compaction projection experiment

**Decision: do not productize or enable by default.** In the long middle-error
case, the boundary arm used 30,874 median reported input tokens versus 45,611
for raw history (32.3% less), but the existing source-filter baseline used only
1,716. The boundary arm used about 18 times the baseline input and had a higher
median request count (5 vs. 4). That fails the predeclared requirement for at
least 10% lower full-task input against the stronger baseline without more
requests. No product issue is warranted.

## Results

[Per-run CSV](runs.csv) records 30 runs and 120 observed transport attempts.
The first invocation stopped on a local collector field-name error before
emitting a row; its count is unknown, bounded by eight, and excluded below.
Use the counts over all five assigned runs; request and usage medians include
only complete runs with one summary and reported usage. Ten trials stopped
before compaction because the model made extra first-turn tool calls. They are
not dropped from the correctness/evidence denominators. There were 19 receipt
reads and one attempted rerun across all recorded trials, including failures;
the tool refused the rerun. These small samples do not establish equivalence.

| Case | Arm | Correct | Evidence | Complete | Requests | Input | Output | ms | Readbacks | Reruns |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| middle-error | raw | 3/5 | 3/5 | 3/5 | 5 | 45611 | 1316 | 19655 | 1 | 0 |
| middle-error | local-filter | 3/5 | 3/5 | 3/5 | 4 | 1716 | 1279 | 17808 | 0 | 0 |
| middle-error | boundary | 4/5 | 4/5 | 4/5 | 5.0 | 30874.0 | 957.0 | 18631.5 | 1.0 | 0.0 |
| short | raw | 2/5 | 2/5 | 2/5 | 4.0 | 1564.5 | 1015.0 | 20937.0 | 0.0 | 0.0 |
| short | local-filter | 4/5 | 4/5 | 4/5 | 4.0 | 1493.5 | 1093.5 | 15173.0 | 0.0 | 0.0 |
| short | boundary | 4/5 | 4/5 | 4/5 | 4.5 | 1668.5 | 927.0 | 15113.5 | 0.5 | 0.0 |

The long boundary arm projected four summaries; all four retained enough
information for the exact answer, though some runs read the original receipt
again. The short fixture bytes were identical before model requests; variations
in readbacks and request counts are real trial differences, not evidence that
short inputs were projected. Cache read/write remain unconfirmed and no price
comparison is possible. CommandCode reports prompt input totals through Neo's
Chat Completions adapter; the CSV separates main and summary totals but does
not infer cache partitions or billable cost.

## Reproduce

See the [fixed protocol](protocol.md). The experiment uses production agent,
compaction and provider adapter with an experiment-only wrapper. Source filtering
models the existing script behavior using the same synthetic tool envelope in
all arms, not shell execution. Compaction is forced once before continuation
to compare the same boundary in every completed trial. The payload is synthetic
and no local session is used. Local test commands do not use the network:

~~~sh
python3 -B docs/measurements/171-compaction-projection/test_fixture.py
go test -race ./docs/measurements/171-compaction-projection
python3 -B docs/measurements/171-compaction-projection/summarize.py docs/measurements/171-compaction-projection/runs.csv
~~~

To repeat the live matrix, obtain provider authorization first (up to 210
transport attempts, potentially billable). Set the CommandCode credential in
the environment and choose a new output path:

~~~sh
work=docs/measurements/171-compaction-projection
go build -o /tmp/neo-171-trial "./$work"
NEO_171_LIVE=1 NEO_LOG= NEO_LOG_VERBOSE= python3 -B "$work/run_trial.py" /tmp/neo-171-trial /tmp/neo-171-new.csv
~~~
