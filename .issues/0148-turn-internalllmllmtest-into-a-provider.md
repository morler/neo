---
id: 148
title: Turn internal/llm/llmtest into a provider conformance contract suite
status: open
priority: high
labels:
    - test
    - llm
created: "2026-11-29"
updated: "2026-11-29"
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
