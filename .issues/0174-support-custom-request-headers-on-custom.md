---
id: 174
title: Support custom request headers on custom providers (OpenCode Go needs x-opencode-session)
status: closed
priority: high
labels:
    - bug
created: "2026-12-05"
updated: "2026-12-05"
closed: "2026-12-05"
---

OpenCode Go rejects chat-completions requests that omit the x-opencode-session header with HTTP 400 MissingSessionID (https://opencode.ai/docs/console/go/#where-can-i-use-it). Neo custom providers only send Content-Type and Authorization, so provider opencode-go cannot be used. Add a generic providers.<name>.headers map applied to chat and catalogue requests, with a {session_id} placeholder expanded to a stable per-client id, and document it.
