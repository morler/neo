# #170: Per-request experiment probe

This local Go harness wraps the real Neo agent, summarizer and Anthropic adapter.
An in-memory HTTP stub supplies synthetic SSE responses. The command makes no
network requests, reads no session or credentials, and writes only counts and
classifications. It adds no production flag, command, API, or logging field.

~~~sh
go test -race ./docs/measurements/170-request-probe
go run ./docs/measurements/170-request-probe > /tmp/neo-170.csv
cmp docs/measurements/170-request-probe/example.csv /tmp/neo-170.csv
~~~

[Example CSV](example.csv): 5 logical requests, 6 observable transport attempts.
The first main request explicitly reports zero for both cache counters. The
second retries after HTTP 429; the successful response omits both counters. Both
rows say “unconfirmed” because the adapter normalizes zero and missing to the
same integer. The summary reports a positive cache read; the first main request
after compaction reports positive values for both counters. A final HTTP 400
row has blank usage rather than measured zero.

## What the probe measures

- **Logical request:** one adapter Complete call, labeled main or summary by
  its caller; the attempt count is the number of HTTP RoundTrip calls observed
  at the injected transport. That covers adapter retries but not retransmits,
  nested transport behavior, or server-side attempts. The sample is serial;
  a concurrent experiment would need explicit attempt-to-request correlation.
- **Reported usage:** normalized Neo input, cache read, cache write, output.
  Input excludes cache reads and writes, matching /usage and headless JSON;
  full prompt usage is their sum. The test matches Agent.Usage(): 80 input,
  9 cache read, 11 cache write, 12 output (100 prompt tokens), including the
  summary. This tests collection, not real usage or charges.
- **Local prefix:** compares the local request envelope (including system,
  tools and model) and earlier ordered messages against the previous main
  request. Summary requests are marked separate and never replace the main
  comparison point. Only the classification is emitted; hashes are retained in
  memory and no body, tool arguments or headers are logged by the probe. This
  is not a provider wire-prefix comparison or evidence of a cache hit.

Failed or superseded transport attempts may have consumed provider work without
returning normalized usage. No usage is inferred for those attempts. If an adapter
returns a response together with an error, the probe can show that response's
usage, but the main agent excludes errored main calls; compaction usage is added
before the agent checks the compaction error. Distinguish captured rows from the
session's accounted total rather than blindly summing such failures. Zero cache
counts never prove caching was disabled. The example covers one adapter; verify
transport and normalization behavior before reusing the probe with another.
