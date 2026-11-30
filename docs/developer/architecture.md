# Architecture

Neo is a small Go coding agent. The core agent loop is policy-free: it owns message state, calls an LLM provider, emits events, and runs injected tools. Product behavior is layered around that loop.

## Main Modules

| Path | Responsibility |
| --- | --- |
| `cmd/neo/` | Process lifecycle, stream-injected command dispatch, and chat session startup. |
| `internal/agent/` | Core agent loop, transcript state, event model, tool-use continuation. |
| `internal/approval/` | Literal matcher for optional interactive tool confirmations. |
| `internal/atomicfile/` | Atomic file replacement used by session and credential storage. |
| `internal/auth/` | OpenAI ChatGPT/Codex device-code login, token refresh, and stored subscription credentials. |
| `internal/compact/` | Compaction interface, summarizing compactor, and safe split helpers. |
| `internal/config/` | Config discovery, defaults, and feature flags. |
| `internal/decision/` | Typed decision API client, separate from chat providers and registered by the CLI only when enabled. |
| `internal/goal/` | Session goal state, serialized status transitions, the attempt budget, the blocked audit, the `goal` tool, and continuation prompt text. Product control state only: the agent loop never sees it. See [Goals](goals.md). |
|  `internal/subagent/` | Subagent runtime for the chat `agent` tool: supervisor budgets, node bookkeeping, and the attributed child event stream the TUI attaches to the live workflow item. The parent `agent` call still renders as an ordinary tool receipt, and the TUI does not build a separate subagent tree from the stream. |
| `internal/llm/` | Provider-neutral request/response types and system prompt blocks. |
| `internal/llm/anthropic/` | Anthropic provider adapter. |
| `internal/llm/openai/` | OpenAI provider adapters for API-key Responses API calls and ChatGPT/Codex subscription calls. |
| `internal/llm/chatcompletions/` | Reusable OpenAI-compatible Chat Completions adapter. |
| `internal/llm/openrouter/` | OpenRouter provider setup and defaults. |
| `internal/llm/custom/` | Builds a client for a user-declared OpenAI-compatible backend from `providers:` config. |
| `internal/llm/google/` | Google Gemini adapter. |
| `internal/logx/` | Optional structured debug logging. |
| `internal/projectctx/` | AGENTS.md discovery and prompt augmentation. |
| `internal/session/` | File-backed session metadata and transcripts. |
| `internal/skills/` | Built-in and discovered skills, catalog rendering, $name or /name expansion, and turn labels. |
| `internal/tools/` | Built-in tools exposed to the model. |
| `internal/tui/` | Bubble Tea terminal UI and transcript rendering. |
| `internal/workflow/` | Checklist state shared by the TUI and session store, and the chat `workflow` tool. |
| `internal/workspace/` | Workspace helpers shared by project-context features. |

## Chat Startup Flow

1. `cmd/neo` resolves the session store. For a resumed chat, it loads the session and restores its saved working directory before entering the shared chat path.
2. It loads config and selects Anthropic, OpenAI, OpenRouter, Google Gemini, or a backend declared under `providers:`, preferring saved provider and model metadata when resuming. OpenAI defaults to API-key auth; `openai_auth: subscription` builds the Codex subscription provider from stored device-code credentials. A custom backend is built by `internal/llm/custom` over the shared chat-completions adapter; a session pinned to a custom provider that is still declared resumes normally.
3. It resolves the project root. For a new chat, it creates the session in `internal/session`; a resumed session already exists, so its saved goal is available to restore.
4. It builds the chat's `internal/goal.Manager` from the session's saved goal, restoring the status, attempt count, and blocked audit. A goal the manager rejects is reported as a warning and the session starts without one. Then it constructs the workflow, goal, and subagent capabilities and builds the complete tool registry. The optional [decision tool](tools.md#decision-model-tool) is registered for the main agent in chat and headless runs, both at top level and in the script whitelist when scripting is enabled; subagents do not receive it.
5. Skills (built-in plus discovered) and AGENTS.md are loaded, then `chatSystem` builds both flattened and segmented system prompts.
6. `agent.New` receives the provider, tools, optional interactive approval matcher, system prompt, and restored messages and usage.
7. `tui.Run` owns user interaction. It receives the saved checklist, the goal manager, and the same save callback the transcript uses, so a goal transition made in the UI reaches disk before the first turn of that goal is sent, and again after every turn. The first frame does not wait for provider or terminal metadata: the OpenRouter catalogue loads when `/model` opens, and the terminal background is requested asynchronously.
8. `/provider` calls back into `cmd/neo`: the CLI builds and validates the chosen provider, calls `agent.SetBackend` and, when it follows the coordinator, the subagent runner's `SetBackend`, then `Config.WriteBackend` rewrites `provider:` and `model:` in the loaded config file. The TUI only receives the resulting provider, model, and model catalogue, so provider knowledge stays at the CLI boundary.

## Execution Boundary

Neo assumes its VM or sandbox controls filesystem, process, network, credential,
and external-service access. Neo does not classify commands or enforce a
security policy. Interactive `tool_approvals` add optional confirmation before
selected coordinator calls; they are not passed to headless or child agents.

Inspect children are constrained by capability selection: their registry
contains only `read_file`, `grep`, and `glob`.

## Agent Loop Contract

The agent appends one user text message per `Send` call. Before each provider
turn, the compactor may make its own provider call and returns both the rewritten
transcript and that call's usage. The agent aggregates compaction and normal
response usage exactly once. Each normal provider response becomes an assistant
message. If the assistant requests tools, Neo runs them, caps oversized output
before it enters user `tool_result` blocks, and continues the provider loop until
the assistant ends the turn or max turns is reached. A provider refusal ends the
turn with its refusal text unless accepted steering requests a continuation,
while `pause_turn` explicitly replays the assistant response and continues.
Unknown stop reasons fail the turn instead of repeating provider calls.
Anthropic's `model_context_window_exceeded` ends the turn with a typed truncation
error and preserves any partial response text.

Provider HTTP clients set no total timeout: a fixed deadline caps how long one
generation may take, and the previous five-minute limit cut off long reasoning
turns and then retried them. Instead `retry.NewHTTPClient` bounds the wait for
response headers (10 minutes, generous because a non-streaming API sends them
only when generation finishes) and every body read is guarded by
`retry.IdleBody`, which cancels the request when the provider sends nothing for
3 minutes. The retry helper repeats transient transport errors and retryable
statuses only; timeouts, context deadlines, and errors marked with
`retry.Permanent` (a missing login, a malformed stream) fail after one attempt.
The caller's context remains the overall bound (Ctrl-C in chat, `--timeout` in
headless runs).

Provider HTTP failures surface as `llm.HTTPError`. Every adapter, and the retry
helper when it gives up, parses the shared `{"error":{...}}` body shape into one
line such as `anthropic 401 authentication_error: API key is invalid. (check
ANTHROPIC_API_KEY)`; 401 and 403 responses carry a hint naming the credential
to check, and an unparseable body is trimmed to a short excerpt. The raw body
stays on the error for debug logs but is never printed. The agent both emits an
`EventError` and returns the same error from `Send`; the TUI renders it once,
from the returned error, and treats cancellation as a notice rather than an
error.
