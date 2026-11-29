---
id: 139
title: run(argv, {cwd, timeout}) rejects or silently ignores cwd
status: closed
priority: high
labels:
    - bug
    - tools
relations:
    related-to:
        - 153
created: "2026-11-29"
updated: "2026-11-29"
closed: "2026-11-29"
---

## 问题

模型在 `script` 里想换目录执行，写：

```js
run(["ls", "-la"], {cwd: "/home/msc802/code/vlang/v-analyzer"})
```

得到：

```
error: script threw: Error: run's timeout must be a number of seconds: write run(["prog", "arg"], 10) or run(["prog", "arg"], {timeout: 10})
```

真实命中：会话 `sess_5bb90bf313b67140`（2026-11-29 08:55，cwd `/home/msc802/code/vlang/v-analyzer`）。模型下一次调用补上 `timeout: 30` 后成功，说明它把 `cwd` 当成合法选项，只是被报错挡住了。

现状（`internal/tools/script_run.go:193-212`）：对象里只读 `timeout`。有 `timeout` 时，`cwd` 等其余键被**静默忽略**，命令实际在脚本目录执行——脚本以为换了目录，实际没有。没有 `timeout` 时，整个对象被当成形状错误拒绝。

两条都糟：一条报错误导（用户写的是 `cwd`，报的却是 timeout），一条静默改变语义（`{cwd: "/x", timeout: 5}` 会在错误目录跑）。

## 建议

- 对象里同时接受 `timeout` 与 `cwd`：`timeout` 走现有 `runSeconds`；`cwd` 非空字符串按脚本目录（`s.CWD`）解析，与 `resolvePath` 同一约定。
- 对象里两个键都没有（或 `cwd` 不是字符串/为空）时报错点名可用形状，并区分"没有 timeout"与"cwd 无效"，不要用 timeout 的报错掩盖 cwd 的错误。
- 不认识的键仍按现状忽略；这次只补 `cwd`，不扩展成通用 options 解析。
- `codeModeSpec` 的描述里补一句 `run` 接受 `{cwd, timeout}`，让模型不必靠报错学习。

## 验收标准

- `run(["pwd"], {cwd: "/tmp"}).stdout` 返回 `/tmp`。
- `run(["pwd"], {cwd: "sub", timeout: 5})` 相对脚本目录解析。
- `run(["echo","hi"], {cwd: "."})` 不再因为没有 `timeout` 而报 timeout 错误。
- `run(["echo","hi"], {})` 报错仍点名 `{timeout: 10}`（或 `{cwd, timeout}`）。
- `run(["echo","hi"], 10)`、`"10"`、`{timeout: 5}` 行为不变。
- `go test ./...`、`qlty check` 通过。
