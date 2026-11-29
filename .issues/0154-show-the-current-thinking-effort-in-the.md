---
id: 154
title: Show the current thinking effort in the TUI status bar
status: closed
priority: medium
labels:
    - feature
    - tui
created: "2026-11-29"
updated: "2026-11-29"
closed: "2026-11-29"
---

## 背景

目前需要输入 `/effort` 才能查看当前会话的 thinking effort（思考强度）。在 TUI 现有状态栏增加一个常驻字段，让用户不用执行命令就能确认当前值。

## 验收条件

- 启动后显示当前会话实际生效的设置值，与无参数 `/effort` 的查询结果一致；档位和数字预算均可显示，例如 `effort: high`、`effort: 2048`。
- 成功执行 `/effort <value>` 后，状态栏立即更新；设置失败时保留原显示值。
- 未设置时明确显示默认状态（例如 `effort: default`），不推测后端实际采用的档位。
- 窄终端下沿用现有状态栏的布局策略，不挤坏输入区。

只增加显示，不改变 effort 的配置优先级、持久化或请求行为。设置功能见 #111。
