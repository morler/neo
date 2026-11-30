---
id: 158
title: Restore Supercov coverage for mixed Go test packages in internal/tools
status: closed
priority: medium
labels:
    - bug
    - tooling
relations:
    related-to:
        - 82
        - 137
created: "2026-11-30"
updated: "2026-11-30"
closed: "2026-11-30"
---

## 问题

在 Neo 提交 `469939e` 运行 `supercov -- go test ./...`（Supercov 4.29.19），命令退出 1。`internal/tools` 同时包含内部测试（`package tools`）和外部测试（`package tools_test`）。Supercov 改写了外部测试，让它们调用 `__supercovTest`，但只在内部包生成该函数，导致外部测试编译失败。运行 `run_f25b82c13c0a636c` 明确报告 `internal/tools` 没有写入覆盖证据；本轮全项目结果只能用于诊断。

对照：`go test -cover ./...` 全部通过，`internal/tools` 的语句覆盖率为 88.3%。#82 已通过最小模块验证：仅内部测试或仅外部测试时不触发，二者并存时触发。当前限制记录在 `docs/developer/code-quality.md`。

## 验收条件

- `supercov -- go test ./...` 退出 0，且保存的运行报告确认 `internal/tools` 的测试成功写入覆盖证据，不再报告该包缺失或 `undefined: __supercovTest`。
- `go test ./...` 全部通过；不得通过跳过测试、排除 `internal/tools` 或放宽原有测试断言来让插桩通过。
- 更新 `docs/developer/code-quality.md`，说明实际修法、所需 Supercov 版本（如适用）及验证命令。

## 验证结果

- 将 11 个外部测试文件并入 `package tools`，只修改包声明、自导入与 Go 引用；修复前后 `internal/tools` 的 180 个测试名称完全一致。
- `go test -count=1 ./...` 全部通过。
- `supercov -- go test ./...` 退出 0，不再报告包缺失或 `__supercovTest` 编译错误。运行 `run_c832a1b85e99468c` 记录了原外部测试 `TestCodeModeSubCallIDsAreUniqueAcrossToolsAndRun` 的 344 次命中。
- Supercov 仍报告其他文件的插桩限制；本次只修复 `internal/tools` 整包无证据的问题。
