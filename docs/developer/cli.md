# CLI

## Commands

| Command | Description |
| --- | --- |
| `neo` | Open interactive chat mode. |
| `neo chat` | Open interactive chat mode explicitly. |
| `neo run [options] <prompt>` | Run one headless prompt and exit without session persistence. |
| `neo agents` | List discovered agent prompts and where each came from. |
| `neo sessions` | List saved chat sessions. |
| `neo doctor` | Check local config, credentials, sessions, git, and workspace readiness. |
| `neo sessions search <query>` | Search saved session transcripts locally. |
| `neo resume <id>` | Resume a saved chat session. |
| `neo fork <id> [--at <turn>]` | Fork a saved transcript at its end or at a saved turn checkpoint; prints the new ID as one plain-text line. |
| `neo export <id>` | Write the saved transcript as Markdown to stdout. |
| `neo login` | Log in to an OpenAI ChatGPT/Codex subscription with device-code auth. |
| `neo logout` | Remove stored OpenAI subscription credentials. |
| `neo version` | Print the build-time Neo version. Also available as `neo -v` and `neo --version`. |
| `neo help` | Print usage. |

## Global flags

| Flag | Description |
| --- | --- |
| `--agent <name>` | Replace the built-in system prompt with `<name>.md` from `~/.neo/agents/` or `.neo/agents/`. Accepted anywhere in the arguments, before or after a subcommand, and in `--agent=name` or `--agent name` form. |
| `--effort <value>` | Set the reasoning effort for this process: `low`, `medium`, `high`, or a token budget where the backend takes one. Accepted in `--effort=value` or `--effort value` form, before or after a subcommand, and for both `neo` and `neo run`. |

`--agent` is extracted before subcommand dispatch, so it works with `neo`,
`neo chat`, `neo run`, and `neo resume`. An unknown name exits non-zero and
lists what exists rather than falling back to the coding prompt. Sessions record
the agent they were started with, so `neo resume` keeps it unless a different
`--agent` is given.

