---
id: 153
title: 'run(argv, {timeoutSeconds: n}) is rejected as a bad timeout and silently ignored beside cwd'
status: closed
priority: high
labels:
    - bug
    - tools
relations:
    related-to:
        - 130
        - 139
        - 157
created: "2026-11-29"
updated: "2026-11-30"
closed: "2026-11-29"
---

## 问题

模型照工具描述写 `run([...], {timeoutSeconds: n})` 时，调用必然失败。报错是：

```
error: script threw: Error: run's timeout must be a number of seconds: write run(["prog", "arg"], 10) or run(["prog", "arg"], {timeout: 10})
```

调用方给的 timeout 是合法数字，错的是键名；报错却说"不是秒数"，并让调用方改一个它已经写对的参数。

`timeoutSeconds` 这个名字来自 `script` 工具自己的描述（`internal/tools/script.go:592`）：

```
Start programs with run(["prog", "arg"], timeoutSeconds), ... Add a directory with run(["prog"], {cwd: "...", timeout: n}).
```

相邻两句混用了两种拼写。`docs/developer/tools.md` 只出现 `timeoutSeconds`/`{timeout}`，`CHANGELOG.md:248,344` 只有 `run(argv, timeoutSeconds)`，从未说明对象键必须叫 `timeout`。其余全局（`read_file({path})`、`grep({pattern})`）都用参数名做键，模型据此推出 `{timeoutSeconds: n}` 是必然结果。

## 代码位置

`internal/tools/script_run.go` 的 `runArgs`（:203-230）只读两个键：

- `options["cwd"]`（:206）
- `options["timeout"]`（:215）

`timeoutSeconds` 既不是 `cwd` 也不是 `timeout`，落入下面两条路径之一：

1. 对象里没有 `cwd`：走 :223，返回 `runTimeoutShapeHint`，把"键名不存在"报成"值不可解析"。
2. 对象里有 `cwd`：走 :220-221，`return argv, timeout, dir, nil`，直接使用默认 2 分钟，**不报错也不使用调用方给的值**。

第二条更糟：脚本以为自己限定了超时，实际拿到的是默认值。

## 实测

在本机 neo（nightly-20261128-24ca0b7 之后、含 f417036）的 `script` 里：

```js
run(["pwd"], {timeoutSeconds: 5})                 // THREW: run's timeout must be a number of seconds ...
run(["pwd"], {cwd: "/tmp", timeoutSeconds: 5})   // OK，值被丢弃

run(["bash","-lc","sleep 2"], {cwd: "/tmp", timeoutSeconds: 1})  // 跑满 2051ms
run(["bash","-lc","sleep 2"], {cwd: "/tmp", timeout: 1})         // 1004ms 抛 run exceeded timeout 1s
```

## 真实会话证据

`~/.neo/sessions/*.json` 里命中该报错 20 次（已排除 `grep` 读到源码的假命中），按调用形状分：

| 形状 | 次数 | 结果 |
| --- | --- | --- |
| `{timeoutSeconds: n}` | 11 | 报 timeout 形状错误 |
| `{cwd: ...}` | 7 | #139 的问题，已由 f417036 修复 |
| `{timeout: n}` | 1 | 正常 |
| `{}` | 1 | 正常报形状错误 |

时间跨度 2026-11-25 至 2026-11-29。**f417036（#139，2026-11-29 09:03 本地）之后仍复现两次**：

- `sess_fd12588f436f5209`（02:18Z）：`run(["issues","next",...], {timeoutSeconds: 30})` 等 5 处。
- `sess_eaf65d04fffd7c28`（06:56Z）：`run([...], {timeoutSeconds: 30})`。

说明 #130（接受对象形状）与 #139（读取 cwd）修的是对象形状与 `cwd`，从未对齐键名。

## 为什么测试没拦住

`internal/tools/script_codemode_test.go` 覆盖了 `{timeout}`（:206）、`{}` 与 `{timeout: null}`（:225）、`{cwd}`（:255）、`{cwd: 5}`（:292）。没有一条用例写 `timeoutSeconds`，也没有用例把未知键与 `cwd` 一起传，所以"带 cwd 就静默吃掉落限"这条路径零覆盖。

## 建议修复

1. `runArgs` 把 `timeoutSeconds` 当作 `timeout` 的别名读取：两键都存在时以 `timeout` 为准，二者都不可解析时按现有 `runSeconds` 报错，且报错文本要点名收到的键。
2. 对象里没有可用的 `timeout`/`timeoutSeconds`、但有未知键时，错误文本点名可用的键（`timeout` / `timeoutSeconds` / `cwd`），不要用"不是秒数"掩盖键名错误。仍接受只有 `cwd` 的对象。
3. 统一描述里的拼写：`script.go:592` 的 `run(["prog","arg"], timeoutSeconds)` 与同句 `{cwd, timeout}` 必须指向同一个键名；`docs/developer/tools.md` 的 Command timeouts 小节与 `CHANGELOG.md` 同步。
4. 不认识的键仍按现状忽略（#139 已确立），本次只补别名与报错，不扩展成通用 options 解析。

## 验收标准

- `run(["echo","hi"], {timeoutSeconds: 5}).code` 返回 0，不再报 timeout 形状错误。
- `run(["bash","-lc","sleep 2"], {cwd: "/tmp", timeoutSeconds: 1})` 约 1s 抛 `run exceeded timeout 1s`，而不是跑满。
- `run(["prog","arg"], 10)`、`"10"`、`{timeout: 5}`、`{cwd: "."}` 行为不变。
- `run(["echo","hi"], {})` 与 `run(["echo","hi"], {timeout: null})` 的报错仍点名可写形状，且不把合法键说成非法值。
- 新增单测覆盖 `{timeoutSeconds}`、`{cwd, timeoutSeconds}`、`{timeoutSeconds: "soon"}` 三种形状。
- `go test ./...`、`qlty check` 通过；`TestCodeModeFloorBudget` / `TestScriptFloorBudget` / `TestFixedPromptFloorBudget` 的字节数变化若发生，需在同一提交里更新预算值并说明。

## 不做

不引入通用 options 解析；不改 `run()` 的 argv 形式；不改变 #130/#139 已确立的"明显误推形状直接接受"策略。
