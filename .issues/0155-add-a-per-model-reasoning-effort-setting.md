---
id: 155
title: Add a per-model reasoning effort setting that overrides the global default
status: closed
priority: medium
labels:
    - feature
    - config
created: "2026-11-29"
updated: "2026-11-29"
closed: "2026-11-29"
---

## 背景

目前 reasoning effort 使用一份全局配置作为默认值。希望能在模型配置中单独指定 effort，以便不同模型使用不同档位或数字预算，不必在切换模型后手动重设。现有全局设置见 #111。

## 验收条件

- 模型配置支持可选的 reasoning effort 参数，沿用现有支持的档位和数字预算格式。
- 选中的模型设有 effort 时，模型值覆盖全局默认值；该模型未设置时，回退到全局默认值；两处均未设置时，保持现有后端默认行为。
- 启动或切换模型时，按当前模型重新取值，不沿用上一个模型的配置；TUI 和 `neo run` 的请求采用同样的规则。
- 保持 `--effort` 和 `/effort` 的现有显式覆盖行为，不把它们写入模型级配置。文档说明优先级，测试覆盖显式覆盖、模型覆盖和全局回退。
