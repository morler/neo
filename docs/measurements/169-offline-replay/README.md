# #169: Offline replay of repeated long-session input

**Candidate for #171:** at an existing compaction boundary, project only old
logs whose origin and removable progress lines are known. Keep the original
record available for retrieval. If local script filtering is already possible,
prefer it: it removes more bytes and leaves nothing further to cut in these
fixtures. Do not infer provenance from a tool name or apply generic head/tail
truncation. Do not trim active reads, opaque script output, or short results.

## Method

From the repository root (no credentials, network, subprocess tools, or saved
sessions are read by the replay program):

~~~sh
go run ./docs/measurements/169-offline-replay > /tmp/neo-169.csv
cmp docs/measurements/169-offline-replay/results.csv /tmp/neo-169.csv
~~~

Each generated fixture starts at the first chat request that includes its tool
results. The sequence has five requests: first chat with results, second chat
with that history and a recent segment, one compaction request, then two chat
requests on the new prefix. Earlier requests that generated the tool calls are
outside this window. The actual Neo summarizer makes the safe split and builds
the summary request; a local recorder returns a fixed summary in all arms. The
compaction trigger is forced so the short control exercises the same boundary.
Ordinary chat requests have a minimal synthetic prompt and schema; they are not
captured from a real session. The fixed summary includes the user constraint but
is not a model response and says nothing about preservation of evidence by a
real summarizer.

- **Raw:** send each tool result unchanged.
- **Local filter:** model the existing script workflow from #166 by filtering
  known command output before it enters chat history. Hold the synthetic request
  envelope fixed to isolate filtering; this is not a replay of actual Bash/JS
  execution, script schema, or receipt metadata.
- **Boundary:** send all ordinary chat requests unchanged. Only in the separate
  compaction request, copy the old result, remove exact repeated success lines
  supplied by the fixture, and add their count. The pre-replacement archive hook
  still receives the original segment. No extra savings are assumed after
  compaction: the identical stub summary makes those requests identical.

The replay checks tool-result IDs (including parallel results), UTF-8 validity,
source and archive-input equality, unchanged constraint and recent segment,
and unchanged pre- and post-compaction chat prefixes within each lineage. It
also checks that every non-noise line is byte-identical and in order, including
job identity, exit line, and the #134-style unique middle error. The parallel
fixture deliberately gives the unclassified script output the same bytes as a
known log; it must remain unchanged.

## Results

[CSV](results.csv) values are exact Go JSON serialization lengths of in-process
`llm.Request` values, not provider wire payloads. Each percentage uses the raw
arm for the same sample and window as its denominator. Provider framing, cache
hits, tokens, billing, continuation quality, and extra retrievals are not
measured. The five-request window is not a full-task denominator.

| Synthetic sample | Boundary: compaction request reduction | Boundary: five-request reduction | Local filter: five-request reduction |
| --- | ---: | ---: | ---: |
| Long success log | 99.2% | 33.0% | 98.9% |
| Unique middle error | 99.5% | 33.1% | 99.4% |
| File read still in use | 0% | 0% | 0% |
| Parallel known log + opaque script result | 49.8% | 16.6% | 49.7% |
| Short output | 0% | 0% | 0% |

The live read and short output offer no eligible savings; the opaque half of the
parallel exchange is intentionally untouched. Against the stronger local-filter
baseline, the boundary arm never wins in this replay. For #171, test previously
unfiltered logs with explicit provenance, include the local-filter arm, and stop
if no representative case retains evidence and improves the full-task measured
result. The offline pass does not authorize a production change.
