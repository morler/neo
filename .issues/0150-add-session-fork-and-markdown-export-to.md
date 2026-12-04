---
id: 150
title: Add session fork and markdown export to the CLI
status: closed
priority: low
labels:
    - feature
    - cli
created: "2026-11-29"
updated: "2026-12-04"
closed: "2026-12-04"
---

## 背景

会话是 append-only 的 JSON，`neo sessions search` 已有成熟的读取路径。两件低成本的事一直缺：从某一轮分叉（"同时试两个方案"），以及把会话导出成可贴进 PR 或发给同事的文本。

## 范围

- `neo fork <id> [--at <turn>]`：复制到指定轮次，生成新会话。
- `neo export <id>`：输出 markdown。

## 验收标准

- fork 出来的会话有新 id、独立文件、独立 index 条目；保留到指定 turn 的消息与 usage；cwd/provider/model 元数据复制。
- 原会话文件字节不变（比对 sha256）。
- `--at` 缺省为最后一轮；越界或指向不存在的轮次时明确报错，不静默截断。
- export 输出含标题、时间、provider/model、逐 turn 的文本与工具调用摘要，**不含** `raw` 不透明块（不可移植，见 sessions.md）。
- 两个命令的机器可读输出形式（`--json` 或纯文本）二选一后写进 `docs/developer/cli.md`。
- 不触碰 TUI；`/sessions` 的切换语义不变。

## 不做

不做交互式分叉 UI；不做会话合并；不导出成 provider 专用格式。