`--effort` lasts for the process only and never rewrites the config file:
a one-off run cannot change what the next `neo` starts with. `/effort` overrides
the active session and saves the global default. To save a choice for one model,
use [`model_settings`](config.md#reasoning-effort) in the config.
Because the accepted vocabulary belongs to the backend, the value is passed
through rather than checked against a list. Backends that take a token budget
instead of a word (Anthropic, Gemini) map the names `low`/`medium`/`high` and
accept a bare integer; a value they cannot express is reported as an error
instead of being silently dropped. Neo does not validate the value at startup,
so a word `neo run` cannot express is reported when the first request is built.

## Environment

- `ANTHROPIC_API_KEY` is required when `provider: anthropic`.
- `OPENAI_API_KEY` is required when `provider: openai` uses `openai_auth: api_key`.
- `OPENROUTER_API_KEY` is required when `provider: openrouter`.
- `GOOGLE_API_KEY` is required when `provider: google`.
- A custom provider declared under `providers:` reads the variable named by its `api_key_env`, or none when that key is omitted.
- `openai_auth: subscription` uses stored ChatGPT/Codex device-code credentials created by `neo login` instead of an API key.

## Runtime Notes

- `neo` with no subcommand defaults to chat.
- `neo run` executes one prompt without opening the TUI, prints the final answer, and exits. It is intended for scripts and eval harnesses.
- `neo run` applies a `10m` timeout, does not create or update sessions, and supports `--json` for a machine-readable summary containing elapsed time and tool counts. The summary also carries `requests`, the provider calls the run actually made, and `usage` with the same `input_tokens`, `cache_creation_tokens`, `cache_read_tokens`, and `output_tokens` figures a saved session records. `requests` counts chat-model calls, including compaction summaries, and `usage` sums their reported token usage. A `decide` call counts as a tool call, not a chat-model request, and its upstream usage is not included. Both fields are always present, including on a failed run. The summary also carries `effort` when one was set, since the flag lasts only for the process and the summary is the only record of what the run asked for.
- Headless runs use the configured coding surface and, when enabled, the [`decide` tool](tools.md#decision-model-tool). They do not use interactive `tool_approvals`. Run Neo inside a VM or sandbox that provides the required filesystem, process, network, and credential boundaries.
- An interactive approval prompt shows what the call would change: `write_file` and `edit_file` show the path and a summary of the change (truncated previews say how many lines were left out), and `bash` shows the command verbatim. `a` remembers approval for the rest of the session: Bash matches the same command, file tools match the same tool and path, and other tools match the same tool and arguments. This is in memory only; restarting Neo clears it. See [Sandbox and Tool Approvals](guides/permissions.md).
- The removed `--permission` option returns migration guidance instead of being silently accepted.
- `neo run` accepts prompt text as arguments. Piped stdin is the prompt when no argument is given (`cat prompt.md | neo run --json`), and is prepended to the arguments when one of them is `-` (`git diff | neo run "Review this diff" -`). stdin is not read otherwise, so a harness that holds an idle pipe open cannot block the run.
- `neo doctor` is local-first: it checks config, required credential presence, session store access, git availability, and whether the current directory is a git workspace without calling providers or printing secrets. It shows the effective [subagent limits](config.md#subagent-budget) and does not test the decision endpoint. A custom provider reports `pass` when its endpoint needs no key, and names the missing variable otherwise.
- The interactive `@` file picker indexes files under Neo's effective startup working directory and inserts paths relative to that directory. A token that starts with `/` or walks up with `..` is completed from disk instead of from that index, one segment per `/`, so `@../`, `@../../` and `@/etc/` list the directory they name. Inserted paths stay relative to the working directory, which is what a tool call resolves against.
- The OpenRouter and custom-provider model catalogues are fetched lazily when `/model` is opened (`GET <endpoint>/models` for a custom backend). Startup uses the provider default or static list, so a slow or offline catalogue request cannot delay the first frame.
- `/goal <objective>` sets the session's standing goal and starts the first turn; `/goal status`, `/goal pause`, `/goal resume`, and `/goal clear` manage it. See [Goals](goals.md).
- `/usage` prints the session's token accounting: the prompt total with its input, cache-write, and cache-read parts, the output total, and the share of the prompt served from the cache. The parts come from the same `llm.Usage` that is saved with the session, so they never overlap and the prompt total is their sum. A session with no completed response reports that instead of a row of zeros, and `/clear` resets the totals along with the transcript. Like `/clear`, it is idle-only.
- `/sessions` lists saved sessions in the TUI and switches to one. It is idle-only, saves the current session before leaving, and reports a save or load failure in the picker without switching. The switch re-enters the TUI on the target session, so the saved cwd and backend rules are the same as `neo resume`.
- `/provider` switches backends mid-session. `/model` switches the model within the current backend. Both rewrite the config file Neo loaded (`~/.neo/config.yaml` when running on embedded defaults) so the next launch starts on the chosen backend and model: `/provider` sets `provider:` and `model:`, `/model` sets only `model:`. Credential errors and write failures abort the switch before the running backend changes.
- The TUI status line shows the current reasoning effort (for example, `effort: high` or `effort: 2048`) and updates when `/effort` succeeds. `effort: default` means no override is set, not a particular backend effort level. When space is tight, the status line can omit effort to keep activity and controls visible.
- The TUI starts with the dark markdown style and asks Bubble Tea for the terminal background asynchronously. A terminal that does not answer the query leaves the dark style in place instead of blocking startup.
- Transcript text can be selected and copied with the mouse. Cell-motion mouse reporting is on so the wheel scrolls the alt-screen transcript, which means a plain drag reaches Neo rather than the terminal; dragging over the transcript highlights the covered cells and copies them on release. The text goes to a local helper when one is installed (`wl-copy`, `xclip`, `xsel`, `pbcopy`) and falls back to OSC52, which also works over SSH. The status line confirms the copy, a click without a drag clears the highlight without touching the clipboard, and dragging past the top or bottom edge scrolls. Shift+drag keeps the terminal's own selection.
- `neo login` prints the OpenAI Codex device-code URL and one-time code, then stores refreshable subscription credentials in `~/.neo/auth.json` with file permissions intended to protect secrets.
- `neo logout` deletes the stored OpenAI subscription credential entry.
- Resuming a session attempts to change into the saved session cwd. If unavailable, Neo warns and stays in the current directory.
- Session saves happen after each user turn through the TUI `WithAfterSend` callback. When an interactive quit interrupts an active turn, Neo cancels the turn and waits for this save before exiting. If the save fails, Neo keeps the TUI open and lets the user retry by quitting again. A second interrupt while cancellation or a retry is pending forces an immediate exit.

## Session File Edits (`/diff`)

`/diff` shows successful `write_file` and `edit_file` writes from this session,
including those inside `script`. It groups the coordinator and each writing
subagent separately, even when they wrote the same path. Each row shows the
path, added and deleted line totals, and first and last write times. Paths
inside the session workspace are shown relative to it.

The counters sum each write, not the net change since the first write. An
edit and its reversal both count; an unchanged rewrite counts as a write with
zero changed lines. When a write cannot be measured (for example, because the
old file is unreadable, binary, or exceeds the comparison budget), its row
and timestamps are still recorded and the missing counts are noted.

This is **not Git diff**. It does not compare the worktree or index and does
not include manual edits, shell commands, or programs launched through script
`run()`. It never generates a patch, stages files, or commits. An empty journal
reports that there were no recorded file writes. Records persist across
`neo resume` and are reset by `/clear`.

## Process Boundary

`cmd/neo.run(args, streams)` is the command dispatcher. It installs signal
handling, writes through the supplied stdin, stdout, and stderr streams, and
returns the command's exit code. Command helpers return status codes rather
than terminating the process.

The top-level `main` function contains the only `os.Exit` call. Before reaching
that boundary, `execute` initializes logging, defers logging cleanup, and calls
`run`. This guarantees cleanup completes before both successful and failed
commands terminate.
