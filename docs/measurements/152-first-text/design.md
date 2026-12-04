# #152: Design note — visible assistant text streaming

**Status: proposal only.** The [measurement](README.md) crosses the design
threshold but does not establish that streaming makes Neo's first visible
output faster on real projects. Test a narrow, paired TUI prototype before
proposing a default. Start with one supported transport and ordinary assistant
text. Keep headless JSON, compaction, subagents and unsupported adapters on the
existing buffered completion path. Do not expose reasoning deltas.

## Responsibilities

1. **Provider adapter:** keep the existing complete-response contract as the
   fallback. A future optional streaming capability would produce only visible
   text fragments for display, and still return the assembled response with
   stop reason, tool calls, opaque replay blocks and normalized usage. Reuse
   request builders; assemble fragmented tool input internally and never
   execute a partial call. Require a valid terminal event.
2. **Agent:** forward provisional fragments for the active request only. Do not
   append fragments to the transcript or treat them as tool approvals. Only
   the complete validated response goes through the existing commit and tool
   dispatch path. Usage is counted once for returned responses, not per delta.
3. **TUI:** maintain one provisional answer for the active request; coalesce
   redraws instead of repainting per fragment. Replace it with the normal final
   answer, not a duplicate. Cancel, session reset and late events must not
   attach fragments to a different request or conversation. Do not persist
   the provisional answer in saved sessions.

## Prefix and retries

- Stream selection is transport metadata. Reuse the same ordered system
  blocks, tool schemas and messages; do not add stream text, timestamps, or
  UI state to the prompt. Preserve cache breakpoint placement and routing
  keys. Keep the fixed prompt-floor tests and add wire fixtures that compare
  cache-relevant bytes and order across the two paths. Provider recognition of
  an unchanged prefix is not proof of a cache hit.
- Before the first visible fragment, retain existing retry policy for eligible
  failures and discard any buffered partial data on retry. After visible text
  escapes, do not silently retry or append a replacement stream to it. Mark
  the provisional answer incomplete; allow an explicit user retry. A broken
  stream never commits an incomplete answer or dispatches partial calls.
- Keep connection/header and idle-read deadlines separate. A valid stream may
  take longer than one read window but must keep progressing; cancellation
  closes the body and suppresses late fragments. Missing usage on interrupted
  attempts remains unreported, not an inferred zero-cost request.

A paired follow-up should compare time to first rendered text, final-answer
latency, tool pairing, usage and cache behavior under ordinary completion and
mid-stream failure. Ship no change unless that comparison shows a meaningful
interactive gain without weakening transcript or retry guarantees.
