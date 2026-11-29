---
id: 143
title: Persist the workflow checklist in the session so resume restores it
status: closed
priority: high
labels:
    - feature
    - tui
relations:
    blocks:
        - 144
        - 146
    related-to:
        - 145
created: "2026-11-29"
updated: "2026-11-29"
closed: "2026-11-29"
---

## 背景

`internal/session.Session` 有 `Goal *goal.State`，但没有 workflow 字段。后果是 `neo resume` 之后 goal 会恢复并继续说要"接着干"，而那张清单已经消失。`docs/developer/goals.md` 明确把两者定义为不同的东西（goal 决定是否继续，workflow 是当前工作的可见清单），却只持久化了一半。

这是本序列里成本最低、收益最直接的一项：零 prompt 成本，复用 goal 已有的保存回调。

## 范围

session JSON 增加可选 `workflow *workflow.State`；chat 组合根在每次保存时写入当前 workflow；resume 时恢复。`/clear` 同时重置两者。

## 验收标准

- 关闭 TUI 后 `neo resume`，清单标题、各项文本、状态与 `detail` 逐项一致。
- 今天写下的会话文件（无该字段）照常加载，不报错，也不补一张空清单。
- goal 与 workflow 的恢复互不依赖：有 goal 无 workflow、有 workflow 无 goal 都能恢复。
- `/clear` 之后两者都为空，且下一次保存写出这个事实（而不是保留旧值）。
- 不改任何 prompt 与工具 schema 字节；两个预算测试不变。
- 文档：`docs/developer/sessions.md` 的文件与 Metadata 表补一行，`docs/developer/goals.md` 的对比表补一句"workflow 同样持久化"。

## 不做

不做跨会话共享的 workflow 模板；不做独立的 workflow 文件；不改 `workflow` 工具的 schema。

## 验证记录

- CLI 端到端测试通过本地模拟供应商驱动真实 TUI，验证回合结束保存、退出后 `resume` 及 `/clear` 从磁盘移除两个字段；该用例连续运行 20 次通过。
- TUI 恢复测试逐项比对标题、顺序、状态和详情，覆盖旧会话、仅目标、仅清单和两者皆有四种情况。
- `go test ./...`、`go test -race ./...`、`go vet ./...` 通过；两项 prompt 预算仍为 8,259 和 9,971 字节，工具 schema 未改。
