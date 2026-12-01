---
id: 162
title: Trial prompt2jev as an external Neo skill on one existing prompt
status: closed
priority: medium
labels:
    - skills
relations:
    related-to:
        - 161
created: "2026-11-30"
updated: "2026-11-30"
closed: "2026-11-30"
---

## 目的

用一个现有的「LLM prompt → 解析 JSON → 下游分支」案例，验证 prompt2jev 作为 Neo 外部 skill 是否能产出可评审、可离线验证的决策迁移方案。验证的是技能工作流，不是决策模型的准确率、延迟或成本。

## 试验方法

1. 选一个带现有测试或样本的真实分类或路由任务；记录原 prompt、解析器、分支及正例、负例、歧义和缺失证据样本。对要交给聊天模型的代码和样本先做适当脱敏。
2. 记录 prompt2jev checkout 的 commit。在试验项目的 `.neo/skills/prompt2jev/` 放入或链接上游完整 `skills/prompt2jev/`，保留 `references/`、`assets/`、`scripts/`。重启 Neo，在交互会话中显式运行 `/prompt2jev`，给出待迁移入口和外部技能目录的绝对路径（正文扩展不会注入来源路径）。不使用 `neo run` 做技能发现验证。
3. 要求产出决策契约、原指令拆分表、`request.json`、可运行的目标语言代码骨架、假设和 fixture。将可确定计算留在代码中，明确未知或低置信度的复核路径。用随附 Python 3.10+ CLI 跑 `validate request.json --strict`、`run request.json --dry-run` 和 `code`，再运行适用的语法检查及用固定/模拟决策结果驱动的分支测试。核对下游行为；模拟结果不冒充模型实测。
4. 记录安装与调用步骤、产物、命令结果、人工修订点，以及是否值得继续试用。若草案使用 `noul`、`score` 或结构化描述，注明与 Neo 当前 `choice` 工具的差异，不做静默降级。

## 验收与边界

- 用现有 Neo 技能机制成功发现并调用一次；上游版本、案例、命令和结果可复跑。
- 严格校验、dry-run 和目标语言语法检查通过；用 fixture 对照原有分支，并覆盖歧义和缺失证据的复核路径，记录任何不一致。
- 不发送真实决策 API 请求、不依赖决策 API key、不改 Neo 运行时或内置技能；交互试用仍使用 Neo 配置的聊天模型。#161 的脚本白名单改动与本试验独立，不是前置条件。
