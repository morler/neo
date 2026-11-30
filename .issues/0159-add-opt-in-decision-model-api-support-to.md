---
id: 159
title: Add opt-in Decision Model API support to Neo
status: closed
priority: medium
labels:
    - feature
    - tools
relations:
    related-to:
        - 160
created: "2026-11-30"
updated: "2026-11-30"
closed: "2026-11-30"
---

## 背景

Neo 目前通过 `internal/llm` 接入聊天模型，已有的自定义 provider 只支持 Chat Completions。需要让 Neo 在分类、核对等场景中显式调用决策模型：给一份共享输入和一批带名字的问题，直接得到模型返回的选项和置信度，而不是提示聊天模型生成 JSON。#35 只记录 supercov 的接入，不覆盖 Neo 自己的调用。

## 首版范围

- 新增一个独立、默认关闭的决策模型配置段（建议 `decision_model:`）。显式选择决策后端，可覆盖模型和完整 endpoint；凭据只从所选后端的环境变量读取。不把决策模型加入聊天 `provider` / `model`、`/provider` 或 `/model`，不根据聊天 provider 或已设置的 key 自动启用。
- 参考 [Jevlint 的 provider 文档](https://github.com/morler/jevlint/blob/defe3cd/README.md#providers)及 [`internal/evaluation`](https://github.com/morler/jevlint/tree/defe3cd/internal/evaluation)：TypeSafe 和 OpenRouter 共用 System One 协议（分别是 `https://api.typesafe.ai/v1/systemone` 和 `https://openrouter.ai/api/v1/systemone`，使用 `TYPESAFE_API_KEY` 和 `OPENROUTER_API_KEY`）；OpenAI 用独立的 Decisions 协议（`https://api.openai.com/v1/decisions`，使用 `OPENAI_API_KEY`，不复用 Codex 订阅令牌）。完整 endpoint 不再拼接路径；不要把 OpenRouter 的 `/api/alpha/decisions` 当作 System One 的 base URL。
- 先支持批量具名 `choice`：输入一份显式传入的状态、各问题的指令和选项；按问题名返回唯一答案和上游给出的 `confidence`。适配器负责 System One 的状态和问题映射，以及 OpenAI 的 `input` 和具名问题/答案数组转换。不要求各后端的置信度可直接比较，不从聊天结果补造置信度。
- 在 `cmd/neo` 注入一个专用内置工具（建议 `decide`），让启用的主代理在 chat 和 `neo run` 中显式调用；classic 和 code mode 下入口相同。工具只发送本次传入的状态和问题，不自动附带对话、仓库内容或环境变量。首版不向子代理暴露。不改 `internal/agent` 的策略，不把决策结果用于权限、审批或工作流完成判定。

## 验收标准

- 不配置时，现有聊天和 headless 工具列表不变；环境里已有任意 provider 的 key 也不会触发决策请求。启用后，chat 和 headless 的主代理可调用工具；切换 code mode 不会丢失工具，子代理的工具列表不变。
- 用 `httptest` 覆盖三种后端的路径、认证、请求转换和一次请求批量返回多题。验证 TypeSafe 的顶层 `answers`、OpenRouter 的顶层或 `result.answers`、OpenAI 的具名答案数组都归一为同一结果；覆盖完整 endpoint 不重复拼接路径。
- 覆盖缺少凭据、无效输入、上游 401/429、超时与取消，以及 2xx 但返回缺题、重复答案、非法选项或缺失/越界的置信度。错误可诊断，不静默回退到聊天模型，不在错误、日志或工具结果中泄露 API key。自动化测试不依赖真实凭据或外网。
- 更新 `docs/developer/config.md` 与 `docs/developer/tools.md`，说明配置、哪些输入会发送给服务端、失败行为，并给一条用合成输入的可选冒烟示例。运行覆盖改动的 Go 测试。

## 不在首版

Cloudflare/Clef、额外题型、并行调度、缓存、自动路由，以及 Jevlint 的规则和扫描逻辑。保持单个原生 Go 二进制，不引入 Jevlint CLI 或运行时依赖。
