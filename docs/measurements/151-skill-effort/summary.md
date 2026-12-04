# Benchmark: 151-skill-effort

- Neo: neo version dev
- Host: Linux/x86_64
- Per-run timeout: 45s
- Backend (provider / model / effort) observed in Neo's JSON:
  - high: commandcode / deepseek/deepseek-v4.1-flash / high
  - low: commandcode / deepseek/deepseek-v4.1-flash / low

## Environment and comparison notes

#151 checks whether skill-scoped effort earns its cost on one review. Both arms use the same synthetic billing change, the shipped review skill body in the exact slash expansion format, and the CommandCode DeepSeek model used by #142. An initial OpenAI GPT-5 mini attempt returned HTTP 401; its CSV is retained separately. For the retry, only reasoning effort differs (low vs. high). The runner uses headless Neo: this isolates effort from the interactive skill machinery, rather than testing skill activation.

Before running, set the adoption gate: five runs per arm; high must pass at least two more runs than low, and median wall time among successful runs must be no more than 3× low. If low has no successful runs, no latency comparison is possible and this gate does not authorize adoption. A run passes only if the process succeeds and all five actual/contract totals are correct. This checks specific findings and includes a correct control case; it does not grade prose quality or generalize beyond this one fixture. The client passes through the effort field; provider-side interpretation is not independently verified. Provider errors make the comparison inconclusive, not a model-quality result.

## Results

Successful runs only: median (min–max). A dash means no successful run.
Prompt tokens sum input, cache creation, and cache read tokens.

| Arm | Success | requests | input_tokens | output_tokens | cache_read_tokens | cache_creation_tokens | elapsed_ms | tool_result_bytes | prompt_tokens |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| high | 5/5 | 1 (1–1) | 2272 (2272–2273) | 2350 (1840–2678) | 0 (0–0) | 0 (0–0) | 19975 (17593–22931) | 0 (0–0) | 2272 (2272–2273) |
| low | 5/5 | 1 (1–1) | 2272 (2272–2273) | 1691 (1623–2987) | 0 (0–0) | 0 (0–0) | 16000 (13585–24665) | 0 (0–0) | 2272 (2272–2273) |
