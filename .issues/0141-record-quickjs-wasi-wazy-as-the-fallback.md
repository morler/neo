---
id: 141
title: Record quickjs-wasi + wazy as the fallback engine for the script tool
status: wontfix
priority: low
labels:
    - tools
    - docs
relations:
    related-to:
        - 123
        - 121
        - 129
created: "2026-11-29"
updated: "2026-11-29"
closed: "2026-11-29"
---

## 结论

**不替换 moejs。** 把 QuickJS-NG 编译成 WASI reactor（现成产物 `vercel-labs/quickjs-wasi` 的 `quickjs.wasm`，638 KB）+ `samyfodil/wazy` 记录为**备用方案**，仅在下列触发条件之一成立时才重新评估。

## 为什么记下来

#123 已把 rye / tengo / risor 的否决写进 `docs/design/js-batch-tool.md`，但「用 wasm 运行时替换」这条路只在 #129 里一句带过（「与评估无关，结论是保留 moejs」），没有可复现的结论。本条补上，避免下次从零重开。

## 能力范围（codemode 实际用到的最小面）

从 `internal/tools/script.go`、`script_run.go`、prompt 常量与 `moejs_test.go` 归纳：

- 宿主 API 闭集：`tools.read_file/grep/glob/write_file/edit_file`、`run(argv[, seconds|{timeout,cwd}])`、`console.log/info/warn/error/debug` + `print`
- 结果取「最后一个表达式的值」，字符串原样，其余 JSON
- 一条实例级 `globalThis` 跨调用存活；局部 `const` 每次调用重新声明
- 错误四分类：语法错误 / 抛出 / 超时中断 / 内存超限，且工具错误要能被 `try/catch` 接住
- 语言表面：`const/let`、箭头函数、`for/while`、`.split().filter().join()`、`.find(l => l.includes(...))`、模板字符串、`JSON`、`Math`、`typeof`、`throw new Error`、正则字面量、`try/catch`
- 不需要：`import`、顶层 `await`/`async`、`class`、可选链/空值合并

承重的是 `split/filter/join/find/includes` + 箭头函数 + 正则 + `JSON` + `try/catch`；缺一项，模型最常写的那行就表达不出来——这也是 tengo 被否的理由。

## 备用方案的形状

- guest：`quickjs-wasi` 的 `quickjs.wasm`（WASI reactor，导出 `qjs_*` C API、`__indirect_function_table`、`_initialize`）
- 宿主：`wazy`（纯 Go、Apache-2.0、`CGO_ENABLED=0`）
- 桥接：单个 `env.host_call` 做「名字进、JSON 出」，JS 侧一行包装成 `tools.*`；`env.host_interrupt` 轮询接 `context` 截止时间；`host_module_*` 返回 0 禁掉 `import`

## 实测记录（本机，2026-11-29）

探针落在 `/tmp`，未改仓库：

| 项 | 结果 |
| --- | --- |
| wazy 宿主导入 + reactor `_initialize` | 通过 |
| `globalThis` 跨调用存活 | 通过（`kept2 = 6`） |
| `while(true){}` 在 300 ms 被 `context` 中断 | 通过，报 `InternalError: interrupted` |
| 中断后实例复用 | 通过 |
| 实例化 + `qjs_init` | 约 228 µs |
| guest 初始化后内存 | 约 1.3 MiB |
| prompt 真实示例 `.split("\n").filter(Boolean)` | 通过，输出 `2 matches: ...` |
| `.find(l => l.includes(...))` / 正则 / `JSON` / `Math` | 通过 |
| 宿主错误被 `try/catch` 接住 | 通过 |

体积（同机、`-trimpath -ldflags='-s -w'`）：wazy 本体 +0.65 MiB（1,216,672 → 1,862,031 字节），guest 638 KB，合计约 +1.27 MiB；对比 moejs 的 +5.83 MiB，净省约 4.5 MiB。

## 为什么不现在做

逐条对应 mission 判据：

1. **可验证性下降** —— `describeScriptError` 现在依赖 4 个具体类型（`MemoryLimitError` / `InterruptedError` / `SyntaxError` / `Exception.Name()`）。QuickJS 侧只有 `qjs_is_exception` + 字符串，四分类要改成前缀匹配。`TestScriptErrorClassesStayDistinct` 等 4 条测试会成片红。
2. **内存上限语义变差** —— 从「类型化错误 + 少分配建议」降级为 wasm trap，拿不到建议；且上限值要按页面重新标定。
3. **审批边界降一档** —— 现在审批在 `hostTool` 的 Go 边界，结构上不可绕过；`host_call` 是脚本可见全局名，只能靠 Go 侧名字白名单。
4. **构建不再是单步** —— 638 KB `.wasm` 必须入库（或引入 wasm 构建链），与「一个 `go build` 出单文件」的现有体验有摩擦。
5. **性能只会变慢** —— 每次工具调用约 4 次 wasm 边界穿越 + JSON 编解码；而 `docs/performance.md` 记录的瓶颈是合并率，不是执行速度。
6. **测试面扩大** —— 新增桥协议、wasm 版本钉住、中断、`go:embed` 完整性测试；现有 69 条行为测试里依赖 moejs 特定语义的要逐条重判。

净效果：用「运行期正确性靠字符串匹配」换「4.5 MiB 体积和 1 个依赖」，不是简化。

## 重新评估的触发条件

满足任一条再开新条目，不要凭记忆重开：

- 体积成为硬约束（需要把 stripped 二进制压到 20 MiB 以下），且 4.5 MiB 是决定性的；
- moejs 上游停更、出现无法绕开的安全问题，或 `go.mod` 被迫升级 Go 版本；
- `script` 需要真正的进程/文件系统隔离（wasm 的沙箱边界这时才成为收益而非成本）；
- 出现比 QuickJS 更小、ES2015+ 语义完整、且能编成 WASI reactor 的引擎（MuJS / Duktape 目前卡在 wasm 异常提案；cesanta/mjs 缺 `split` 与正则，已排除）。

## 相关

- #123 引擎语义契约测试与 rye/tengo/risor 否决记录
- #121 事件循环并发（wontfix）
- #129 工具 panic 兜底（其中「用 wago/wazy 替换 eval」那次评估的结论是保留 moejs）
- `docs/design/js-batch-tool.md` 第 3 节

## Closed
备用方案已记录：不替换 moejs，仅在体积硬约束、moejs 停更/安全问题、需要真正隔离，或出现更小且语义完整的 WASI 引擎时重评
