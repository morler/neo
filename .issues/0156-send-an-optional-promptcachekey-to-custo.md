---
id: 156
title: Send an optional prompt_cache_key to custom Chat Completions providers
status: closed
priority: medium
labels:
    - feature
    - llm
relations:
    related-to:
        - 40
created: "2026-11-29"
updated: "2026-11-29"
closed: "2026-11-29"
---

## 背景

`muzeai-gpt/gpt-6.2-sol` 已实测自动前缀缓存可用。为支持明确接受 OpenAI `prompt_cache_key` 的自定义 Chat Completions 路由，增加可选的缓存路由提示。与 #40 不同，本任务只改自定义 Chat Completions，不改 Responses 或其他适配器。

## 验收条件

- `providers.<name>.prompt_cache_key: true` 启用后，对标记了可缓存系统前缀的请求发送顶层字符串 `prompt_cache_key`；默认、未标记或关闭 `features.prompt_caching` 时省略字段。
- 缓存键从稳定前缀派生，不包含明文提示、会话标识或凭据；追加消息不改变缓存键。
- HTTP 测试核对实际请求体。文档说明该字段是路由提示，不保证命中；不发送 `cache_control`。
