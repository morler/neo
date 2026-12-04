---
id: 152
title: Measure time-to-first-token before designing streaming output
status: closed
priority: low
labels:
    - llm
    - performance
relations:
    depends-on:
        - 142
created: "2026-11-29"
updated: "2026-12-04"
closed: "2026-12-04"
---

## 背景

现在的 HTTP 设计明确按非流式写的：`retry.NewHTTPClient` 等 10 分钟 header、`retry.IdleBody` 兜住 3 分钟静默，理由写在 `docs/developer/architecture.md`。priority 5 要求 "fast, responsive interaction"，但 TUI 实际上在等完整响应。

这是最贵的一块，牵动 agent 事件模型、TUI 渲染与缓存前缀字节一致性（`TestFixedPromptFloorBudget` 断言两次渲染字节相同）。所以先测量，再决定要不要设计。

## 范围

只做测量与决策记录，不实现。

## 验收标准

- 至少 3 个任务 × 每项 5 遍，记录首字延迟与总时长（可用 `NEO_LOG` 的请求时间戳，或临时加一个只写日志的探针）。
- 若首字延迟占单轮总时长的比例低于 20%，结论写进 `docs/measurements/` 为"不引入流式"，本 issue 直接关闭。
- 若高于 20%，写一页设计说明：需要改哪些层、缓存前缀如何保持字节一致、失败与重试语义怎么变；仍不实现。
- 不改任何已发布行为；探针若不保留必须回退干净。

## 不做

不在测量前实现流式；不为此改动 provider 适配器的公共接口。
