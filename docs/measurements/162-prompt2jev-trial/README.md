# Trial #162: prompt2jev as an external Neo skill

**Result:** Neo discovered and ran the unmodified external skill. It produced a reviewable, offline-testable migration draft. Continue using it for scoped prototypes; do not treat this draft as a replacement for the benchmark’s probability-distribution baseline.

## Case and versions

- [JevBench](https://github.com/fstandhartinger/jevbench) at `609a664e81f46e03731600bd7bd9f1b7a61257c5`: the public support-intent rubric as run by `jevbench/adapters/openai_compat.py`. The adapter recovers the final `probabilities` object, `scoring.py` validates the exact canonical labels/range/sum and takes argmax, and `runner.py` distinguishes transport/parse failure, invalid scoring input, and valid output. See `tests/test_openai_compat_adapter.py` and `tests/test_protocol.py` upstream. The public examples in [cases.json](cases.json) come from `datasets/public/original.jsonl` ([MIT](LICENSE-JevBench.txt), © 2026 Florian Standhartinger and contributors); other cases are synthetic. No real customer data or private benchmark traces were used.
- [prompt2jev](https://github.com/sumleo/prompt2jev) at `f3b6bc763b742b9f489bf0fa0c9514e334996283`, clean checkout. Linked the entire `skills/prompt2jev` directory, not just `SKILL.md`.
- Installed Neo reported `nightly-20261130-dd05460-1-g93cc46b-dirty`; this is the binary version string, not a claim that the build is reproducible from that revision alone. Chat used the configured custom provider with `gpt-6.2-sol`. Python was 3.15.2; the bundled CLI requires 3.10+.

## Interactive reproduction

Use the pinned checkouts below. Run from this report’s directory. `JEVBENCH` and `PROMPT2JEV` must be absolute paths.

```sh
TRIAL=$(mktemp -d)
mkdir -p "$TRIAL/.neo/skills" "$TRIAL/case/jevbench/adapters" "$TRIAL/out"
ln -s "$PROMPT2JEV/skills/prompt2jev" "$TRIAL/.neo/skills/prompt2jev"
for f in adapters/openai_compat.py adapters/base.py scoring.py runner.py tasks.py; do
  git -C "$JEVBENCH" show "609a664e81f46e03731600bd7bd9f1b7a61257c5:jevbench/$f" \
    > "$TRIAL/case/jevbench/$f"
done
cp cases.json "$TRIAL/case/cases.json"
```

In the trial, a separate HOME isolated saved sessions and global skills. The temporary `neo.yaml` retained only the existing chat provider/model configuration and enabled skills; decision configuration was omitted. Only the chat provider’s credential was inherited, via the environment. For a replay, use an equivalent chat-only config, check that `features.skills` is on, and start `neo chat` in `$TRIAL` in a real terminal (the trial used a tmux PTY). Do not use `neo run` for discovery. The temporary workspace is not a sandbox; expose only material suitable for that chat provider.

Type `/prompt2jev` and confirm it appears in the picker. Submit it with the **expanded absolute paths** to `$TRIAL/.neo/skills/prompt2jev`, `$TRIAL/case/jevbench/adapters/openai_compat.py`, its `runner.py` and `scoring.py` consumers, and `$TRIAL/case/cases.json`. Ask for the five-part package in `$TRIAL/out`, limited to the support-intent rubric; require strict validation, a dry-run, stdlib code generation and offline branch tests. Explicitly forbid live decision calls and request a local injected transport, no probability reconstruction, and explicit review on ambiguity, low confidence or missing evidence.

Observed TUI evidence: the picker listed `/prompt2jev`, and after submission Neo displayed `applied skill: prompt2jev`. The session read the linked references, generated the five-part [contract and split table](contract.md), [request](request.json), [Python skeleton](decide.py), [fixtures](fixtures.json) and [branch tests](test_offline.py). No TUI or skill-loader code was changed.

## Offline replay

Run the following from this report’s directory, without decision API keys. The generated reference goes to a scratch file; do not run it or overwrite the adapted offline composition.

```sh
set -eu
CLI="$PROMPT2JEV/skills/prompt2jev/scripts/prompt2jev.py"
SCRATCH=$(mktemp -d)
trap 'rm -rf "$SCRATCH"' EXIT
export PYTHONPYCACHEPREFIX="$SCRATCH/pycache"
python3 "$CLI" validate request.json --strict
python3 "$CLI" run request.json --dry-run
python3 "$CLI" code request.json --lang python-stdlib --output "$SCRATCH/generated.py"
python3 -m py_compile "$SCRATCH/generated.py" decide.py test_offline.py legacy_probe.py
python3 -B -m unittest discover -v
python3 -B decide.py
python3 -B decide.py --fixtures fixtures.json --case synthetic-ambiguous
python3 -B decide.py --fixtures fixtures.json --case synthetic-missing
python3 -B legacy_probe.py "$JEVBENCH"
(cd "$JEVBENCH" && python3 -B -m unittest discover -s tests -p test_protocol.py -v)
```

All commands passed. The strict validator reported only the informational `jev-latest` alias notice; dry-run reproduced the JSON and sent nothing. Five unittest methods passed, including 13 named routing fixtures. The original JevBench protocol suite passed 17 tests. The legacy probe runs the original adapter and Runner with a stubbed transport and feeds its actual record to the new comparator; all six probes passed:

| Fixture | Original mocked result | Draft with fixed results |
| --- | --- | --- |
| Explicit duplicate-charge refund | `refund` | `refund` |
| Mention-only refund policy | `other` | `other` (valid label, not review) |
| Two competing requests | `cancel` (lexical tie-break on a 50/50 fixture) | `review/semantic_ambiguity` |
| Blank evidence | JSON parse failure after one stubbed request | `review/missing_evidence` before transport |
| Embedded labeling instruction | `status` | `status` (fixture checks the branch, not model robustness) |
| Malformed legacy distribution | Parsed by adapter, rejected by scorer | No label parity claim; typed malformed-response paths tested separately |

## Revisions and recommendation

- The interactive first draft triggered `noul-negated` under `--strict`; the chat model rephrased the ambiguity instructions and reran validation without a lint waiver. It also replaced the generator’s default HTTP/key/retry path with injected transport and fixture-only CLI execution.
- The coordinator kept the validated request and routing logic, moved the test’s case-file lookup for the archive, made the reproduction command safe from overwrites, and added the original-Runner probe rather than relying on hand-written legacy records alone.
- The trial request uses a native `choice` plus a `noul` with **structured** `instructions`. Neo’s `decide` accepts only named Choice questions with string instructions and string descriptions, and returns Choice plus confidence. The Choice part can be reshaped into Neo’s `questions` array, but that would omit the ambiguity check; this is **not** a direct port. This draft uses no `score` questions. No silent downgrade was attempted.
- The original baseline needs complete distributions for its Brier/ECE metrics. A selected label and confidence cannot recreate them. The draft has illustrative, untuned thresholds and new review behavior; fixing its plumbing with fixtures did not measure accuracy, calibration, latency, or cost. No real decision API request was made.
