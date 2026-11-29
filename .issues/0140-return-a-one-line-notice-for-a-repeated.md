---
id: 140
title: Return a one-line notice for a repeated unchanged whole-file read
status: open
priority: medium
labels:
    - tools
    - performance
created: "2026-11-29"
updated: "2026-11-29"
---

## 背景

延续 Maki token 优化对照（#131–#134）后的第六项。3code 的 `src/threecode/actions.nim` 与 `streamexec.nim` 在整文件读取且文件签名未变时，返回 `[unchanged since prior read of X — wasted call; refer to the earlier read instead…]` 而不是正文，提示词配套禁止重读；实测理由写在其源码注释里：满额读取约 1 万 GLM tokens，且会随之后每轮重复计费。

Neo 的 `internal/tools/fs.go` 已经记录每个文件的 `fileStamp`，但只用于 `edit_file` 判定外部改动；`read_file` 对未变更文件仍然完整回传正文。#44 让截断提示可执行，#131 让超限读取可用，`raw: true`(#110) 定义了原文契约。本项只处理"同一文件、同一次会话、未变更时的整文件重复读取"。

## 范围与预期收益

在 `ReadFile.Run` 中，当请求是整文件读取（无 `offset`/`limit`）、文件当前签名等于该会话此前**完整交付**时的签名，返回一行占用极小的提示而不是全文；签名变化后恢复正常回传。收益是省掉一整轮结果正文及其在后续每次请求中的重复计费，而不是减少请求数。

不做：不改工具 schema、不改系统提示词与固定面预算、不下调 `MaxOutputBytes`、不改 `grep`/`glob`、不改 `edit_file` 的陈旧判定、不对部分读取做去重。

## 验收标准

- **覆盖范围必须精确**：只有此前以整文件方式完整交付过同一签名，才抑制。范围读（带 `offset`/`limit`）既不被抑制，也不能登记为完整覆盖；否则"只读过 400–500 行"会被误判成"整文已读"。`raw: true` 与带行号的整读可共用同一份覆盖记录（两者都交付了每一行），提示里说明如何取回带行号的版本。
- **覆盖不能比 transcript 活得久**：压缩或 `/clear` 之后，模型上下文里已经没有被抑制的那次读取，此时若仍回答"未变更"会把模型困在一个它看不见的文件上。必须在压缩与 `/clear` 时重置覆盖记录（或在提示中给出无条件的取回方式），并用测试钉住所选行为。`fileState` 目前不被 `Compact` 触碰，这条是本次改动的主要风险点。
- 提示要指名文件并给出可执行的重取方式（例如 `read_file({path, offset:1})`），不写"narrow with offset/limit"这类空泛指引；字节数控制在现有首屏标记同一量级。
- code mode 与 classic 都覆盖到：`script` 内的 `read_file` 走同一实现，提示在两种面都能被模型看见。
- 单元测试覆盖：未变更整读 → 提示；文件改动后 → 正文；范围读不受影响；范围读不登记覆盖；`raw`/带行号交替；压缩或 clear 后重新回传正文。
- 按 `docs/design/token-budget.md` 规则 2（先测量）：用 #132 的 harness 形态做前后对比，任务成功率不降且端到端用量下降才保留；若出现补读导致请求数上升，记录为不引入。
- 更新 `docs/developer/tools.md` 中 `read_file` 的说明；不改动提示词与工具 schema，因此固定面预算测试应保持通过。

## 备注

3code 同时把这条规则写进了提示词（"Never re-read a file you already read this session"）。本项不复制那句提示：按 #83/#86/#91 的记录，提示词改动无法可靠移动模型的选择，而机械提示能在模型已经发起重读时当场止损。
