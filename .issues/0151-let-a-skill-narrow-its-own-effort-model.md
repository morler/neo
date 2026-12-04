---
id: 151
title: Let a skill narrow its own effort, model, and tool set
status: wontfix
priority: medium
labels:
    - feature
    - prompting
    - config
relations:
    depends-on:
        - 142
created: "2026-11-29"
updated: "2026-12-04"
closed: "2026-12-04"
---

## 背景

skill 目前是纯文本替换，`SKILL.md` 故意没有 schema（`docs/developer/skills.md` 的读法是：写作成本要接近零）。但 effort 已经有两级作用域——`/effort` 会话级、子代理继承。让 `/plan` 用便宜模型、`/review` 用高 effort，是"在文件里配置"而不是"加 prompt"，天然不占固定预算。

## 范围

`SKILL.md` frontmatter 只增加三个键：`effort`、`model`、`allowed-tools`，在该 skill 激活的那一 turn 生效。

## 验收标准

- 未知 frontmatter 键继续被忽略，老 skill 文件行为与今天逐字节相同。
- 三个键全缺省时，激活路径与今天完全一致（用测试钉住）。
- `model` 指向当前 provider 不存在的 model 时，在激活时报错并列出可用值，而不是静默落回默认。
- `allowed-tools` 只能**收窄**本次 turn 的注册表，不能扩权（`tools.Registry.Filter` 已具备该能力）；收窄时必须保持工具列表非空，否则报错，与 #128 同一条原则。
- 用 #142 的 harness 测量 `/review` 配 `effort: high` 的前后对比，记录进 `docs/measurements/`；达不到判据就记录为不引入。
- 文档：`docs/developer/skills.md` 补 frontmatter 表。

## 不做

不加 frontmatter 之外的 skill 配置；不让 skill 改变 provider；不改内置四个 skill 的行为（除非测量支持）。

## Closed
未达到采用门槛：/review 的 low 与 high 均为 5/5，高档中位耗时 19,975 ms，低档 16,000 ms。按验收要求不引入；复现与数据见 docs/measurements/151-skill-effort/README.md。
