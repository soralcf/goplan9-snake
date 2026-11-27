# AGENTS.md

本文件是本仓库的代理协作说明。

## 1. 项目结构与设计准则

用 Go Plan 9 汇编（`darwin/arm64`）实现自动寻路的终端贪吃蛇：

- **定档参照实现（Golden Reference）**：[`cmd/refsnake/main.go`](cmd/refsnake/main.go)。所有全局数据结构、算法流程和视觉细节已在该文件中定档并验证通过。
- **代码即文档**：不维护独立的 `docs/` 文档目录；函数契约、ABI0 栈帧偏移、寄存器规划和实现提示全部内聚在 `.go`、`.s` 与 `*_test.go` 的代码注释中。[`README.md`](README.md) 是唯一的架构索引与进度清单。
- **代码边界（硬性）**：
  - `cmd/refsnake/` 为独立纯 Go 参照实现，根包与 `internal/` 不得导入 `cmd/refsnake`。
  - 汇编主工程（`main.go`、`internal/consts`、`internal/term`、`internal/game`）的非测试 `.go` 文件只允许：`main` 入口、无函数体的汇编函数声明、供 `go_asm.h` 导出的 `const`、`//go:cgo_import_dynamic`。所有实际逻辑必须在 `*_arm64.s` 或 `*_darwin_arm64.s` 中用汇编实现。

## 2. 分工与交互流程

所有函数声明、单元测试（`*_test.go`）和汇编空壳占位（`*.s`）均已一次性就绪，**不再有确认契约环节**：

| 触发词 | 代理行为 |
|---|---|
| `/next`（或指定条目 ID/函数名） | 按 [`README.md`](README.md)「汇编实现进度清单」选出第一个未勾选条目，直接输出四段式**「本轮学习点」**（不再暂停确认契约） |
| 实现过程中的提问 | 按 **概念 → 数据流/伪代码 → 具体指令/语法** 三级递进提示，回扣对应测试名与 `cmd/refsnake/main.go` 参照逻辑，不直接代写汇编实现 |
| 「验收」 | 运行对应测试、`gofmt -l .`、`go vet ./...`、`go build -o snake .` 并用 `go tool objdump` 检查反汇编；通过后在函数下方追加 `// [优化建议]`，勾选 [`README.md`](README.md) 对应复选框并提交 |
| 「提交」 | 非 `/next` 轮次的显式提交请求 |

### 四段式「本轮学习点」（`/next` 时输出，要点式，不展开成冗长教程）

1. **参照与测试对照**：指向 [`cmd/refsnake/main.go`](cmd/refsnake/main.go) 中对应的参照函数行号，以及 `*_test.go` 中每个测试覆盖的分支。
2. **ABI0 栈布局**：参数与返回值的 `FP` 偏移、`argsize` 以及对齐填充位置。
3. **关键指令**：预计使用的 2–4 条 ARM64 指令及选择理由（不给完整代码）。
4. **常见坑 → 症状**：最易写错的 2–3 处（如 `MOVW` vs `MOVWU`、有符号 vs 无符号分支、保留寄存器、`go vet` 偏移检查）及对应变红的测试名。

## 3. 汇编与验收规范

- **调用约定**：ABI0（`TEXT ·Name(SB), NOSPLIT, $frame-argsize`）；每次修改 `.s` 后必须执行 `go vet ./...` 校验参数名、偏移与 `argsize`。
- **寄存器规则**：通用代码使用 `R0`–`R17`、`R19`–`R26`（其中 `R19`–`R25` 可跨 `SVC $0x80` 和 `BL libc_usleep(SB)` 保存循环变量）；严禁使用 `R18`（平台保留）、`R27`（汇编器临时寄存器）、`R28`（`g`）、`R29`（`FP`）、`R30`（`LR`）。
- **反汇编与优化建议**：验收通过后，用 `go tool objdump` 阅读真实反汇编，在被测汇编函数下方追加 `// [优化建议]` 注释块（按“当前写法 → 可选优化 → 收益/验证”组织，不直接改写用户的汇编指令）。
- **提交规范**：Conventional Commits（`feat|fix|docs|test|refactor|chore(scope): summary`），正文末尾声明 `Agent:` 和 `Model:`。
