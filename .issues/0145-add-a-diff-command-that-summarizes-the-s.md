---
id: 145
title: Add a /diff command that summarizes the session's own file edits
status: open
priority: high
labels:
    - feature
    - tui
    - tools
relations:
    blocks:
        - 146
    related-to:
        - 143
        - 147
created: "2026-11-29"
updated: "2026-11-29"
---

## 背景

README 主打 "From task to verified change"，`MISSION.md` 要求 "showing evidence for completed work"，但 `internal/tools` 里 grep `git` 零匹配：没有变更汇总，也没有会话级的"我改了什么"。模型只能靠自述"我跑了测试"，用户只能在 transcript 里往回翻。

`internal/tools/fs.go` 已经为 stale-edit 判定记录每个文件的 mtime/size，写路径也都在同一处，缺的只是聚合与展示。

## 范围

新增 `/diff` 命令：列出本会话被 `write_file`/`edit_file` 触及的文件，含路径、新增/删除行数、首次与末次写入时间。明确它不是 git 前端。

## 验收标准

- 汇总只覆盖**本会话**的编辑记滙，不是 git 工作区状态；标题与说明里写明这一点，避免被当成 `git diff`。
- 本会话没有写入时，明确说"本会话没有写入"，而不是打印空表。
- `script` 内部的 `write_file`/`edit_file` 计入（同一实现，见 `WithScriptCall` 的既有区分）。
- 子代理的写入单独分组并标注来源，不混进协调者的统计。
- 不改 prompt 与工具 schema；两个预算测试不变。
- 文档：`docs/developer/cli.md` 补一节，说明与 git 的边界。

## 不做

不做 `git diff` 的包装、不生成 patch、不做暂存或提交；不推断"哪些改动属于哪一步"（那是 workflow 的事，见 #146）。
