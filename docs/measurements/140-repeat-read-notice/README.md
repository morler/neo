# #140 · A one-line notice for a repeated unchanged whole-file read

Measured 2026-11-29. The question: when the model reads a file it already read
whole in this conversation, and the file has not changed, is it cheaper to answer
with a one-line notice than to deliver the body a second time?

## What is compared

Two binaries, one fixture set, one provider, one model, one effort:

| | before | after |
| --- | --- | --- |
| `read_file` on a repeated whole read | returns the body again | returns a ~200-byte notice |
| Everything else | identical | identical |

`before` is `HEAD` built in a detached worktree; `after` is the same tree with
the change (`build.sh`). Fixture bytes, prompt, provider, model, effort, and tool
surface are identical, so any difference comes from the notice.

## The mechanism, verified first

A probe session asked for the same file twice in a row, in one turn:

```
first  read_file result: 14715 bytes  (the body)
second read_file result:   213 bytes  (the notice)
```

So the notice fires exactly where it should. That is the `probe.log` run; the
figures below are task-level runs, where the model decides whether to repeat.

## Fixtures

`make-fixture.sh` regenerates both, deterministically.

| fixture | shape | task |
| --- | --- | --- |
| `once` | a 13 KB dossier with the port in prose under a heading; three decoy notes | "find the effective service port … re-open the source of your answer to confirm the line number" |
| `twice` | `key.md` names a three-step reading order across `vault.md` and `ledger.md`; the port is three digits selected from vault entries | "read key.md first and follow it" |

`twice` exists because `once` does not reliably produce a repeat: in five runs per
arm the model answered from one whole read plus ranged reads, so the notice never
fired. `twice` forces the reading order the notice is meant to shorten.

## Results

Six runs per arm (labels t1–t6); the raw rows are in `results/runs.csv`. "tool
bytes" is the sum of every tool result the model received, from `NEO_LOG`;
"input" is the whole prompt the provider reported.

### `twice` — the notice fires, and the run pays for it in round trips

Six runs per arm. Medians with the full range in parentheses:

| arm | success | requests | tool bytes | input tokens | body reads → notice reads |
| --- | ---: | ---: | ---: | ---: | --- |
| before | 6/6 | **6.5** (4–7) | 17,734 (10,232–45,667) | **37,078** (24,168–51,406) | 1 → 1 (6 total) |
| after | 6/6 | **10** (4–12) | 18,136 (10,805–28,068) | 51,904 (29,948–112,551) | 1 → 2 (9 total) |

The notice does fire: the after arm has nine noticed reads across six runs
(against six in the before arm, where those bytes are ordinary reads), and
its worst tool-byte result is 28 KB against the before arm's 45 KB. The range
narrows. But every column the bill is made of moves the wrong way: requests rise
from a median of 6.5 to 10, and input rises 40%, because the model, told its copy
is already in context, goes elsewhere to rebuild the answer instead of re-reading.

Tool bytes do not fall in the median (17.7 KB → 18.1 KB). What falls is the
*worst case*, which is the shape #133 also found: a stability gain, not a saving.

That is the case the issue names: "若需补查导致请求数上升，记录为不引入".

### `once` — no separation, and no notices

From the first measurement pass, since replaced by `twice`: five runs per arm,
same fixture and prompt as `once` above. Requests 7 (4–10) before against 6
(5–12) after, tool bytes 29,998 against 31,676, input 56,872 against 58,986. The
arms overlap completely, and `notice_reads` was 0 in all ten runs: on that task
the model rereads narrowly or not at all, so the notice had nothing to act on. A
feature that measures zero on the shape it was built for is not evidence of a
saving. Those run files were removed when the fixture was replaced; the figures
are kept here because they are the reason `twice` exists.

## The second pass: fixing the wording

The first pass left one explanation open: the notice might simply have been
misleading. It was, in a way nobody had checked. In code mode the tool result is
the **script's return value**, not the `read_file` text, so a read whose output
the script dropped never entered the model's context. The old notice still said
"its full text is already in this conversation", which was false exactly there.

Two corrections followed:

- **Provenance.** `recordWhole` now records whether the delivery reached the
  transcript, which only a top-level read does; `hostTool` marks the context it
  passes to every script global, so `read_file` can tell the two apart. The
  notice has two forms and each claims only what is true: "copy already in this
  conversation" after a top-level read, "this session read it; the earlier text
  is not in the conversation" after one inside a script.
- **Wording.** The instruction to "refer to that copy" is gone; it named an
  action the model could not always take.

### The model understands the new notice

Asked directly, with the notice text quoted and one sentence allowed:

