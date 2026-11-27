# goplan9-snake

用 Go Plan 9 汇编（`darwin/arm64`）从零实现自动寻路的终端贪吃蛇。程序启动后无需键盘输入：蛇在偶数高 Hamiltonian 环的保底下结合安全窗口 BFS 捷径自动寻路吃食物，直至填满整张棋盘。

本项目采用**“Go 定档参照 + 代码内聚注释 + 逐函数补全汇编”**的学习模式：
- **纯 Go 定档参照实现**：[`cmd/refsnake/main.go`](cmd/refsnake/main.go)（可直接运行 `go run ./cmd/refsnake` 观看完整效果，所有数据结构、函数签名与汇编版 1:1 对应）。
- **代码即文档**：不维护冗长的外部设计文档；所有 ABI0 栈帧偏移、寄存器规划、算法不变量与实现提示全部内聚在各包的 `.go`、`.s` 与 `*_test.go` 注释中。

---

## 1. 目录与文件索引

| 路径 | 职责 |
|---|---|
| [`cmd/refsnake/main.go`](cmd/refsnake/main.go) | 纯 Go 定档参照实现（Golden Reference），与汇编版共享相同的数据布局和函数切分 |
| [`cmd/refsnake/main_test.go`](cmd/refsnake/main_test.go) | 参照版整帧渲染与多尺寸满盘通关不变量测试 |
| [`main.go`](main.go) | 汇编版唯一入口（仅调用 `game.Run()`） |
| [`internal/consts/consts.go`](internal/consts/consts.go) | 业务无关的全局底层常量真源（Darwin/arm64 系统调用号、errno、`TIOCGWINSZ`） |
| [`internal/term/term.go`](internal/term/term.go) | Darwin 系统调用与终端控制函数声明及 ABI0 栈布局注释 |
| [`internal/term/term_darwin_arm64.s`](internal/term/term_darwin_arm64.s) | **待补全**：`SVC $0x80` 系统调用、`libc_usleep` 分片睡眠、终端尺寸与 ANSI 屏幕切换 |
| [`internal/term/term_test.go`](internal/term/term_test.go) | 终端与系统调用层单元测试 |
| [`internal/game/prim.go`](internal/game/prim.go) / [`prim_arm64.s`](internal/game/prim_arm64.s) / [`prim_test.go`](internal/game/prim_test.go) | **待补全（阶段 1）**：基础原语（`cellIndex`、`advanceSlot`、`xorshift64`、`fillByte`） |
| [`internal/game/state.go`](internal/game/state.go) / [`state_arm64.s`](internal/game/state_arm64.s) / [`state_test.go`](internal/game/state_test.go) | **待补全（阶段 3）**：NOPTR BSS 全局状态、getters、`stepCell`、`dirBetween`、`spawnFood`、`initGame`、`tickWithDir` |
| [`internal/game/path.go`](internal/game/path.go) / [`path_arm64.s`](internal/game/path_arm64.s) / [`path_test.go`](internal/game/path_test.go) | **待补全（阶段 4）**：Hamiltonian 环（`buildCycle`）与安全窗口 BFS（`forwardDist`、`bfsSafeWindow`、`chooseNext`、`tick`） |
| [`internal/game/render.go`](internal/game/render.go) / [`render_arm64.s`](internal/game/render_arm64.s) / [`render_test.go`](internal/game/render_test.go) | **待补全（阶段 5）**：棋盘几何（`computeBoardSize`）、整数格式化（`appendUint`）、整帧拼装（`buildFrame`、`render`）与主循环（`Run`） |

---

## 2. 汇编实现进度清单

按由浅入深的依赖顺序排列。每完成一个条目并跑通对应测试命令即可勾掉：

### 阶段 1：基础原语（[`internal/game/prim_arm64.s`](internal/game/prim_arm64.s)）
- [ ] **S1-01 `cellIndex`**：二维坐标转一维索引 `y*w + x`（`go test -v ./internal/game -run TestCellIndex`）
- [ ] **S1-02 `advanceSlot`**：环形队列槽位步进 `(slot+1)%n`（`go test -v ./internal/game -run TestAdvanceSlot`）
- [ ] **S1-03 `xorshift64`**：64 位伪随机数步进（`go test -v ./internal/game -run TestXorshift64`）
- [ ] **S1-04 `fillByte`**：连续字节填充（`go test -v ./internal/game -run TestFillByte`）

