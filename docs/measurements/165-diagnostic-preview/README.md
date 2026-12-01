# #165 · Diagnostic preview with same-run output retrieval

Can an opt-in short view save model input while preserving diagnosis and evidence from the original command execution? This is a fixture-side prototype inspired by Fewer. It uses Neo's existing code mode, not a production tool or a change to the API of run().

## Design

| Case | Expected result | Control and preview behavior |
| --- | --- | --- |
| Middle | Exit 7 and failure ID from an ERROR line | The raw stdout is over 64 KiB, and the key line is outside the first and last 32 KiB. Preview selects that diagnostic. |
| Lookup | Exit 7 and handshake ID from an INFO line | Neither the preview nor the raw head/tail shows the key line. Preview can retrieve it from the exact run; the raw arm can rerun with a literal filter. |
| Small | Exit 0 and queue label | Both modes return byte-identical stdout and stderr. |

Each pair has byte-identical prompts and grading rules. The only arm difference is the fixture's output mode; both use the same commands and workspace. The prompt asks for the first unfiltered run and allows the raw arm to rerun with a literal filter, rather than making it dump a second full log. Neo may still choose to filter inside a single script call. Grading compares the final exit code and exact field value. Independently, the audit records actual executions, retrieval calls, and retrievals that emitted the target line from a saved stdout. In the lookup preview arm, the same-run gate requires one execution and at least one such receipt hit for every correct result.

The fixture command is a fixed synthetic emitter, not a general command runner. For long output only, the preview saves the two original streams and exit code locally before replacing the output. It names each stream's shown/total line counts and gives a receipt and narrowed read command. A missing snapshot, bad text, or over-limit capture falls back to original output without a receipt. A snapshot belongs to that temporary workspace; none survive the runner. The experiment does not validate production storage, cancellation, concurrency, secret handling, or permission policy.

The [issue](../../../.issues/0165-benchmark-diagnostic-previews-with-same.md) requires no correctness loss, proof of no-rerun retrieval on the lookup case, no increase in median requests or reported prompt tokens on the short negative control, and a decrease in reported prompt tokens without more median requests in at least one long case. Latency is reported separately. Runs are grouped by arm and provider cache state is not controlled; interpret small changes cautiously.

## Reproduce

Run from the root with COMMANDCODE_API_KEY set. The benchmark makes 30 potentially billable runs. Fixture tests make none.

~~~sh
work=docs/measurements/165-diagnostic-preview
python3 -B "$work/test_fixture.py"
python3 scripts/test_bench.py
scratch=$(mktemp -d)
go build -trimpath -o "$scratch/neo" ./cmd/neo
python3 -B "$work/make_fixture.py" "$scratch/fixture"
BENCH_NEO="$PWD/$work/neo-audit.py" AUDIT_NEO="$scratch/neo" AUDIT_LOG="$scratch/audit.jsonl" \
  BENCH_RUNS=5 BENCH_TIMEOUT=60s python3 scripts/bench.py "$scratch/fixture" --output "$scratch/report"
~~~

The runner may return 1 for formatting mismatches in Neo's combined text. Keep its failure captures locally and merge the two logs with:

~~~sh
python3 -B "$work/grade.py" "$scratch/report" "$scratch/audit.jsonl" "$scratch/joined.csv"
~~~

The wrapper records each completed Neo process before its temporary workspace is removed. Do not commit raw failed-run captures.

## Recorded result · 2026-12-01

Neo dev built from dab6daf (working tree marked dirty; no production changes), Go 1.27.4, Linux x86_64. CommandCode / deepseek/deepseek-v4.1-flash / low effort, five runs per arm, 60 s per-run timeout. Each run started a separate Neo process and workspace. Cache writes and reads were zero in Neo's reports; actual provider cache behavior and billed cost are unavailable.

The runner's initial whole-text regex passed 6/30: Neo's JSON final field also retained tool-step commentary. We kept the original success column and audited the 24 failures. All failed only the formatting check and had the exact expected exit code and value on the final nonblank line. The post-run scoring change is explicit in [grade.py](grade.py); it does not rescue process or log errors. The resulting answer correctness was 30/30. See [runs.csv](runs.csv) for both scores and per-run usage plus audit counts.

| Case | Correct answers | Requests | Reported prompt tokens | Output tokens | End-to-end ms | Command executions | Receipt hits |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Middle | 5/5 → 5/5 | 3 → 2 | 41,778 → 3,991 (−90.4%) | 480 → 123 | 10,951 → 5,001 | 2 → 1 | 0 → 0 |
| Lookup | 5/5 → 5/5 | 3 → 3 | 41,723 → 6,198 (−85.1%) | 315 → 223 | 13,829 → 7,762 | 2 → 1 | 0 → 1 |
| Small | 5/5 → 5/5 | 2 → 2 | 3,892 → 3,908 (+0.4%) | 100 → 127 | 4,256 → 7,544 | 1 → 1 | 0 → 0 |

Cells compare raw → preview and report medians, except for correctness. All five preview lookup runs executed once and emitted the target line from that run's receipt. All five raw lookup runs executed two or three times. The preview also removed a median model request on the middle diagnostic case. The short case was byte-identical below the model boundary; its 16-token increase and higher median latency are not evidence of transformation overhead. Input ranges overlap (3,884–3,956 raw vs. 3,895–3,951 preview). Run order and model variation are not controlled. The negative control nevertheless missed the issue's literal no-increase criterion.

**Decision: promising for long, noisy output, but do not ship from this experiment.** This measures the cost of the same requested initial unfiltered command. It does not show a 90% gain over a Neo script that filters *before* returning to the model. If the idea is revisited, compare against that stronger baseline, add a repeated-diagnostics sample, and interleave paired runs before drawing a product conclusion. No production output capture, retention, or API was changed.
