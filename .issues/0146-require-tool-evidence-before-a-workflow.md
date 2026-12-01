---
id: 146
title: Require tool evidence before a workflow item can be marked done
status: closed
priority: medium
labels:
    - feature
    - tools
relations:
    depends-on:
        - 143
        - 145
created: "2026-11-29"
updated: "2026-12-01"
closed: "2026-12-01"
---

## 背景

workflow 项标 `done` 全凭模型自述。mission 要 "evidence for completed work"，而这是当前最便宜的一处缺口：拒绝路径不常驻，只在模型提前宣布完成时出现。

## 范围

`workflow` 工具新增可选字段 `requires_evidence: true`。标 `done` 时若本 turn 没有可作证据的工具调用（成功的 `run`/`bash`，或 `write_file`/`edit_file`），返回 `ok:false` 结果并给出 `next` 指令，而不是 Go error——与 `goal` 工具已确立的约定一致。

## 验收标准

- 无证据时 `done` 被拒绝：项保持 `running`，结果是 `ok:false` 加一条可执行的 `next`。
- 有证据时行为与今天完全一致。
- 未标 `requires_evidence` 的项完全不受影响（默认 `false`），且这个默认不能靠模型猜——schema 描述写明。
- 提示只出现在失败路径，`TestFixedPromptFloorBudget` 与 `TestScriptFloorBudget` 不变。
- 单元测试：有证据通过、无证据拒绝、默认放行、拒绝后补证据再 `done` 通过。
- 文档：`docs/developer/tools.md` 的 `workflow` 行补该字段。

## 不做

不判断"证据质量"（不解析测试输出是否通过）；不把证据存进 session；不让该字段影响 checklist 的显示顺序。

## 验证记录

- 单元测试覆盖默认放行、无证据时拒绝且不发送状态变更、成功后重试、回合隔离，以及非零退出、只读和失败编辑不计入证据。
- 本地模拟供应商驱动真实 TUI，确认模型收到带 `next` 的 `ok:false`，然后以成功命令补证据并保存完成状态；定向用例连续通过 15 次。
- `go test ./...`、`go test -race ./...`、`go vet ./...` 通过；固定提示预算仍为 8,259 和 9,971 字节，两个预算上限未改。
