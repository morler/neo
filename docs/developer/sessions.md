# Sessions

Neo stores resumable conversations under `~/.neo/sessions/` by default.

## Files

| File | Purpose |
| --- | --- |
| `index.json` | Metadata index used by `neo sessions`. |
| `<session-id>.json` | Full session metadata, transcript, usage, and optional goal, workflow checklist, and file-write summary. |
| `archive/<session-id>/<archive-id>.json` | Verbatim copy of a transcript segment that a later compaction replaced. Private, outside the index. |

Session files are written atomically with a sibling temp file and rename.

## Compaction Archives

An interactive session with a saved session file archives the transcript
segment a compaction is about to replace. The summarizer calls an optional
`BeforeReplace` hook after the summary is usable and the split point is known
to be safe, and before the compacted transcript is accepted; the chat command
supplies the hook, which calls `Store.WriteArchive` for
`archive/<session-id>/<archive-id>.json`. `Store.LoadArchive` reads one
archive back and `Store.ListArchives` returns the refs of one session, oldest
first. The agent loop, headless runs, and subagents have no hook, so their
compaction is unchanged.

A hook failure fails the compaction: the live transcript is left exactly as it
was, no request is sent, the growth floor is not advanced, and the error
reaches the user through the normal turn error. A session save that fails
after the archive was written leaves the archive in place, so the replaced
history is never missing; the session file and the archive then disagree, and
the archive is the record of what the save never captured.

An archive id is `compact_<hex>`, generated per compaction. Nothing in Neo
reads an archive back into a conversation or sends one to a model: locating
one is a local operation through the store.

Each file records a format `version`, the session and archive id it belongs
to, a creation time, the messages, and a `messages_sha256` digest. Loading
verifies the recorded location, the version, and the digest first, so a
truncated, edited, or moved file fails with `ErrArchiveCorrupt` instead of
returning altered history. A file written by a newer format version is refused
rather than guessed at. An archive id is never reused for different content:
writing the same messages again returns the stored ref without touching the
file, and different messages fail with `ErrArchiveConflict`. Session and
archive ids accept ASCII letters, digits, `-`, and `_` only, so neither can
name a path outside the archive directory.

- **Disk use.** An archive holds the replaced segment verbatim, so its size
  tracks what was removed from the transcript, including inline images. A
  session that compacts repeatedly accumulates one file per compaction and
  keeps them all. `ArchiveRef.Bytes` reports each file's size; there is no
  size cap or automatic pruning in this layer.
- **Sensitive content.** Archives contain the same unredacted text, file
  contents, tool results, and images as the transcript they came from. They
  are written atomically with mode `0600` under `0700` directories, like the
  auth store. Nothing uploads them, and they are not part of the session index:
  `neo sessions`, `neo sessions search`, and `/sessions` never read them.
- **Deletion.** Deleting a session's `<session-id>.json` file leaves its
  archives in place, and deleting `archive/<session-id>/` leaves the session
  loadable. Removing the `archive` directory removes every archive at once;
  nothing in Neo deletes archives on its own.

Archives preserve roles, order, text, tool call ids and results, images, and
opaque provider blocks. Two details follow from JSON encoding rather than from
the archive format: an opaque `raw` block comes back re-indented, and an empty
tool input map comes back as nil.

## Resume Surfaces

- `neo sessions` lists saved sessions from the shell.
- `neo sessions search <query>` searches saved transcript text locally and prints matching session metadata plus a short excerpt.
- `neo resume <id>` resumes a session from the shell and restores its saved cwd before tools are created.
- `/sessions` inside the TUI lists saved sessions in the shared picker and switches to one.

`/sessions` saves the running session, checks that the chosen one still loads,
and then exits the TUI; the caller re-enters it on the target, so a switch is
exactly `neo resume <id>` under the hood. Nothing is rebuilt in place, which is
why a failure anywhere in that sequence leaves the running conversation as it
was. The TUI still does not import this package: the caller supplies the list
and the loadability check, and the chosen ID travels back as a string.

Resume restores the session's saved provider and model when that provider's credential is still available. Otherwise Neo warns and continues with the configured default backend. Provider adapters ignore opaque history blocks they cannot safely replay, so the transcript remains usable after a backend switch.

## Fork and Export

`neo fork <id>` makes a new session file and index entry from the saved
transcript, aggregate usage, and backend metadata. It leaves the source alone
and does not carry over goals, workflow state, file-write summaries, or archives.
`--at` counts user turns in the saved transcript from 1, not in archived
history. New saves record cumulative usage at each saved turn boundary. A fork
at an earlier turn uses the exact checkpoint and keeps only the transcript
through that turn. Compaction invalidates checkpoints for the rewritten prefix;
new checkpoints apply to the new transcript. Legacy turns and retained turns
without a checkpoint cannot be forked individually. Missing checkpoints and
out-of-range turns fail explicitly; the final turn always uses saved aggregate
usage.

`neo export <id>` prints Markdown with the title, timestamps, backend, dialogue,
and tool names and result statuses. It omits tool arguments, result bodies,
images, and opaque provider blocks. Dialogue is not redacted; review the output
before sharing it. Neither command reads compaction archives.

## Provider-Specific History

