---
id: 140
title: Return a one-line notice for a repeated unchanged whole-file read
status: closed
priority: medium
labels:
    - tools
    - performance
created: "2026-11-29"
updated: "2026-11-29"
closed: "2026-11-29"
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


## 结果记录（2026-11-29）

完整记录、fixture、harness、逐次原始结果：`docs/measurements/140-repeat-read-notice/`（`results/runs.csv`）。

**环境**：`provider: commandcode` / `deepseek/deepseek-v4.1-flash` / `reasoning_effort: low`，code mode + `features.script: true`。两臂只有二进制不同：`before` 是 `HEAD` 的干净 worktree，`after` 带本次改动。**该后端不报告缓存分项**，所有运行 `cache_creation_tokens = 0`、`cache_read_tokens = 0`。

**机制先验证**：同一轮内连续两次读同一文件，第一次返回 14,715 字节正文，第二次返回 213 字节提示。提示在它该出现的地方出现了。

**两组 fixture**：`once` 是一个 13 KB 的 dossier，端口写在小标题下的散文里；`twice` 中 `key.md` 规定跨 `vault.md` 与 `ledger.md` 的三步阅读顺序，端口由 vault 的三个数字位拼成，逼出"读完再回读"。

### twice（每臂 6 次，中位数，括号为范围）

| 臂 | 成功率 | requests | 工具结果字节 | 输入 tokens | notice 次数 |
| --- | ---: | ---: | ---: | ---: | ---: |
| before | 6/6 | **6.5** (4–7) | 17,734 (10,232–45,667) | **37,078** (24,168–51,406) | 6 |
| after | 6/6 | **10** (4–12) | 18,136 (10,805–28,068) | 51,904 (29,948–112,551) | 9 |

提示确实触发（after 9 次 vs before 6 次），最坏工具结果从 45 KB 降到 28 KB，范围收窄。但计费相关的每一列都反向：requests 中位 6.5 → 10，输入 +40%。模型把"你的副本已在上下文中"理解成"去别处重建答案"，于是多花往返。

工具字节中位数并未下降（17.7 KB → 18.1 KB）。下降的是最坏情况——与 #133 同一种形态：稳定性收益，不是节省。

### once（早一轮，每臂 5 次）

requests 7 (4–10) vs 6 (5–12)，工具字节 29,998 vs 31,676，输入 56,872 vs 58,986，两臂完全重叠，且十次运行里 `notice` 全为 0：该任务下模型本来就窄读或不重读，提示无事可做。fixture 替换后那批 run 文件已删除，数字保留在报告里，作为改用 `twice` 的理由。

### 真实会话里的触发频率

本机 144 个已存会话、507 次整文件读取中，**164 次（32.3%）是"同一路径已整读且之后未被写入"的重复**——正是提示触发的条件；17 个会话命中，最高一个 85 次读里有 51 次。事件在真实工作里很常见，所以机制值得建；但任务级实验说明它不免费。

### 结论：不引入

预注册判据是"任务成功率不降且端到端用量下降才保留；若出现补读导致请求数上升，记录为不引入"。成功率保持（6/6、10/10），端到端用量没有下降：在真正触发提示的 fixture 上 requests 6.5 → 10、输入 37k → 52k，连工具字节中位数都没降；在另一个 fixture 上测得零效果。

因此提示路径**默认关闭**（`fileState.NoticeRepeats`，`ReadFile.EnableRepeatNotice` 可开），不进入任何默认会话。状态本身仍然维护，因为它承载了一个独立的正确性修复。

### 保留的部分

- **`edit_file`/`write_file` 写入后作废"整文已读"标记**。这是一个独立缺陷：此前写入会把新内容盖戳为"已看过"，导致后续整文读取可能被告知"副本是最新的"，而模型从未收到编辑写入的字节。单测 `TestReadFile_EditInvalidatesWholeCoverage` 钉住。
- **覆盖不跨 transcript**：`/clear` 与真正改写了消息的压缩都会重置（`compact.Result.Rewrote` + `Agent.ReadStateReset`），单测三例分别覆盖 clear、改写压缩、空操作压缩。
- **范围读不登记整文覆盖**，`raw` 与带行号整读共用覆盖，均有测试。

### 后续可试方向

失败在"后续动作"而非提示本身。两个更窄的形态值得再跑：只报字节数与行数、不给"参考它"的建议（去掉模型过度执行的指令）；或把记录限制在**单个 turn 内**（跨 turn 时模型已经走远，且 turn 内不可能发生压缩）。
