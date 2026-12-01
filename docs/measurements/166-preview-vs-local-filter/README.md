# #166 · Diagnostic preview versus local filtering

[#165](../165-diagnostic-preview/README.md) measured large savings against a first run that sent a long unfiltered result to the model. This follow-up compares against a stronger alternative Neo already supports: filter locally within a script before sharing any output with the model.

## Setup

Both arms run Neo's existing default code mode on the same synthetic command and ask the same question. They share exact final-line scoring, fixed before the run; earlier tool commentary is not part of the score. The workflow instructions differ on purpose: the baseline gets a concrete existing local filter; the preview arm gets a concrete preview and same-call retrieval recipe. This compares two instructed workflows, not automatic model adoption or the effect of adding a production tool schema.

- **Filter:** use one script call; execute the synthetic test once and use Bash plus a literal grep pattern before returning evidence. Preserve the test exit with Bash's PIPESTATUS, not grep's exit status.
- **Preview:** use the [#165 prototype](../165-diagnostic-preview/command.py) and, when needed, read a matching line from that receipt in the same script. Return the original exit code and matching evidence rather than the preview itself.
- **Cases:** recognizable middle diagnostic, ordinary omitted INFO line, 3,600 diagnostic lines with the target outside the first six, and a short identical-passthrough control. The shared audit independently counts actual test executions, retrieval calls, and receipt reads that emitted the target line. Reject a long trial as evidence-preserving if it reruns or if a lookup/repeated preview result did not fetch its target line. Use 4 KiB total top-level tool output as a conservative guard against leaking a long raw log; this is not the measured benefit.
- **Pairing:** each case gets five adjacent pairs, alternating which arm goes first. A fresh process and workspace for each run. Cache is not flushed or priced. Report the two arms' medians and the within-pair differences; results on synthetic logs do not establish benefit on real builds.

The [issue](../../../.issues/0166-compare-diagnostic-previews-against-filt.md) requires no evidence or correctness loss, no increase in median requests in any long case, and at least one long case with 10% fewer reported prompt tokens or one fewer median request. The short case must be byte-identical below the model boundary, with no request increase and at most 3% higher median input. No production changes are in scope.

## Reproduce

From the repository root with COMMANDCODE_API_KEY set; this makes 40 potentially billable runs:

~~~sh
work=docs/measurements/166-preview-vs-local-filter
python3 -B "$work/test_experiment.py"
python3 scripts/test_bench.py
scratch=$(mktemp -d)
go build -trimpath -o "$scratch/neo" ./cmd/neo
python3 -B "$work/experiment.py" "$scratch/trial" --neo "$scratch/neo" --pairs 5
~~~

The trial directory records the scheduled per-run CSV and execution audit. Failed stdout and stderr stay in that directory; do not commit them.

## Recorded result · 2026-12-01

Neo dev built from 2bb3169 (working tree marked dirty; no production changes), Go 1.27.4, Linux x86_64. CommandCode / deepseek/deepseek-v4.1-flash / low effort, 60 s per-run timeout. All 20 pairs ran in the scheduled order. Neo reported zero cache creation/read counters on every run; actual cache activity and billed costs were not independently verified.

[Per-run CSV](runs.csv) · Recompute with: python3 -B docs/measurements/166-preview-vs-local-filter/summarize.py docs/measurements/166-preview-vs-local-filter/runs.csv

| Case | Exact answers | Evidence guard | Requests | Reported prompt tokens | Output tokens | End-to-end ms |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Middle | 5/5 → 5/5 | 4/5 → 5/5 | 2 → 2 | 3,976 → 4,280 (+7.6%) | 497 → 311 | 9,181 → 6,076 |
| Lookup | 5/5 → 5/5 | 2/5 → 2/5 | 3 → 5 | 10,520 → 17,604 (+67.3%) | 637 → 970 | 10,313 → 26,772 |
| Repeated | 5/5 → 4/5 | 4/5 → 1/5 | 2 → 5 | 4,017 → 12,493 (+211.0%) | 338 → 866 | 5,996 → 23,295 |
| Small | 4/5 → 4/5 | 4/5 → 4/5 | 2 → 2 | 3,956 → 3,945 (−0.3%) | 315 → 208 | 6,193 → 6,974 |

Cells compare filter → preview. Metrics are medians over all five runs per arm, including failed answers and guard misses. Preview-minus-filter paired request deltas, in order, were 0/0/0/−2/+5 (middle), +2/0/+3/+6/+1 (lookup), +3/+3/+6/+1/+2 (repeated), and 0/+1/0/0/0 (small). Prompt-token deltas were +244/+233/+274/−9,285/+14,905; +5,704/−38/+9,046/+27,276/−1,403; +13,704/+8,476/+17,273/+3,449/+5,349; and −53/+2,314/+10/−138/+11, respectively.

The preview lookup arm hit the original receipt in all five runs and executed once each time. The filtered lookup arm also executed once each time and did not need retrieval. Two repeated-preview runs executed the command twice. One other repeated-preview run had trouble parsing the receipt ID and did not finish with a valid answer. Two small answers failed the final-line format, one per arm (code fence and XML-like wrapper). These are counted exactly as scored, with no rescoring or replacement. Ten long runs exceeded the conservative 4 KiB total tool-result guard, five per arm. The guard measures logged result bytes rather than establishing that the raw command log was sent; the largest observed total was 8,551 B. Guard failures are included in the comparison.

**Decision: stop the production feature line.** The short negative control met the request and token limits, but none of the long scenarios saved median requests or reported prompt tokens. Two took more requests, and the repeated-diagnostic case lost accuracy and evidence. This does not invalidate #165's savings against unfiltered output. It shows those savings did not carry over to the existing locally filtered path in this test. Revisit only with new real workflows where a targeted filter is impractical and rerunning is demonstrably costly or impossible; this single-backend synthetic test does not measure that value. No production changes.
