# #151: Review effort

**Decision: do not introduce skill-scoped settings.** Both arms passed all five
runs; high did not meet the predeclared gate of at least two extra passes. Its
median wall time was 19.98 s vs. 16.00 s (1.25×), and median reported output was
2,350 vs. 1,691 tokens (1.39×). This one fixture does not establish equivalence
on harder reviews or other providers. It also does not measure the proposed
model and tool-list settings separately.

See the [method and results](summary.md) and [per-run CSV](results/runs.csv).
The [first attempt](results/openai-auth-failure.csv) with OpenAI GPT-5 mini
returned HTTP 401 and was excluded from the comparison.

Reproduce using the CommandCode credential in your environment:

~~~sh
just build
BENCH_RUNS=5 BENCH_TIMEOUT=45s just bench docs/measurements/151-skill-effort/fixture
~~~
