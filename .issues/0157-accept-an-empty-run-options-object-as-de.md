---
id: 157
title: Accept an empty run() options object as defaults
status: closed
priority: low
labels:
    - bug
    - tools
relations:
    related-to:
        - 153
created: "2026-11-30"
updated: "2026-11-30"
closed: "2026-11-30"
---

## 问题

Neo 在 vimcmd-rs 的真实会话中生成了 `run(["git", "-C", cwd + "/vimcmd-rs", "status", "--short"], {})`。脚本因此中断并报 `run's timeout must be a number of seconds`，省略第二个参数重试后成功。该版本已包含 #153 的 `timeoutSeconds` 别名修复。

最小复现：`run(["echo", "ok"], {})`。

## 验收标准

- `run(argv, {})` 与 `run(argv)` 一样，使用默认工作目录和默认超时。
- 只放宽空对象：不改变非空对象、未知键或无效超时值的现有校验。
- 更新回归测试及工具文档。
