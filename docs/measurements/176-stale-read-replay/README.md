# #176: Stale-read input share at a compaction boundary

**Decision: do not productize yet.** In synthetic fixtures, removing read
results whose exact bytes a later write demonstrably replaced cut the summary
request by 34–51% and the five-request window by 11–17%. That clears the
10%-input gate from #171 in this offline replay, but the fixtures are
constructed, not drawn from real sessions. The issue requires a significant
share in a real or representative sample before a production change, and this
run supplies no such sample. Stop here; do not add a request-level reducer or
change production code.

## Method

From the repository root (no credentials, network, subprocess tools, provider
calls, or saved sessions are read):

~~~sh
go run ./docs/measurements/176-stale-read-replay > /tmp/neo-176.csv
cmp docs/measurements/176-stale-read-replay/results.csv /tmp/neo-176.csv
go test ./docs/measurements/176-stale-read-replay
~~~

The replay uses the real `compact.Summarizer` and `llm.Request` encoding with
a local recorder. Each fixture builds a five-request window: two ordinary chat
requests that carry the full tool batch, one forced compaction request that
builds the summary, then two chat requests on the compacted prefix. A fixed
stub summary is used in both arms. The only arm difference is the summary
request: the boundary arm removes a read result **and its matching tool_use**
only when the fixture names that read in a later write whose bytes differ.

The archive hook receives the original messages in every arm, so the omitted
bytes have a recovery address. Live chat requests, the user constraint, the
recent segment, all tool calls not removed with their results, and the post-
summary prefix are byte-identical across arms. An omission marker records the
count. Nothing infers provenance from a tool name, a text pattern, or a script
source; the `unknown-script-output` fixture deliberately carries the same bytes
as an eligible read and stays intact.

## Results

[CSV](results.csv) values are exact Go JSON serialization lengths of in-process
`llm.Request` values, not provider wire payloads, tokens, or billing. Each arm
is reported for the same fixture; the window is five requests, not a full task.

| Fixture | Eligible bytes | Summary reduction | Five-request reduction |
|---|---:|---:|---:|
| edited-read | 76,341 | 49.6% | 16.5% |
| superseded-by-reread | 76,341 | 51.4% | 17.1% |
| current-read (negative control) | 0 | 0% | 0% |
| unknown-script-output (negative control) | 0 | 0% | 0% |
| long-chain-current | 92,141 | 34.3% | 11.4% |

## Interpretation

- The eligible bytes are real in these fixtures: a later write changed the
  exact content that was read, and the disk no longer holds the old version.
  Local script filtering cannot recover bytes that were already sent.
- The reduction happens only in the summary request. Chat requests still carry
  the full history, so the five-request saving is much smaller than the
  summary-only figure. This matches the #169 boundary design: no claim is made
  about later requests beyond the identical stub summary.
- Both negative controls are unchanged, and the archive hook sees the original
  segment. The candidate therefore preserves the prefix and recovery
  invariants this design requires.
- The blockers are external validity and cache economics. No real or
  authorized session sample was measured, so the share of input spent on
  stale reads in actual work is unknown. A real implementation would rewrite a
  cached prefix at compaction; #169/#171 showed that cache hits cannot be
  priced here, and no provider measurement was run. Provider tokens,
  continuation quality, and readbacks are not measured by this replay.

## Stopping decision

Do not open a product issue from this run alone. A future issue needs a real or
authorized representative sample with a significant stale-read share, a
compaction-boundary-only change, and a provider-backed check that the cache
and continuation do not regress. Until then, keep request history unchanged
and prefer local filtering before it enters the transcript.

This replay does not authorize generic head/tail truncation, a request-level
reducer, price amortization, a type classifier, or new configuration.
