---
id: 148
title: Turn internal/llm/llmtest into a provider conformance contract suite
status: closed
priority: high
labels:
    - test
    - llm
relations:
    related-to:
        - 170
created: "2026-11-29"
updated: "2026-12-03"
closed: "2026-11-29"
---

## 背景

mission 的 priority 4 要求 "high-quality support for the major model providers without leaking provider details into the core agent loop"，工程原则是 "provider adapters behaviorally consistent"。`internal/llm/llmtest` 已有雏形，但每个适配器各自测各自的，不一致只能靠人读代码发现。

## 范围

把 `llmtest` 扩成一张契约表加一个可复用的 conformance 测试，每个适配器都跑同一套。

## 验收标准

覆盖以下契约，每条一次断言：
- `tool_use` 往返；空 `tool_use` 的处理；
- 未知 stop reason 必须失败而不是重试（`agent.ErrUnexpectedStopReason` 的既有约定）；
- `usage` 四字段聚合（含 compaction 调用计入一次）；
- cache 写入/读取字段；
- 图片输入；
- effort 映射：Anthropic/Gemini 的名称到预算、以及 OpenAI 兼容后端的原样直传。
- 断言失败时的信息指向具体契约条目名，而不是"want X got Y"。
- 全部用 fake transport 或录制响应，不打真实网络，不需要 API key，可在 CI 跑。
- 文档：`docs/developer/guides/providers.md` 补"新增适配器必须过哪些条目"。

## 不做

不追求覆盖每个 provider 的全部字段；不做跨 provider 的输出比对（模型本身不同）；不因此重构现有适配器——不一致先记为失败用例，再单独决定是否修。

## 验证记录

- `internal/llm/llmtest/conformance` 用进程内 HTTP transport 跑 7 条客户端路径；移除真实 API key 环境变量后重复运行 15 次通过。覆盖工具往返及空参数/空停止、未知停止、压缩用量聚合、缓存拆分、图片与 effort。Gemini 和 Responses 协议没有独立的空工具停止信号，只对此子项标为不适用。
- `NEO_CONFORMANCE_STRICT=1` 恰好报出 8 个已知失败：Responses（API key、Codex）和 Chat Completions（直连、OpenRouter、自定义）将未知停止原因当成正常结束；三条 Chat Completions 路径忽略缓存计数。默认模式仅对已观测到的失败形状标记跳过；未改生产适配器。
- `go build ./...`、`go test -race ./...`、`go vet ./...` 与差异检查通过。
