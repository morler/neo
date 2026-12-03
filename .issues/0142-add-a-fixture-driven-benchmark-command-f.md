---
id: 142
title: Add a fixture-driven benchmark command for the measurements workflow
status: closed
priority: high
labels:
    - feature
    - tooling
    - performance
relations:
    blocks:
        - 151
        - 152
    related-to:
        - 164
        - 165
        - 169
        - 171
created: "2026-11-29"
updated: "2026-12-03"
closed: "2026-11-29"
---

## 背景

`docs/design/token-budget.md` 规则 2 是"Measure before cutting"。#132/#133/#134/#140 四份测量记录全靠手工复现：fixture、harness、逐次原始结果各写一遍，`docs/measurements/` 里每个目录的结构都不完全一样。而 `neo run --json` 已经输出 `requests`、`usage`、`effort`、工具计数与耗时，数据源是现成的。

先把测量变成一条命令，后面每一项扩展才有判断依据。这是本序列的第一项，因为其余各项的"保留/不引入"结论都要引用它。

## 范围

新增 `just bench <fixture-dir>`：fixture 目录下每个 arm 一个子目录，含 `prompt.md` 与可选的 `env`；对每个 arm 重复 N 次（默认 5）`neo run --json`，汇总中位数与范围，写出 `results/runs.csv` 与 `summary.md` 到 `docs/measurements/<id>-<slug>/`。

## 验收标准

- 一条命令产出与 #132 同形态的 `results/runs.csv`：`arm,run,success,requests,input_tokens,output_tokens,cache_read_tokens,cache_creation_tokens,elapsed_ms,tool_result_bytes`。
- 成功判据可声明，至少两种：进程退出码 / 产物文件断言 / 输出正则匹配。判据写在 fixture 里，不写死在脚本中。
- 任一 run 失败时保留该 run 的原始 stdout 与 stderr，供事后判断是模型问题还是环境问题。
- 不新增二进制能力：脚本放在 `scripts/`，不进 `cmd/neo`，不改任何 prompt 字节；`TestFixedPromptFloorBudget` 与 `TestScriptFloorBudget` 必须继续通过（今天实测 8,259/8,500 与 9,971/10,000）。
- 回放一份已有 fixture，中位数落在 #132 记录的同一量级；环境差异写进 `summary.md`，不假装可复现到个位数。

## 不做

不做 CI 性能门禁（`docs/performance.md` 已说明为什么不做可 flaky 的时机门禁）；不做显著性检验；不引入 provider 抽象层。

## 验证记录

- `BENCH_TIMEOUT=2m just bench docs/measurements/142-fixture-benchmark/fixture`：真实回放 #132 的 `narrow-read`，两组各 5 轮，10/10 通过。逐轮 CSV、环境差异和历史对照见 `docs/measurements/142-fixture-benchmark/`。请求、prompt token 与工具结果字节中位数同量级；请求数排序未复现。
- `python3 scripts/test_bench.py -v`：4 项离线测试通过，覆盖默认五轮、工作区隔离、判据、失败留档以及复跑。
- `go test ./...` 通过；两项 prompt 预算实测 8,259/8,500 与 9,971/10,000 字节。未改 Neo 本体。
