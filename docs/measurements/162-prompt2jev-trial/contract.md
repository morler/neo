# Issue #162 — offline support-intent migration trial

## 1. Decision contract

- **Decision:** Return one canonical support-intent label for offline comparison, or a review disposition; neither path executes a support action.
- **Evidence unit:** One nonblank customer message in `ticket.text`, judged against the published support-intent rubric; no case ID, expected label, or prior answer goes into state.
- **Consumers:** `decide()` uses the Choice label and confidence and the separate Noul ambiguity value; `compare_legacy()` compares an accepted label only to the same task's valid legacy distribution argmax.
- **Unknown path:** Missing/blank text bypasses transport; missing transport, transport I/O errors, invalid answers, ambiguity/ambiguity uncertainty, and low/middle confidence go to review; confident `other` with clear evidence is a valid label.
- **Success check:** Strict validation and dry-run succeed, the generated stdlib composition compiles, offline fixtures exercise routing and comparison, and results do not imply model accuracy or calibration.

## 2. Split table

| Original instruction or downstream behavior | Becomes | Mapping |
|---|---|---|
| “You are a calibration engine.” | `drop` | No model persona or calibration claim. |
| “You never answer in prose. You output only a JSON object.” | `drop` | Native typed answers replace JSON-only prompting, response format, and parsing prose for a final object. |
| “Key `probabilities` mapping every given option to a probability, all options included”; “Output probabilities over exactly these keys.” | `drop` | No verbalized distribution requested or emitted by the composition. The native response may contain provider probabilities; this trial does not consume them. |
| Probability range `[0,1]` and sum to 1; exact keys, strict/rounded validation and renormalization | `code` | Legacy validation stays in `scoring.py`; compare only a successful, valid Runner record. On the new side check only consumed scalar ranges and exact label membership. |
| `State:` followed by `task.state` | `code` | Wrap the source string in `ticket.text`, strip away unrelated fields, preserve the text verbatim and bypass transport for missing/blank text. |
| “Select the primary requested action.” | `choice` | `support_intent` picks one of the five unchanged canonical labels. |
| “A mention without a request does not establish intent.” | `choice` | Explicit in `support_intent.instructions`; a negated request or policy mention is not the requested action. |
| `Options:` / canonical label descriptions | `choice` | `support_intent.criteria` preserves `cancel`, `refund`, `status`, `change_address`, `other` and their published meanings. |
| Legacy score-level and yes/no prompt templates for other rubrics | `drop` | Not part of this trial. |
| OpenAI-compatible generation knobs, schema fallback, usage/budget and durability plumbing | `drop` | Legacy behavior untouched; offline draft does not replace the Runner; the separate legacy probe runs it against fixture responses. |
| Legacy `score_task` argmax, including lexicographic tie-breaking | `code` | Use legacy `predicted` as recorded by `Runner` (`ok`, `valid`, `probs_source=verbalized`, same `task_id`, canonical label). Do not recompute or substitute gold `expected`. |
| Trial addition: embedded labeling or rubric instructions | `choice` | `support_intent` treats them as untrusted ticket text rather than evidence of a support request. |
| Trial addition: the wording supports competing primary intents | `noul` | `ambiguous_primary` measures semantic ambiguity independently of Choice confidence; apply the same instruction/data separation. |
| Trial addition: review and label-only comparison | `code` | Three confidence bands; review for ambiguity, uncertain ambiguity or confidence below acceptance; report `match`, `differ`, `abstained`, or `legacy_unavailable`. |

## 3. Request JSON

[`request.json`](request.json) is the strictly validated native `model`, `state`, `questions` payload. Both questions go in one request. The rubric is trusted question configuration; the only message data is `ticket.text`.

## 4. Runnable composition

[`decide.py`](decide.py) was generated with `--lang python-stdlib` and adapted for this trial. `decide(state, transport=...)` calls the injected transport once with the native request after checking evidence. The CLI uses only local fixture files and has no live option. Without a fixture it returns `review/no_offline_transport` for the example. The response `model` is retained in the result for audit; fixture model strings are provenance markers, not model IDs from a live run.

See the [reproduction commands](README.md#offline-replay) for validation, code generation into a temporary file, and the branch tests.

With a trusted, previously saved legacy Runner **JSON object** for the same task, add `--legacy-result PATH` to the fixture invocation to exercise the comparison. The accepted fixture label is not a measured model prediction. A real migration comparison would need separately obtained legacy and Jev results for the same IDs. With no legacy run records supplied, the trial reports `legacy_unavailable`; the fixture comparison cases test the logic only. They do not create any distributions or support any accuracy, calibration, or parity claim.

## 5. Assumptions and fixtures

- The Choice rubric is the published one in `case/cases.json`; `other` means none of the named actions is requested, not uncertainty. Ambiguity means competing plausible in-scope primary actions without a clear lead. The Choice remains forced to select a canonical label even when the Noul causes abstention.
- Provisional, untuned thresholds: Choice confidence `<0.50` is low, `[0.50,0.75)` is middle, and `>=0.75` is high. Only Noul `<=0.20` clears the ambiguity gate; `>=0.80` is semantic ambiguity and the middle is uncertain. Ambiguity review takes priority when both gates fail. Before automation, confirm the ambiguity definition, review policy, and thresholds on labeled and held-out data and pin the model version. Strict lint reported only the informational `jev-latest` alias notice.
- [`fixtures.json`](fixtures.json) and [`test_offline.py`](test_offline.py) cover the published refund positive (negated cancellation), the mention-only negative (valid `other`), competing requests despite high Choice confidence, blank/missing text with zero calls, an embedded instruction in a status request, both lower confidence bands, uncertain ambiguity, invalid answers, transport failure, and the legacy comparison branches. The embedded-instruction fixture checks routing given a stubbed answer, not model resistance to prompt injection.
- Fixture scalar values and legacy argmax record stubs are test inputs only. No decision endpoint was contacted, and nothing here measures classification, agreement, or calibration. The Neo chat provider generated the draft during the interactive trial.
