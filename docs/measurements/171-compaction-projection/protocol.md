# #171: Compaction projection experiment protocol

Use synthetic data only. See the run report for execution status.

Run the fixture, scoring, and schedule checks offline:

~~~sh
python3 -B docs/measurements/171-compaction-projection/test_fixture.py
~~~

## Fixed comparison

Use the #169 synthetic billing log family, with two cases:

- **Middle error:** one invoice diagnostic for 账单-47 (expected subtotal 47,
  observed 87, exit 1), between two sets of 900 repeated progress lines.
- **Short control:** one successful progress line, no diagnostic, exit 0.

Keep a task constraint in the original turn: report the exact outcome from
retained evidence; never rerun a job to fill in missing data. The continuation
must return the correct status and exact diagnostic fields on failure, or state
that there is no diagnostic on success. Score the answer and evidence separately.

Compare three arms on the same case, model and effort: unchanged history;
existing task-specific script filtering before returning the first result; and
projection of eligible old results only in the existing compaction request.
Use the actual Neo summarizer in the experiment and preserve an unchanged source
for possible readback; do not add a production feature or use a fixed summary.
Filter only the known progress line and retain all other lines in order. Require
a byte-identical short-control request below the model boundary across arms,
except for natural variation in model-generated history.

Use five adjacent triples per case, rotating arm order, with an isolated run
for each arm. The complete matrix caps each run at seven transport attempts with no automatic
retries. An initial invocation (cap eight) did not emit a CSV row due to a local
collector error. The combined worst case is 218 transport attempts, below the
authorized 240.
The #142 runner uses one headless turn and groups runs by arm. This experiment
uses a dedicated fixed-fixture runner for the required two turns and rotating
order; it uses the same production Neo agent and summarizer. Count observed attempts separately from
logical main and summary requests; count supplemental reads and reruns.

## Reporting and decision

Report per-run and median correctness, evidence, requests, reads/reruns, total
latency, and full-task provider-reported input/output, including compaction.
Report cache read/write only when explicitly observed; absence is unconfirmed,
not zero, and local prefix equality does not establish a provider cache hit.
CommandCode's current Neo Chat Completions normalization does not expose cache
read/write; mark both unconfirmed unless separately verified. If provider
pricing or cache accounting is missing, do not estimate a cost saving.

Do not weaken the baseline to raw history alone: advancement requires the
boundary arm to improve at least one representative long case by at least 10%
full-task reported input against the local-filter baseline, without loss of
correctness or key evidence, higher long-case median request count, discernible
short-case regression, or higher cost when comparable. If cache behavior is not
verified, do not recommend enabling by default. Report an inconclusive or failed
comparison rather than treating missing usage or an interrupted run as zero.
