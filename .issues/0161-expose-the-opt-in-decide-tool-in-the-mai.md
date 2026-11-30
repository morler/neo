---
id: 161
title: Expose the opt-in decide tool in the main agent's script allowlist
status: closed
priority: medium
labels:
    - feature
    - tools
relations:
    related-to:
        - 162
created: "2026-11-30"
updated: "2026-11-30"
closed: "2026-11-30"
---

## 背景

#159 已为主代理的交互和 headless 会话提供默认关闭的顶层 `decide`，但 `script` 的宿主白名单只有本地工具。需要把“读取本地证据 → 构造最小 state → 语义判断 → 筛选结果”放在一次脚本调用中，避免为了传递中间结果而额外往返主聊天模型。

## 范围

- 仅当主代理同时启用 `script` 和 `decision_model` 时，在脚本白名单显式注册同步 `tools.decide({state, questions})`。classic 和 code mode 中均沿用现有实例注入边界，不从整个工具注册表动态导入工具。保留顶层 `decide`；子代理不获得此能力。
- 复用现有 `decide` 的具名 `choice` 输入、JSON 字符串结果和客户端。沿用相同的配置、凭据读取、请求与结果限额、超时、取消和错误语义。不自动附带会话或文件内容，不新增通用 HTTP、重试、静默回退、题型或配置项。
- 走现有脚本子调用审批和事件路径；拒绝不发请求，成功或失败可见。更新脚本工具说明，仅在能力可用时声明 `tools.decide`。不要将决策结果接入授权、工作流完成或自动路由。

## 验收

- 用假决策端点验证单个脚本“读取 fixture → 调用 `tools.decide` → 解析并筛选答案”，并断言仅显式提供的 state 和问题被发送；保留现有顶层调用行为。
- 测试 chat/headless 主代理的启用与禁用、classic/code mode，以及 work/inspect 子代理均不可调用；验证交互审批拒绝不发请求、子调用事件可见、取消和上游错误能返回到脚本。自动化测试不依赖真实凭据或外网。
- 更新 `docs/developer/tools.md`，说明配置、对外发送的数据以及一段最小脚本用法。