> 这个结果说明 a.txt 自上次读取后没有改动，我之前拿到的全文仍然有效。因此我直接使用会话中已有的内容，不再重复读取；只有确实需要重新读时才传 `offset: 1`。

So the wording is not the problem. It is understood, and it is still rejected
under load.

### And it still costs more

Seven runs per arm on the same `twice` fixture, the before arm at HEAD and the
after arm with the corrected notice enabled (`NEO_REPEAT_READ_NOTICE=1`):

| arm | success | requests | tool bytes | input tokens | notices |
| --- | ---: | ---: | ---: | ---: | ---: |
| before | 7/7 | **6** (5–7) | 25,467 | **52,383** | 8 |
| after | 7/7 | **10** (5–17) | 28,312 | 90,815 | 15 |

The notices fire twice as often, so the new text is reaching the model and being
acted on. The bill moves the same way it did before: requests 6 → 10, input
52k → 91k. The extra round trips are not more reads of the same file:
`read_file` rises from 3–6 to 6–10 **and `grep` from 0–2 to 1–8**. Told it
already holds the file, the model goes looking for a second opinion.

### What that rules out

The first pass could be blamed on a false claim and a bad instruction. Both are
fixed, the model demonstrably understands the replacement, and the cost is
unchanged. What is left is the mechanism itself: **a notice that removes a body
from the next request pays for it in confirmation work**, and on this model that
confirmation costs more than the body.

That also explains why the earlier `once` fixture measured zero: without a second
pass over the file the notice never fires, and where it does fire the model
answers it with a fresh tool call.

## What real sessions say about the frequency

The fifteen task runs above are a small sample of one model on one provider. The
sessions already on this machine answer the frequency question directly: 144
saved sessions, 507 whole-file reads, **164 (32.3%) of them repeats of a path
already read whole and not written since** — exactly the condition the notice
fires on. 17 sessions contain at least one; the worst has 51 of 85 reads.

So the event is common in real work, which is why the mechanism was worth
building. The task-level runs are what say it is not free: the notice trades a
body the transcript already holds for extra round trips, and on a model that
rebuilds its answer from fresh reads, the round trips cost more than the body.

## Conclusion: do not introduce

The pre-registered rule was "任务成功率不降且端到端用量下降才保留；若出现补读导致请求数上升，记录为不引入".

- Success held in both passes: 6/6 and 7/7 on `twice`, 10/10 on `once`.
- End-to-end usage did not fall in either wording: requests 6.5 → 10 (old text)
  and 6 → 10 (corrected text), input 37k → 52k and 52k → 91k.
- The second pass removes the two explanations the first one admitted — a false
  claim about where the text lives, and an instruction the model could not always
  follow — and the cost stays. The wording was understood; it was not obeyed.

The mechanism, the tests, and the reset hooks are kept as the record of the
attempt; the notice path is **not** reached in a default session. `docs/design/token-budget.md`
rule 2 is the reason it stays off: a reduction is justified by a recorded
before/after, and this one does not have it.

### What a later attempt should try instead

The failure is in the follow-up, not the notice. The model, told it already holds
the file, answers by looking for a second opinion — `grep` after `read_file` —
and that confirmation costs more than the body it saved. Silent wording is the
remaining untested variant:

- **Notice the bytes, not the advice.** Return only the line count and "unchanged
  since the earlier read", with no next step at all. The revised text removed one
  instruction; removing the sentence entirely is a different experiment.
- **Suppress only within one turn.** The costly repeats are back-to-back inside a
  single turn. A turn-scoped record is also immune to the compaction question,
  since the transcript cannot be rewritten mid-turn.

Both are narrower than what was measured, and neither is supported by evidence
yet. Either needs the same fixture and the same pre-registered rule.

## Reproducing

```bash
./make-fixture.sh
./build.sh                  # both binaries
./run.sh before r1          # once, default; ./run.sh after r1
./run.sh before t1 twice    # twice
./reduce.sh runs/after.r1 after
```

## Caveats

- One model, one provider. Two wording passes: six runs per arm, then seven per
  arm with the corrected notice. Five runs on `once`. The
  `twice` request counts separate at the median (6.5 vs 10) but one after run
  reached 4, so the sample cannot call it a step change. The direction is
  consistent; the size is not measured.
- **The backend reports no cache figures.** Every run has
  `cache_creation_tokens = 0` and `cache_read_tokens = 0`, so the input column is
  the whole prompt, not the billed part.
- The session-frequency figures are from this machine's `~/.neo/sessions`, which
  is a convenience sample: mostly this repository, mostly one model, and the
  script sources are parsed textually, so the 507 and 164 counts are lower bounds.
- The `once` fixture's decoy notes mention ports in prose, and `grep` finds them,
  which is why the model there often answered without a second whole read.
