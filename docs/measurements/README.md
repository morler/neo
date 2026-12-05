# Neo measurements

Use the fixture runner for provider-backed comparisons, not as a CI gate.
For deterministic local microbenchmarks, use [just performance](../performance.md).

~~~sh
just build
just bench docs/measurements/142-fixture-benchmark/fixture
~~~

Requires Python 3.9+ (standard library only), `just`, a built Neo, and the
credentials for the provider configured in the fixture. The command makes real,
potentially billable requests. Neo runs headlessly with its configured tools
and inherits the caller's environment; a temporary workspace is **not a
sandbox**. Use trusted fixtures and restrict filesystem, credential, process,
and network access as needed. Keep credentials in your environment, not in
files tracked with the fixture.

For the decision not to add skill-scoped settings, see the
[#151 review effort experiment](151-skill-effort/README.md).

For the offline byte comparison of old tool results, see the
[#169 long-session replay](169-offline-replay/README.md).

For the experimental per-request counters and prefix checks, see the
[#170 local request probe](170-request-probe/README.md).

For the live decision not to productize compaction-only projection, see
[#171 continuation quality and input](171-compaction-projection/README.md).

For the offline stale-read share at a compaction boundary, see
[#176 stale-read replay](176-stale-read-replay/README.md).

For the first-text latency measurement and streaming design note, see
[#152 first visible text](152-first-text/README.md).

For a separate external-skill experiment with no live decision calls, see the
[#162 prompt2jev trial](162-prompt2jev-trial/README.md).

Older records: [#132 evidence-only script results](132-evidence-only-script-results/README.md),
[#133 Go source outlines](133-go-source-outlines/README.md),
[#134 summary-request tool-result budgets](134-compaction-tool-result-budget/README.md),
and [#142 fixture runner replay](142-fixture-benchmark/README.md).

## Fixture layout

Name the fixture directory `<id>-<slug>`, or put a directory called `fixture`
inside a parent with that name. Each immediate non-hidden directory except
`workspace` and the reserved `results` directory is an arm (the alternative
being measured):

~~~text
142-example/fixture/
  notes.md                 # optional; copied into the generated summary
  workspace/               # optional; copied afresh into every run's cwd
    neo.yaml               # config shared across arms (recommended)
    project-files...
  control/
    prompt.md              # required; sent to neo run over stdin
    success.json           # optional; defaults to exit code 0
  variant/
    prompt.md
    neo.yaml               # optional; replaces workspace/neo.yaml for this arm
    env                    # optional; NAME=value lines (no shell expansion)
    success.json
~~~

Set the runner's knobs as environment variables: `BENCH_RUNS` (default 5 per
arm), `BENCH_TIMEOUT` (default `10m` per Neo invocation), or `BENCH_NEO` (default
`./neo` from this repository). The per-arm `env` file overlays the inherited
child environment; blank lines and comment lines are ignored, but value
whitespace and dollar signs are literal. The runner manages `NEO_LOG` and
`NEO_LOG_VERBOSE` itself. If no `neo.yaml` is supplied, Neo uses its normal
config fallback, so document that when comparing results.

A `success.json` can declare the expected process exit code, a Python regex to
search in the decoded JSON `final` answer, or both:

~~~json
{"exit_code": 0, "output_regex": "(?s)(?=.*57)(?=.*42)"}
~~~

Both rules must pass when both are declared. Missing or unreadable Neo JSON
or tool logs also fail a run: a missing measurement is not a measured zero.

## Outputs

Each invocation rewrites `docs/measurements/<id>-<slug>/results/runs.csv` and
`docs/measurements/<id>-<slug>/summary.md`. Use a separate destination for
another revision (pass `--output DIR` to `python3 scripts/bench.py` directly)
or preserve the previous report before rerunning.

- The CSV has one row per run, including failures, with success as `1` or `0`.
  Unavailable measurements are blank. Requests, usage, and elapsed time come
  from `neo run --json`. Like #132, `tool_result_bytes` is the sum of
  `output.bytes` in top-level `tool result` log events after redaction, not
  script sub-calls or final-answer length.
- The summary records the observed provider/model/effort and Neo version,
  success counts, and median (min–max) among successful runs. Put historical
  baselines, host/config differences, and comparison limits in `notes.md`.
- The runner completes all arms before returning 1 if any run failed (2 for
  setup errors). It keeps each failed run's exact stdout and stderr under
  `results/raw-*/<arm>/r<N>/` in a private directory, linked from the report.
  Raw captures can contain sensitive data; the default destination ignores
  them in Git. Review them before sharing.

Run the harness checks offline with `python3 scripts/test_bench.py`. They use a
fake executable, not credentials or a provider.