### 阶段 2：Darwin 系统调用与终端控制（[`internal/term/term_darwin_arm64.s`](internal/term/term_darwin_arm64.s)）
- [ ] **S2-01 `SysWrite`**：循环处理短写与 `EINTR` 的 `SYS_WRITE (4)` 封装（`go test -v ./internal/term -run TestSysWrite`）
- [ ] **S2-02 `SysExit`**：`SYS_EXIT (1)` 进程退出（`go test -v ./internal/term -run TestSysExit`）
- [ ] **S2-03 `SleepUS`**：按 5ms 分片调用 `BL libc_usleep(SB)`（`go test -v ./internal/term -run TestSleepUS`）
- [ ] **S2-04 `SysIoctl`**：`SYS_IOCTL (54)` 封装（`go test -v ./internal/term -run TestSysIoctl`）
- [ ] **S2-05 `TermSize`**：查询 `TIOCGWINSZ` 获取终端行列并带 `24×80` 回退（`go test -v ./internal/term -run TestTermSize`）
- [ ] **S2-06 `TermEnter` / `TermRestore`**：备用屏幕与光标显隐切换（`go test -v ./internal/term -run TestTermEnterAndRestore`）

### 阶段 3：游戏状态与单步状态机（[`internal/game/state_arm64.s`](internal/game/state_arm64.s)）
- [ ] **S3-01 `getters` / `forceFood`**：读取 BSS 标量与数组元素（`getLength`/`getHead`/`getTail`/`getFood`/`getStatus`/`getTicks`/`getCell`/`getBodySlot`/`getCyclePos`/`getCycleNext`/`forceFood`）
- [ ] **S3-02 `stepCell` / `dirBetween`**：四方向网格移动与列边界跨行防御（`go test -v ./internal/game -run TestStepCellAndDirBetween`）
- [ ] **S3-03 `spawnFood`**：随机起点 + 线性扫描空位生成食物（`go test -v ./internal/game -run TestSpawnFood`）
- [ ] **S3-04 `initGame`**：偶数高度截断、状态重置与开局初始化（`go test -v ./internal/game -run TestInitGameAndGetters`）
- [ ] **S3-05 `tickWithDir`**：碰撞检测、吃食物增长、普通移动“先清旧尾再写新头”（`go test -v ./internal/game -run TestTickWithDir`）

### 阶段 4：Hamiltonian 环与安全窗口 BFS（[`internal/game/path_arm64.s`](internal/game/path_arm64.s)）
- [ ] **S4-01 `buildCycle` / `chooseNextByCycle`**：偶数高闭合 Hamiltonian 环构造（`go test -v ./internal/game -run TestBuildCycle`）
- [ ] **S4-02 `forwardDist`**：无除法的前向环距离 `(b - a + N) mod N`（`go test -v ./internal/game -run TestForwardDist`）
- [ ] **S4-03 `bfsSafeWindow`**：安全窗口 `[1, foodDist]` 内的 BFS 最短路首步搜索
- [ ] **S4-04 `chooseNext` / `tick`**：安全窗口 BFS + 环兜底混合决策，通过多尺寸满盘通关测试（`go test -v ./internal/game -run TestFullGameWinAndInvariants`）

### 阶段 5：整帧渲染与主循环（[`internal/game/render_arm64.s`](internal/game/render_arm64.s)）
- [ ] **S5-01 `computeBoardSize`**：由终端尺寸换算偶数高棋盘宽高（`go test -v ./internal/game -run TestComputeBoardSize`）
- [ ] **S5-02 `appendUint`**：无符号整数转十进制 ASCII（`go test -v ./internal/game -run TestAppendUint`）
- [ ] **S5-03 `buildFrame` / `getFrameLen` / `getFrameByte` / `render`**：拼装 HUD、边框、实心方形蛇 `■ ` 与实心菱形食物 `◆ `（`go test -v ./internal/game -run TestBuildFrame`）
- [ ] **S5-04 `Run`**：串联终端探测、分段 Turbo 主循环、满盘停留与终端恢复（运行 `go build -o snake . && ./snake` 实机通关）

---

## 3. 常用命令

```bash
# 1. 运行纯 Go 定档参照版（随时查看目标效果或对比行为）
go run ./cmd/refsnake
go test -v ./cmd/refsnake

# 2. 格式与汇编声明静态检查（每次修改 .s 后必跑 go vet）
gofmt -l .
go vet ./...

# 3. 运行单元测试
go test -v ./internal/term
go test -v ./internal/game

# 4. 反汇编核对真实生成的机器指令
go test -c ./internal/game -o /tmp/game.test
go tool objdump -s 'goplan9snake/internal/game\.<Func>' /tmp/game.test

# 5. 构建并运行汇编版贪吃蛇
go build -o snake . && ./snake
```
