# Supercov review archive — 2026-11-28

This is the historical disposition of the full Neo review recorded in
[#137](../../.issues/0137-record-the-full-supercov-review-and-why.md): quality
snapshot `q_3b628ae17288c36e` and security snapshot `q_4099766b715ed815`. Counts,
line lengths, and scores below describe those snapshots or their original
follow-up. They are not current baselines or a new security assessment.

| Finding | Disposition |
| --- | --- |
| Security flags in 9 of 83 files | The review found intended behavior or false positives, consistent with [#34](../../.issues/0034-record-the-supercov-security-audit-and-w.md). Evaluating code is the purpose of the script tool; the constant in `internal/auth/openai.go` is a public OAuth client ID, not a secret. Reuse these dispositions for unchanged findings; recheck if the behavior or trust boundary changes. |
| `long_method` in TUI and agent | Earlier work reduced `Update` from 206 lines to a 19-line dispatcher. The remaining 85-line `runPreparedTool` was a linear sequence with early exits. The review found no benefit worth splitting it further; see [#33](../../.issues/0033-split-the-long-functions-that-supercov-f.md). |
| `god_class` in `internal/tui/model.go` (1,820 lines) | [#29](../../.issues/0029-split-the-oversized-update-and-newmodel.md) addressed the oversized entry points. The remaining shape reflects Bubble Tea's single model; the flag alone did not justify splitting the views. |
| `temporary_field` on model loading flags | `modelChoicesLoaded` and `modelChoicesLoading` belong to one lazy-load lifecycle. The model loader and result handler use them, and switching providers resets both flags and the loader. No defect was found. |
| 20 tests with assertions but no associated coverage evidence | The review checked each case. They covered documentation or CLI text, constant tables, or subprocess behavior such as `TestAgent_ParallelToolPanicChild`. Missing coverage evidence was not proof of a bad test. |
| No coverage evidence for `internal/tools` | The package measured 86.4% separately during the original review. The mixed Go test-package instrumentation failure was later diagnosed and worked around in [#158](../../.issues/0158-restore-supercov-coverage-for-mixed-go-t.md); the wrapped run then recorded evidence from the previously external tests. This does not imply all Supercov instrumentation limitations were fixed. |
| Full quality score 7.3 vs. default 7.0 | The full scope added 123 files. Higher-scoring test files changed the denominator. The snapshot diff found 82 shared files with zero improvements and zero regressions. |
| `primitive_obsession` in 15+ files | Tests made up 45 of the 80 files with findings across checks. The review retained only `internal/approval/matcher.go` as a production follow-up for this check. |

## How to verify a repeat finding

1. Measure Go functions with `go/ast` and the file set's positions for
   `Pos()` and `End()`. Counting lines between declarations with awk also
   counts intervening `const` and `var` blocks. In the original review,
   `programOptions` was 13 lines by AST, not the 167 reported by awk.
2. Do not use `supercov quality patch --base HEAD~N` as a historical commit
   range. The command compares the working tree with a merge base. In the
   clean-main review it reported `No changed source files`. For historical
   score changes, compare snapshots for the intended revisions instead.
3. Run `supercov quality diff <older-snapshot> <newer-snapshot>` before treating
   a score movement as improvement or regression. Compare shared files and
   check additions and removals separately instead of comparing aggregate
   scores with different denominators.
4. Use the default scope for product source. Use `--all` when reviewing tests
   or intentionally broadening the scope. In the full review it also included
   `docs/measurements/` as documentation. Inspect `supercov quality scope`
   rather than assuming that changes in scope reflect changes in quality.
