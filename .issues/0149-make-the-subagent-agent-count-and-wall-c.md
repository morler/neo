---
id: 149
title: Make the subagent agent-count and wall-clock budget configurable
status: closed
priority: low
labels:
    - config
    - feature
created: "2026-11-29"
updated: "2026-12-04"
closed: "2026-12-04"
---

## 背景

`internal/subagent.DefaultBudget()` 硬编码 `MaxAgents: 20` 与 `MaxWall: 15m`，没有 config key。mission 说不要为假想规模优化，但这是"已经存在的常量没有出口"，与 `goals.max_attempts` 是同一类问题——后者已经证明这种小配置能正确地默认不变。

## 范围

新增 `subagents.max_agents` 与 `subagents.max_wall`，默认值与今天相同。

## 验收标准

- 未配置时行为与今天完全一致：现有 subagent 测试不改一行仍通过。
- 非法值在配置加载时报错，指名 key 与来源文件（与 `goals.max_attempts` 的负值校验同一风格）；`max_agents` 必须是正整数，`max_wall` 必须可解析为时长。
- `neo doctor` 显示生效值。
- 文档：`docs/developer/config.md` 补小节，说明 15m 是每个子代理的上限而不是整轮。

## 不做

不加 per-mode 预算；不加 token 预算（当前没有可信的 per-subagent token 计数）。
