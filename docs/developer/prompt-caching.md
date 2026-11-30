# Prompt Caching

Neo can pass the system prompt as ordered `llm.SystemBlock` values.

The flattened `Request.System` string remains available for providers that do not support structured system prompts. Providers that do support caching should prefer `Request.SystemBlocks` when present.

## Current Block Layout

1. Static base instructions plus the skill catalog. This block is marked cacheable when `features.prompt_caching` is enabled.
2. Dynamic environment section: working directory, repository root, platform, date. Not cacheable.
3. Dynamic AGENTS.md project context. Not cacheable.

The goal is to cache stable instructions without letting the per-session tail evict that prefix.

## Conversation Breakpoint

The system prefix is only a few thousand tokens. By mid-session the transcript
dominates the request, so the Anthropic adapter also marks the last content
block of the last message. The cached prefix is then tools + system + the whole
conversation, and each turn only writes the messages added since the last one.

One rolling breakpoint is enough. A cache entry outlives the request that
created it, so the previous turn's entry is still matched as a prefix after the
breakpoint has moved past it.

`wireMessages` decides whether to place it from the system blocks rather than a
separate request field, since `features.prompt_caching` governs both and one
signal keeps them from drifting apart. Other providers do not place a
conversation breakpoint; nor do subagents or the compactor, which call
`Complete` with a plain `System` string and no blocks.

## Chat Completions Routing Hint

For an OpenAI-compatible gateway that accepts the [OpenAI prompt cache
key](https://developers.openai.com/api/docs/guides/prompt-caching), set
`providers.<name>.prompt_cache_key: true`. When `features.prompt_caching`
marks the leading system block as cacheable, Neo sends a top-level string
`prompt_cache_key` on chat and `neo run` requests to that gateway. The key
is derived from the stable system block; later system blocks and appended
messages do not change it. The field is omitted by default and on requests
without a marked prefix, such as compaction and subagent requests.

The key is a routing hint, not an explicit cache breakpoint or a guarantee of
a hit. Neo does not send `cache_control` on this path. A gateway can ignore or
reject the hint. This option does not change usage accounting.

## Token Accounting

`llm.Usage` partitions the prompt across `InputTokens`, `CacheCreationTokens`,
and `CacheReadTokens`: they never overlap, and `Usage.PromptTokens()` is their
sum. Providers whose APIs report the cached count as a subset of the total
(OpenAI Responses, Google) subtract it in their adapter. Compaction depends on
this, so a mistake here makes a cached session compact at the wrong size.

`/usage` is the user-facing view of these figures, and its cache hit rate
divides `CacheReadTokens` by the same `PromptTokens()` sum. A reporting change
that used a different denominator would disagree with compaction about how full
the prompt is.

## Prefix Stability Contract

A cache hit needs the request to start with exactly the bytes it started with
last time. Everything below the breakpoint can change; everything above it must
not.

Frozen for the life of a session:

- the tool list, its order, and each tool's schema text;
- the base system block (`SystemBlocks[0]`, marked `Cache`);
- every message already sent, verbatim.

Allowed to change the prefix, because they start a new cache lineage:

- `/clear`, which drops the transcript;
- `/provider` and `/model`, which change the backend the prefix is cached for;
- compaction, which rewrites the oldest messages into one summary;
- starting a new session or resuming a saved one, which builds the blocks again.

Nothing else may. A reminder, a steering message, or a tool result is appended
to the end of the conversation, never inserted before the breakpoint.

`cmd/neo/performance_test.go` enforces the contract: `TestFixedPromptFloorBudget`
renders the same session state twice and fails if the base block or the tool
schemas differ, and it budgets their combined size. Anything that would make
the cached prefix depend on time, call count, or filesystem order breaks that
test rather than quietly costing every turn.

## Size Estimates

Before the first response there is no reported prompt size, so compaction
estimates it from the transcript: text at four characters per token, and one
inline image as a flat `compact.ImageTokenReserve` (1,500) tokens. Counting an
image's base64 payload instead would estimate a single 300 KB screenshot as
~100k tokens, which exceeds the default trigger and starts a compaction loop.
Once a provider has reported `Usage`, `Compact` uses the real figure and the
estimate is not consulted again.
