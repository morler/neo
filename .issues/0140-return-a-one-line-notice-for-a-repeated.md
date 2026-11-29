---
id: 140
title: Return a one-line notice for a repeated unchanged whole-file read
status: wontfix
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

## 第二轮：修正措辞后重测（2026-11-29，同日）

第一轮留了一个未验证的解释：提示可能只是**说错了**。它确实说错了，而且原因比措辞更深。

### 根因：code mode 下"正文在对话中"这句话可能是假的

script 工具的返回值才是模型看到的东西；script 内部的 `read_file` 只是把文本返回给脚本，脚本若丢弃它，那些字节从未进入对话。旧文案在这种情况下断言"全文已在本对话中"，是错的。

修正：
- `fileState` 新增 `inTranscript`，只由**顶层**读取置位；`hostTool` 用 `WithScriptCall(ctx)` 标记 script 上下文，`read_file` 据此区分两种来源。
- 提示分两种形态，各自只声明为真的事实：顶层读之后说"副本已在本对话中"；script 内读之后说"本会话读过，但早先的文本不在对话中"。
- 删掉了"refer to that copy"这类可能无法执行的指令。

### 可理解性验证

直接把提示原文贴给模型并只允许一句话作答：

> 这个结果说明 a.txt 自上次读取后没有改动，我之前拿到的全文仍然有效。因此我直接使用会话中已有的内容，不再重复读取；只有确实需要重新读时才传 `offset: 1`。

说明措辞不再是问题。

### 端到端仍反向（`twice` fixture，每臂 7 次，`NEO_REPEAT_READ_NOTICE=1`）

| 臂 | 成功率 | requests | 工具结果字节 | 输入 tokens | notice 次数 |
| --- | ---: | ---: | ---: | ---: | ---: |
| before | 7/7 | **6** (5–7) | 25,467 | **52,383** | 8 |
| after | 7/7 | **10** (5–17) | 28,312 | 90,815 | 15 |

提示触发次数翻倍，说明新文案确实被读到并被响应；但请求 6→10、输入 52k→91k。新增往返不是重复读同一文件：`read_file` 从 3–6 升到 6–10，**`grep` 从 0–2 升到 1–8**——模型被告诉"你已经有了"，就去找第二意见。

### 这排除了什么

第一轮可以把责任归于假声明和坏指令。两者都已修正，模型也证明理解了替换文案，成本不变。剩下的是机制本身：**用提示取代正文，会在后续动作里以确认成本付回去，而这个代价高于正文。**

因此提示路径保持默认关闭；provenance 修正与写入作废覆盖作为独立正确性修复保留。

## 处置：关闭为 wontfix，代码全部回退（2026-11-29）

两轮测量都没有达到预注册判据（任务成功率不降 **且** 端到端用量下降）：用原文案是 requests 6.5→10、输入 37k→52k；修正措辞并使用模型已证明理解的新文案后，仍是 6→10、52k→91k。新增往返不是重复读同一文件，而是 `read_file` 与 `grep` 同时增加——模型被告知已持有文件后，会去找第二意见。

**没有独立的 bug 修复可以留下。** 回退前核对过 `d4044e2`：`fileState.record()` 原本只写 `seen[key] = stamp`；`whole` 覆盖记录、`inTranscript` provenance、`Reset`、`Rewrote`、`WithScriptCall` 全部依附于这个未采纳的功能。`edit_file` 写入后重新盖戳是原有正确行为，不是缺陷。

已回退：`internal/tools/{fs,tool,script,execution}.go`、`internal/agent/agent.go`、`internal/compact/{compact,summarize}.go`、相关测试、`cmd/neo/readfile_raw_test.go`、`docs/developer/tools.md`、`CHANGELOG.md`，删除 `docs/measurements/140-repeat-read-notice/`。

保留的只有这份记录，以及一条可复用的结论：**在一个会用其他工具交叉验证的模型上，"你已经有这个文件了"这类提示会触发确认行为，省下的正文不足以支付它。** 若将来重试，应先测"完全不给建议、只回未变更与行数"的形态，并且仍然用同一套预登记判据。

## Closed
两端测量均未达到判据：修正措辞后 requests 6→10、输入 52k→91k；无独立 bug 修复可留，代码已全部回退
