---
id: 144
title: List unfinished workflow items in the goal continuation prompt
status: closed
priority: medium
labels:
    - feature
    - prompting
relations:
    depends-on:
        - 143
created: "2026-11-29"
updated: "2026-11-29"
closed: "2026-11-29"
---

## 背景

goal 与 workflow 目前完全不通。恢复一个 goal 时，模型看到的是"继续"，但不知道清单上还剩什么，只能重新读一遍 transcript 或自行重建计划。continuation prompt 不是常驻文本，所以往里面加内容不占固定面预算。

## 范围

在 `internal/goal` 的 continuation 文本里追加当前 workflow 中未完成项（`status != done`），带状态与 `detail`。

## 验收标准

- 有未完成项时，continuation 文本包含这些项及状态。总预算有显式上限（建议 512 字节），超出时只列计数与前三项，并说明如何查看全部（`workflow` 工具的读操作或状态行）。
- 全部完成、或本次会话没有清单时，continuation 文本与今天**逐字节相同**；用测试钉住这一点，避免恢复路径悄悄改变既有提示。
- 固定面预算测试不变（不常驻）。
- 与 #143 的联合 e2e：写入清单 + 关闭 + `neo resume` + 首个 continuation，断言恢复的项出现在 continuation 里。
- 文档：`docs/developer/goals.md` 补一节说明 continuation 会携带清单剩余项。

## 不做

不让 workflow 影响 goal 的状态机；不在 continuation 里重复已完成项；不把清单内容塞进 system prompt。

## 验证记录

- 单元测试逐字节锁定无清单、空清单和全部 `done` 时的旧提示；覆盖各未完成状态、详情转义、512 字节临界值、以及超限时按顺序保留前三项和 TUI 查看提示。
- 通过本地模拟供应商驱动 CLI：写入清单、退出、`neo resume` 后 `/goal resume`，检查供应商收到的首个续跑消息包含恢复的未完成项及详情、不重复 `done` 项；端到端用例连续通过 20 次。另验证清单在多次续跑中保留，清除后不再加入新提示。
- `go test -race ./...`、`go vet ./...` 通过；两项固定面预算保持 8,259 和 9,971 字节。