Neo persists provider-neutral text, images, tool calls, and tool results alongside
opaque `raw` data that some providers require for a same-provider continuation.
Opaque data is owned by its destination adapter and is never assumed to be
portable:

- Anthropic rebuilds supported content blocks without any opaque replay data.
- OpenAI only replays Responses API reasoning items with the required ID and
  encrypted content. An optional summary must be an array. Incomplete,
  malformed, and non-reasoning raw items are ignored.
- Gemini only replays raw parts that decode as Gemini thought metadata or the
  matching Gemini function call.

Dropping incompatible raw data does not remove the provider-neutral content, so
text and tool history remains available when a session falls back to a different
backend.

## Metadata

| Field | Meaning |
| --- | --- |
| `id` | Session identifier, generated as `sess_<hex>` when absent. |
| `title` | Derived from the first non-empty user text if not set. |
| `cwd` | Working directory captured for resume. |
| `model` | Model used by the session. |
| `provider` | Stable configuration provider ID used by the session. Adapter-specific names are normalized, so both OpenAI API-key and subscription sessions store `openai`. Legacy `openai-codex` values are accepted as `openai` when resuming. |
| `openai_auth` | OpenAI transport used by the session: `api_key` or `subscription`. Neo restores a saved OpenAI model only when this matches current configuration. Legacy `openai` metadata is treated as API-key auth, while legacy `openai-codex` metadata is treated as subscription auth. |
| `created_at` | UTC creation timestamp. |
| `updated_at` | UTC update timestamp. |
| `workflow` (top level) | Optional saved checklist; not part of the metadata index. |

## Usage

Session files store aggregate token usage alongside the transcript:

| Field | Meaning |
| --- | --- |
| `input_tokens` | Tokens sent to the provider. |
| `output_tokens` | Tokens generated by the provider. |
| `cache_creation_tokens` | Prompt-cache tokens written by providers that report them. |
| `cache_read_tokens` | Prompt-cache tokens read by providers that report them. |

The aggregate includes usage returned by normal answer calls and
context-compaction calls. A compaction response is counted even when its summary
is unusable and the turn fails, because the provider call still occurred.
Provider failures that return no response have no reported usage to add.

Older session files without `usage` load as zero usage. Resumed
sessions continue accumulating from the saved totals. Clearing a transcript also
clears the saved usage and conversation-scoped TUI activity for that session,
including the workflow checklist, and drops the active goal. A goal without its
evidence would keep Neo working on an empty conversation. The cleared goal is
reported in the transcript, and
`/goal pause` is the command for keeping a goal without continuing it.
The selected backend, working directory, skills, and presentation
settings remain active for the new conversation.

## Goal

A session may carry one optional top-level `goal` object. It holds the state of
`/goal`: the objective, its status, the attempt budget, the blocked audit, and
the last recorded reason. It is written with the transcript in the same atomic
write, so the two never disagree on disk.

| Field | Meaning |
| --- | --- |
| `id` | Goal identifier (`goal_<hex>`). Replaced goals get a new one, which is how a stale tool update is rejected. |
| `objective` | The user's goal text, verbatim. |
| `contract` | `outcome`, `verification`, `constraints`, `boundaries`, and `stop_when` rules restated to the model on continuation turns. |
| `status` | `active`, `paused`, `complete`, `blocked`, `budget_limited`, or `usage_limited`. |
| `attempts` | `used` and `max` automatic continuation turns. The initial `/goal` turn is not counted. |
| `blocked` | Audit of the repeated blocker: `signature`, `count`, and `last_reason`. |
| `last_reason` | The most recent completion evidence, blocker, or pause reason. |
| `created_at`, `updated_at` | UTC timestamps for the goal, not the session. |

The goal is saved when it is created (before the first turn is sent) and again
after every turn and every user-visible transition. Clearing it removes the key
entirely rather than writing `null`, so a session without a goal is
indistinguishable from one saved before `/goal` existed.

Sessions saved before `/goal` existed have no `goal` field and load with no
goal. An empty `{}` goal object is treated as absent; a record with an ID but
invalid fields is kept for the goal manager to validate and report on resume
rather than silently discarded. Goal text never affects the session title or
local search excerpts.

## Workflow Checklist

The most recent checklist is saved in the same atomic write as the transcript
and is restored at the end of the transcript when resuming or switching
sessions. Its title, item order, statuses, and detail text are preserved.
Starting another turn still detaches the previous checklist from live tool
activity; it remains the last saved checklist until replaced or cleared.

The top-level `workflow` object is optional and independent of `goal`. Older
sessions without it show no checklist. `/clear` removes both objects from the
next session save. The restored checklist does not change the system prompt;
unfinished items are only included on [goal continuation turns](goals.md#workflow-context).

## File Writes

The optional top-level `file_edits` array holds the per-path, per-actor counts
and timestamps for [the `/diff` command](cli.md#session-file-edits-diff). It
contains no file content, is not part of the session index, and is not sent
to the model. Older sessions without the field have no recorded writes;
`/clear` removes the journal from the next save.

## Visible Prompt Text

User messages may store `display_text` when Neo sends expanded
skill instructions to the model. Transcript replay, session titles, and local
search use this visible value, while provider adapters continue using the full
text content. Older messages without `display_text` behave as before.
