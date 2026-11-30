---
id: 163
title: Support choice, noul, and score in Neo decision tools
status: closed
priority: medium
labels:
    - feature
    - tools
created: "2026-12-01"
updated: "2026-12-01"
closed: "2026-12-01"
---

## 背景

#159 为 Neo 提供了可选的决策模型工具，首版只支持 `choice`；#161 让同一工具可在主代理的脚本中调用。#162 的 prompt2jev 试验产生了同批 `choice` + `noul` 的真实迁移草案，其中歧义题使用结构化 `instructions`，现有 `decide` 无法无损表达。

## 范围

- 在现有 `decide` 和 `tools.decide` 中支持批量具名 `choice`（选项选择）、`noul`（命题为真的概率）和 `score`（有序等级）。同一调用可混用三种题型，共用显式 `state`，每批只发一次请求，并按问题名返回对应类型的答案。
- 保持既有未写 `type` 的 `choice` 请求及其结果字段和形状不变。新增题型按上游协议返回其有类型的值：`noul` 不追加虚构的 confidence；`score` 保留协议定义的分数及可用元数据，不用 choice 或任意换算替代。确定性阈值和分支留给调用方。
- TypeSafe 和 OpenRouter 的 System One 接入三种原生题型；支持 #162 验证所需的结构化 `instructions`，并按已核实的协议定义题型专属 `criteria`。核实 OpenAI Decisions 的题型和字段支持；支持的原生题型走其独立协议，未支持或无法确认的组合在发请求前报错。文档列出各后端支持矩阵，不静默降级、丢字段、拆批、换后端或回退到聊天模型。
- 复用现有配置、凭据、限额、超时、取消、审批及子调用事件。默认关闭，仍只给主代理；不新增自动路由、权限决策或工作流完成判定，不引入外部 CLI 运行时依赖。

## 验收

- 用本地假端点验证 TypeSafe/OpenRouter 的三题型混合批请求、各自的响应形状及按名归一；按已核实的 OpenAI 能力验证协议转换或明确拒绝，并断言不支持的批次完全不发请求。
- 覆盖省略 `type` 的旧 Choice 用法和结果兼容性、重复题名、未知题型、无效题型字段、缺失或重复答案、题型不符、非有限值及按协议越界的答案。测试顶层和脚本调用，保持主/子代理、审批拒绝及取消行为不变；测试不依赖真实密钥或外网。
- 用 #162 的公开脱敏 fixture 验证结构化 `noul` 和 `choice` 可在同一调用中表达，另加有序 `score` fixture；固定响应只验证协议与分支，不冒充模型实测。更新开发文档，给出混合批示例、兼容规则、各题型答案语义与 provider 支持矩阵。
