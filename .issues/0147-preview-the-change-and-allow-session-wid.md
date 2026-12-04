---
id: 147
title: Preview the change and allow session-wide approval in the approval bar
status: closed
priority: medium
labels:
    - feature
    - tui
    - security
relations:
    related-to:
        - 145
created: "2026-11-29"
updated: "2026-12-04"
closed: "2026-12-04"
---

## 背景

`internal/tui/approvals.go` 的批准条只有 y/n。批准 `write_file` 时用户看不到要写什么，只能去 scrollback 里找；同一条命令每次都要重新点头。`docs/robust-core-plan.md` 早提过 diff 预览，被 sandbox 政策取代，但交互式批准本身还在，缺口是真的。

## 范围

- `agent.ApprovalRequest` 增加可选 `Preview`（路径 + 变更摘要，或 `bash` 的命令原文）。
- 批准条增加第三个选项"本会话总是允许"，只在内存中记录，重启后失效，绝不写入 `neo.yaml`。

## 验收标准

- `write_file`/`edit_file` 批准时显示路径与变更摘要（接受首 N 行，超出要说明被截断）；`bash` 显示命令原文。
- "总是允许"只在当前会话内有效；重启后同一调用重新询问。用测试钉住"不写 config"。
- 拒绝路径、esc 语义、pending 状态全部不变。
- 预览内容不得进入 transcript 或 tool result（只在 UI 层）。
- `tool_approvals` 的匹配语义保持字面规则不变（`docs/developer/guides/permissions.md` 的立场：这是用户偏好，不是安全策略）。
- 文档：`docs/developer/guides/permissions.md` 与 `cli.md` 补说明。

## 不做

不做持久化允许列表；不做路径白名单或策略引擎；不改 `internal/approval.Matcher` 的匹配行为。
