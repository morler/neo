# Tools

Neo exposes a small built-in tool surface to the model.

| Tool | Surface | Description |
| --- | --- | --- |
| `agent` | Interactive chat | Spawn a fresh subagent with a self-contained prompt. `mode: "work"` is writable and serial; `mode: "inspect"` is read-only and parallel-safe. |
| `decide` | Chat and headless, opt-in | Send a batch of named choice, noul, or score questions to the configured decision API. |
| `bash` | Chat and headless | Run a shell command via `/bin/bash -c`. Returns bounded combined stdout and stderr, retaining the start and end when truncated. Optional `timeout` in seconds. |
| `edit_file` | Chat and headless | Replace exactly one occurrence of `old_string` with `new_string`. Fails if the old text is missing, appears more than once, or the file changed since the agent last read it. `old_string` matches the file's raw text, so the line-number gutter `read_file` adds must be stripped first. |
| `glob` | Chat and headless | List workspace files matching a glob pattern, honouring `.gitignore`. Supports `**` for recursive matches. Returns one path per line. |
| `goal` | Interactive chat | Read or finish the session's standing goal. `action: "get"` reports the goal id, objective, status, attempt budget, and stopping rules; `complete` and `blocked` need that goal id plus a reason. The tool cannot pause, resume, clear, or change the budget. |
| `grep` | Chat and headless | Search the workspace with a regular expression, honouring `.gitignore`. Returns matching lines as `path:line:text`. |
| `read_file` | Chat and headless | Read a file from disk, prefixing each line with its 1-indexed number and a tab so the numbers match what `grep` reports. Returns up to `tools.MaxOutputBytes` (64 KiB); use `offset` and `limit` to page through larger files. A larger window returns its first page plus a `retry with offset=N, limit=M` marker naming the line that did not fit. Pass `raw: true` to omit the gutter and get the file's own text, which is what `edit_file` matches, so a script can read and edit in one call without stripping line numbers by hand. |
| `script` | Default surface | Run JavaScript that can call a whitelisted tool set, returning its last expression's value. On the code-mode surface (the default) it is how every file and command action happens: globals include `run(argv, timeoutSeconds)` for programs, `console`/`print`, and one interpreter kept for the session so `globalThis.x = …` survives between calls, while local declarations stay per call. `run` returns `{stdout, stderr, code}` and a non-zero code is data, not an error. On the classic surface it is the opt-in batch tool without `run()`. The file-tool whitelist is `read_file`, `grep`, `glob`, `write_file`, `edit_file`; the main agent can also reach `tools.decide` when a decision model is configured. `bash` is never included and there is no `import`. A bare string argument binds to the tool's one required field, so `glob(\"*\")` works as well as `glob({pattern: \"*\"})`. Each scripted call passes the same approval matcher a top-level call would. |
| `workflow` | Interactive chat | Create or update the visible workflow checklist. Neo attaches the coordinator's tool activity, and the activity of any child whose parent `agent` call is still running, to the active item automatically. A child that finishes or fails replaces that detail with `Subagent finished` or `Subagent failed`. Set an item's optional `requires_evidence` at creation (default `false`) to require a successful `run()` or `bash` command (exit 0), or a successful `write_file` or `edit_file`, in the same user turn before `complete`. Without evidence, `complete` leaves the status unchanged and returns `ok: false` with a `next` instruction. Evidence is not saved with the session. |
| `write_file` | Chat and headless | Write content to a file, creating parent directories. Overwrites the file if it exists. |

The default surface is **code mode**: the model acts by writing code in the
`script` tool, which carries `run()` for programs, a console, and one interpreter
per session, and keeps `agent`, `goal` and `workflow` because those coordinate
rather than act. `features.codemode: classic` restores the separate per-action
tools in the table above. The optional `decide` tool is registered separately
on both surfaces and stays available when `script` is off.

Process execution loses its confirmation hook in either surface: `tool_approvals`
can match `bash` but cannot see inside `run()`, which is the same position
`permissions.md` takes — the environment contains, the prompt only reminds.

Independent inspect calls issued in one model response can run concurrently.
Inspect children receive only `read_file`, `grep`, and `glob`. Work-mode children
also receive `script` when the session has it enabled (`features.script`,
`--script`, or `/codemode on`), so delegated file work can batch dependent steps
the way the coordinator can; inspect children never do, because their whitelist
is read-only by construction and a script reaches `write_file` through the same
globals.

