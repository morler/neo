---
id: 164
title: Benchmark explicit read-only file prefetch against default code mode
status: closed
priority: medium
labels:
    - performance
    - measurement
relations:
    related-to:
        - 132
        - 142
created: "2026-12-01"
updated: "2026-12-01"
closed: "2026-12-01"
---

## 背景

Fewer 在模型首轮前提供用户指定的证据，能省掉先调用读取工具的一轮；不能把它相对 Claude Code 的整套节省率外推到 Neo。Neo 默认 code mode 已能用一个 script 读、筛选和返回证据（#132）。本 issue 只验证：同样的显式文件引用提前提供时，是否比现有 script 路径更划算。

## 实验范围

- 复用 #142 的 fixture runner（just bench 或其底层脚本）。对照组用当前默认 code mode；实验组在发送前将用户显式指定的小型文本文件或行范围附入新用户消息，保留原始问题。证据从首轮起可见，后续请求保留同一消息。优先用 fixture 侧原型，不改生产代码、工具 schema、缓存前缀或已发送历史。
- 固定并记录 Neo 版本、模型、provider、推理设置、工作区、缓存条件和每组运行次数（每个场景每组至少 5 次）。只允许预读工作区内所指的普通文本；固定字节和范围上限，标明路径、行号和省略边界。超预算或无法读取时明确回退现有读取路径。不猜路径、不递归目录、不运行命令、不联网，不引入 Fewer 依赖。
- 至少三类 fixture：① 小文件或指定行，首轮证据足以回答；② 超预算，答案位于未预读部分，必须能按原路径回取；③ 无文件引用的短请求，不能触发预读。

## 验收

- 记录逐次结果和中位数：可核验的答案正确性、模型请求数、未缓存输入、缓存写入与读取、输出 token、端到端耗时；如可计价，分列估算费用。provider 未报告的指标标为不可用。不要用工具输出字节数当收益。
- 只有实验组正确性不低于对照组、目标场景请求数中位数至少少 1 次且总 prompt token 下降、两个负对照的请求数和总 prompt token 中位数不增加，才建议产品化；同时报告费用与延迟是否存在反向变化。达不到也算实验完成，记录结果并建议不引入。
- 交付 fixture、可复跑命令和结果报告。不在本 issue 中实现产品功能，也不包含命令输出短视图或跨会话归档。

## 结果

[实验报告和复跑命令](../docs/measurements/164-explicit-file-prefetch/README.md) · [逐次数据](../docs/measurements/164-explicit-file-prefetch/runs.csv)。30/30 次通过评分；目标场景的请求数中位数为 2 → 2，报告的输入 token 为 3,755 → 3,844。不满足产品化门槛，不引入预读。