The setting covers children, not only the coordinator. In code mode the script
tool is a work child's whole surface, so `features.script: false` leaves it with
nothing to call and the run is refused with a message naming the key and the two
ways out, rather than returning a report on work nothing was done on. Inspect
children are unaffected: their read-only tools never depended on code execution.
In classic mode the setting only removes the opt-in page tool, because `bash` is
how a classic child acts. A child's script shares the file tools a later edit consults, so a read
inside a script counts as the child having seen the file.

Both sides of a script are observable. Every file-tool, `decide`, and `run()`
call reports a start before it executes and a completion after, keyed by
`<parent>#<n>` with one counter per script, so the coordinator's receipt rows and
a delegated child's workflow detail both show what is running rather than only
that the script was called.

A call to a tool the session does not hold fails with the names it does hold:
`unknown tool: bash; this session has: glob, grep, read_file`. The list comes
from the running registry, not the built-in set, because a filtered registry is
exactly when the difference matters. An inspect child's error adds one sentence
saying it has no shell and where the action belongs. `agent.Config.UnknownToolNote`
carries that sentence, so the text appears only on the failure path and never
counts toward the fixed prompt floor. Without it a child retried `bash` with new
arguments until its wall-clock budget expired, and the coordinator saw only a
timeout (#127).

The `agent` tool's `mode` description names the same boundary before a call is
made: `work` has a shell, `inspect` does not. Delegating a test run or a diff to
an inspect child cannot succeed, and the coordinator is the only party that can
choose otherwise. The sentence is in the schema rather than the delegation prompt
section because the script floor had 46 bytes of headroom, and the same
sentence in the tool description cost 144 and pushed that floor to 10,098
against its 10,000 budget.

## Decision model tool

When [enabled](config.md#decision-models), `decide` is available to the main
agent in chat and `neo run`, in both classic and code mode. When `script` is
also enabled, JavaScript in the main agent can call the same tool as
`tools.decide({state, questions})`. Neither entry point is available to
subagents. Each call sends only the supplied `state` (text or a
JSON object) and `questions` to the configured endpoint, plus the configured
model ID and an authentication header. Neo does not automatically attach the
conversation, repository contents, or environment. Include only the data the
service needs.

Each question needs a unique `name` and nonblank `instructions` (text or
structured JSON). A batch can mix question types; it sends a single request
and returns one `answers` object keyed by question name.

| `type` | Question fields | Answer fields |
| --- | --- | --- |
| `choice` | `choices`: 2–255 unique string `value` / `description` pairs; or `criteria`: an option-to-description object. | `type`, `choice`, and upstream `confidence` in [0, 1]. |
| `noul` | Optional `criteria` object with `true` and/or `false` descriptions (System One only). | `type` and `noul`, the probability that the proposition is true, in [0, 1]. No separate confidence. |
| `score` | `criteria`: 2–10 ordered level descriptions, lowest first. | `type`, fractional `score` (from 0 through the last level index), `confidence`, `legend`, and `probabilities`. The latter two are keyed by string indices (`"0"`, `"1"`, …). |

For compatibility, an omitted `type` still takes the `choices` array and
returns only `choice` and `confidence`, even in a mixed batch. Explicit
`choice` takes exactly one of `choices` or `criteria`. For System One,
instructions and criteria descriptions can be strings, objects, or arrays,
and Choice/Noul descriptions may also be `null`. OpenAI maps `noul` to its
native `predicate` and JSON-object instructions to an `input_json` part. It
does not accept Noul criteria, array instructions, structured Choice
descriptions, or structured Score levels through this tool. Unsupported
inputs reject the whole batch before a request is made; see the
[provider matrix](config.md#decision-models).

Score is the upstream probability-weighted level index, not the nearest
level or a percentage. Neo does not invent scores, confidence, or
probabilities; thresholds and branching belong to the caller. Do not compare
confidence values across backends directly.

Missing credentials, network failures, and invalid or incomplete answers are
tool errors. Neo does not retry, follow redirects, or fall back to the chat
model. Requests and responses are capped at 1 MiB each, and the tool result is
capped at 64 KiB. Each request has a 10-second timeout and stops earlier if
the caller cancels or has an earlier deadline.

In a script, `tools.decide` is synchronous: it returns a JSON string and throws
on failure. In chat, `tool_approvals: [decide]` applies to both direct and script
calls; denial prevents the request and appears as a failed script sub-call.
`neo run` has no interactive approval. This mixed-batch script works with
all three providers:

```js
const { answers } = JSON.parse(tools.decide({
  state: { ticket: "Please refund the duplicate charge." },
  questions: [
    {name: "intent", type: "choice", instructions: "What action does `ticket` request?",
     criteria: {refund: "Return money already charged", other: "Another action"}},
    {name: "ambiguous", type: "noul",
     instructions: {question: "Does `ticket` imply competing primary requests?"}},
    {name: "urgency", type: "score", instructions: "How urgent is `ticket`?",
     criteria: ["Can wait", "Needs attention today", "Needs immediate attention"]},
  ],
}));
({ intent: answers.intent.choice, ambiguous: answers.ambiguous.noul,
   urgency: answers.urgency.score })
```

Optional smoke test: with the selected provider's key exported and chat set up,
run this synthetic example. It makes a paid request if the endpoint charges.

```sh
neo run 'Call decide with state "The fruit is a pear." and one question named is_pear. Ask whether the fruit is a pear, with choices yes (it is a pear) and no (it is not a pear). Print the tool result.'
```

## Goal ownership

The `goal` tool is always registered in interactive chat, even in a session with
no goal, so the model's tool list never changes mid-conversation. Its results are
JSON with `ok`, and failures caused by goal state — no goal, a stale
`goal_id`, a terminal status, a blocked report below the audit threshold — are
`ok: false` results with a `next` instruction rather than Go errors. Missing or
malformed input is a tool error, like every other tool.

The model may only read the goal and request `complete` or `blocked`. `active`,
`paused`, `budget_limited`, and `cleared` belong to the user and the idle
scheduler, so the tool has no action that could resume, pause, clear, or spend
budget. `complete` requires a reason naming the evidence; `blocked` requires the
same blocker to recur past the audit threshold (`internal/goal`).

`neo run` does not register the tool: headless runs take no interactive control
input, and a goal they could not continue would only be dead state.

```json
{"ok": true, "action": "get", "goal_id": "goal_1a2b", "status": "active",
 "attempts": {"used": 1, "max": 20}, "stop_when": ["…"]}
{"ok": false, "action": "blocked", "error": "the same blocker has been reported 1 of 2 times",
 "next": "Keep working. Report the same blocker again only if it still applies after another real attempt."}
```

## A panicking tool call

A tool's `Run` is called in one place, `runToolSafely`, which recovers a panic
and turns it into a failed call: the result is `isError: true`, names the tool
and the panic value, and says the fault is Neo's rather than the model's. The
stack goes to `NEO_LOG` (`"msg":"tool panic"`) and never into the tool result,
where it would spend context and show local paths the model cannot use.

The boundary matters most on the parallel path: `runGroup` runs each call in its
own goroutine, and an unrecovered panic there ends the process without unwinding
anything else, so an unsaved session and a running subagent would go with it. The
serial path has the same defect with a shorter fuse: the panic reaches the TUI
event loop or the headless loop. Tools therefore do not each write their own
`recover`; one tool's bug fails that one call, and the turn continues.

## Output size

`tools.MaxOutputBytes` (64 KiB, roughly 16k tokens) is the single limit on what
one tool call contributes to the transcript. `bash` truncates its own output
head-and-tail at that size so a failing command's trailing error survives;
`read_file` returns the first page that fits and names where to resume, refusing only when no complete line fits; the agent applies the
same cap as a backstop for any tool that does not bound itself. A single line
longer than the limit cannot be read by `read_file`, since pagination cuts on
line boundaries; use `bash` for that.

When a `bash` or `script` result exceeds the cap in a session with a private
directory, Neo writes the complete output under that session's `tool-outputs/`
directory and appends `Full output saved to <path>` to the preview. The file is
named by a SHA-256 digest, stored with `0600` permissions, verified on reuse,
and shared when two outputs are identical. Identical output from a headless run
shares one per-run directory. Read the file with `read_file` only when the
preview is insufficient, and use `offset`/`limit` to take the range you need.
Without a session directory the older rerun-only marker is kept.

## Script error hints

`script` reports the failure class (`script has a syntax error`, `script threw`,
`script stopped`, `script exceeded its memory limit`) and then, only where the
source confirms the cause, one sentence saying what to write instead:

- A syntax error whose source contains `await` gets the synchronous rewrite,
  because the engine reports `await 1` as `Unexpected number` and that says
  nothing about scripts being synchronous.
- A `script threw` whose message is `edit_file` rejecting `old_string not found`
  gets the line-number gutter note: `read_file` prefixes each line with its
  number and a tab, while `edit_file` matches raw text.

The hints are deliberately narrow. A hint attached to the wrong cause sends the
model after a bug that is not in the file, which costs more than the silence it
replaced, so a plain syntax error or an unrelated throw stays unadorned. They
cost bytes only on the failure path, so `TestFixedPromptFloorBudget` and
`TestScriptFloorBudget` do not move when one is added.

## Command timeouts

`bash` kills a command that outruns its deadline, along with its process group,
and returns an error naming the duration. The host sets the default
(`tools.DefaultBashTimeout`, 2 minutes; the chat host gives subagents 5). The
model can pass `timeout` in seconds to change it for a single call — usually to
raise it for a cold build or a full test suite — up to `tools.MaxBashTimeout`
(10 minutes), or the host default if that is longer, so asking for more time
never yields less than saying nothing.

`run()` on the code-mode surface takes its timeout the same way and with the
same limits. Its second argument is a number of seconds, but the object spelling
`run(["prog", "arg"], {timeout: 10})` is accepted too: every other global in a
script takes a named-argument object, so it is the shape a model writes first,
and it can only mean the timeout. `timeoutSeconds` is accepted as the same key
and loses to `timeout` when both are present, so the spellings #130 and #153
established keep working. An empty options object, `run(["prog", "arg"], {})`,
is equivalent to omitting the second argument: it uses the default working
directory and timeout (#157). A non-empty object with neither a usable timeout
nor a valid `cwd` reports an error that shows the accepted timeout forms and
names any unknown keys.

That object also takes `cwd`, so a script can start one program somewhere other
than the session's directory: `run(["git", "status"], {cwd: "/some/checkout"})`.
The key is read, not ignored, because ignoring it would run the command in a
directory the caller did not choose. A relative `cwd` resolves against the
script's working directory, the same rule the file tools use for a path, and an
absolute one is taken as written. A `cwd` that is not a string is reported as a
`cwd` error rather than as a timeout error, and an object that names either key
is accepted without the other, so `run(["ls"], {cwd: "."})` runs with the default
timeout.

A request above the ceiling is clamped rather than rejected, so an over-eager
number still runs the command instead of wasting a turn. A value that is not a
positive number is an error, as is one too small to survive the conversion to a
duration: falling back to the default would kill the long command anyway, with a
message that never mentions the ignored argument, and a zero deadline would
cancel the command before it started.

The command's own deadline is not the only one it can hit. `neo run` bounds the
whole session (10 minutes by default, `--timeout` to change it), and when that
expires first the error says so rather than blaming the requested timeout. It
also means a `timeout` near the ceiling is only reachable in interactive chat or
with a raised headless budget. Which deadline fired is read when the command is
stopped, not after it is reaped, so a slow reap that outlasts the run budget
still reports the command's own timeout.

## Stale edits

`read_file` records each file's modification time and size. `edit_file` refuses
when they no longer match and tells the model to read the file again, which
catches a change the model could not observe: the user saving in an editor, a
`git checkout`, or a concurrent `work`-mode subagent. A file the agent has never
read is not stale and edits normally — the guard is for invisible changes, not
for model error. `write_file` and `edit_file` re-record after writing so the
agent's own writes are never mistaken for external ones.

`tools.NewFileTools` constructs `read_file`, `write_file`, and `edit_file`
sharing one record. Build a fresh set per agent so a subagent's reads never
satisfy the coordinator's edits. The check is a stat comparison, not a lock: a
writer racing between the check and the write still wins.

## Search

`grep` and `glob` shell out to [ripgrep](https://github.com/BurntSushi/ripgrep),
which honours `.gitignore`, skips binaries, and is far faster than a hand-rolled
walk. `--no-require-git` is passed so ignore rules apply whether or not the
workspace is a git checkout.

Hidden files are searched (`--hidden`), because `.github/workflows` and the like
are ordinary project files; `.git/` is excluded explicitly, since
`--no-require-git` turns off ripgrep's own handling of it.

That exclusion is passed **after** `glob`'s own pattern, not before it. Ripgrep
lets a later `--glob` override an earlier one, so with the exclusion first a
broad pattern replaced it: `glob("*")`, `glob("**")`, `glob("**/*")`,
`glob("*.*")` and `glob("**/**")` each listed `.git/HEAD`, `.git/config`, and
the object files under `.git/objects`. Putting the exclusion last makes it the
final word. `grep` passes no pattern glob and appends the same exclusion for
symmetry.

A `--glob` still overrides `.gitignore`, which is ripgrep's rule and predates
this ordering: `glob("*")` lists a directory that `.gitignore` ignores, while
`glob("**/*.go")` does not. `TestGlob_BroadPatternsStillListProjectFiles`
records that difference rather than pretending it away.

Output is read incrementally and ripgrep is stopped once `max_matches` lines
have been collected. A broad pattern over a large workspace can produce far more
than will ever be returned, and buffering it first would let a model-chosen
pattern decide how much memory Neo uses. The consequence is that truncation is
reported without a total: counting the rest means reading it.

`max_matches` bounds output lines, not matches. With `context_lines` set, the
context counts toward it.

A single output line longer than `MaxOutputBytes` is an error, not a short
result. `bufio.Scanner` stops permanently at its buffer cap, so a minified
bundle, a lock file, or any generated file with one very long line would end
the scan mid-stream; the lines after it were never read, and reporting the
survivors would let a match on or after that line come back as `no matches`.
Both tools therefore fail with `grep: a result line exceeded the 64 KiB limit;
narrow the pattern` (or the same message naming `glob`). The scan error is
returned rather than the partial output because a truncated answer to a search
looks exactly like a complete one.

If `rg` is not on `PATH`, both tools return an error naming the missing
dependency. It deliberately does not tell the model to use `bash`: the
coordinator will reach for it anyway, and an inspect subagent has no shell, so
suggesting one would only waste a turn. Inspect subagents therefore lose search
entirely on a machine without ripgrep and will say so.

There is no Go fallback: a second implementation would mean two sets of ignore
rules and two output shapes. `neo doctor` reports ripgrep as a warning, not a
failure, for the same reason.

They stay separate tools rather than folding into `bash` because they are
classified parallel-safe, which `bash` cannot be without interpreting shell
commands, and because inspect-mode subagents need read-only search without a
shell.

Search applies no path confinement of its own, matching `read_file`,
`write_file`, and `edit_file`. The sandbox is the boundary.

Cancelling a search kills the ripgrep process and returns an error with no
partial output.

## Execution and confirmations

Neo relies on its VM or sandbox for security boundaries. Interactive users can
set `tool_approvals` to confirm exact tool names or Bash command prefixes. The
list is empty by default and is not applied to headless or child agents.

## Repeated Calls

A model that keeps issuing the same call with the same arguments wastes a full
provider request and a full tool execution each turn. The agent counts calls by
tool name plus a hash of their arguments, within one user turn only, and acts on
the count:

| Identical call number | Behavior |
| --- | --- |
| 3, 5, 8 | The tool runs, and a short `<system-reminder>` is appended after its result. |
| 12 | The tool does not run. The turn ends with an error naming the tool and the count. |

The reminder is appended at the end of the conversation. It never touches the
system prompt, the tool definitions, or earlier messages, so the cached prefix
stays byte-identical (see [Prompt caching](prompt-caching.md)). The counts reset
at the start of every user turn, because the same call in a later turn is not a
loop. State-changing tools such as `workflow` and `goal` are counted like any
other: they cost a request and a turn too.

This is not a replacement for `MaxTurns` (500). `MaxTurns` is the outer safety
valve for a loop that keeps changing shape; this guard is the inner one for a
loop that repeats the same call and can be named. A turn stopped here reports
`repeated tool call` and records the refusal in the transcript as a failed tool
result, so it is distinguishable from a cancellation.

## Truncation

Every tool result is bounded by `MaxOutputBytes` (64 KiB, roughly 16k tokens).
Two tools say what to do when a result hits the cap, and the wording matters
because a model will copy it:

- `read_file`, reading with the line-number gutter, returns the page that fit
  and appends `[read_file: first page only; retry with offset=N, limit=M]`. The
  page holds only complete lines, so the buffered evidence is usable immediately
  and no line is skipped: `N` is the first line that did not fit. `M` is the
  caller's own limit when it set one, or half the number of lines that overflowed,
  so a suggested call is known to fit. The marker is charged to the same 64 KiB
  budget as the page. When not even one complete line fits — a single line longer
  than the cap — the call fails instead, with `read_file: selection exceeds the
  byte cap; retry with offset=N, limit=M`; retrying at that offset cannot help,
  so `bash` is the way to read such a line. `raw: true` keeps the failing form
  unchanged, because a partial raw page would break the `edit_file` match.
- `bash` keeps its head-and-tail marker (`omitted N bytes; showing first A and
  last B bytes`) and adds what to change in the command: `| tail -n 200` or
  `| grep pattern`. It cannot suggest a different call because the output is
  already gone by the time truncation happens.

`grep` and `glob` have their own `max_matches` limits and are not affected.
