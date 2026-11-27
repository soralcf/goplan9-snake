package game

// ============================================================================
// 全局常量（自动导出到本包 go_asm.h，汇编中以 const_Name 引用）
// ============================================================================

const (
	// 静态网格容量上限（所有网格数组按 MaxCells 静态分配，运行时仅使用前 N = W*H 项）。
	MaxW           = 256
	MaxH           = 128
	MaxCells       = MaxW * MaxH  // 32768 格（uint8 数组字节大小）
	MaxCellsBytes4 = MaxCells * 4 // 131072 字节（int32 数组字节大小）
	FrameBufSize   = 1 << 20      // 1048576 字节（1 MiB 整帧输出缓冲区）

	// 默认演示棋盘尺寸上限与最小合法尺寸。
	DefaultDemoMaxW = 14
	DefaultDemoMaxH = 14
	MinW            = 4
	MinH            = 4

	// 移动方向编码（上 0、右 1、下 2、左 3；BFS 邻居遍历也固定按此顺序）。
	DirUp    = 0
	DirRight = 1
	DirDown  = 2
	DirLeft  = 3

	// 单步 tick 返回状态码。
	StatusMoved = 0 // 普通移动（未吃食物，旧尾腾出、新头写入）
	StatusAte   = 1 // 吃到食物（尾巴不动、新头写入，length+1，已生成新食物）
	StatusWin   = 2 // 满盘通关（吃到最后一颗食物后 length == N，food = -1）
	StatusDead  = 3 // 游戏失败（撞墙越界或撞到自身占用格）

	// DefaultSeed 是 Xorshift64 的默认非零种子（seed == 0 时回退到此值）。
	DefaultSeed uint64 = 0x9E3779B97F4A7C15

	// 主循环时间参数（微秒）。
	BaseDelayUS = 18000  // 前期每步基础睡眠 18ms
	MidDelayUS  = 4500   // 中期（length >= N/2）每 4 步渲染一次的睡眠 4.5ms
	LateDelayUS = 1800   // 后期（length >= 3N/4）每 12 步渲染一次的睡眠 1.8ms
	WinHoldUS   = 600000 // 满盘通关帧停留时长 600ms

	// 棋盘格子 UTF-8 小端常量（arm64 为小端序，一条 MOVW/MOVH 即可写入整格字节）：
	//   - "■ " = 0xE2, 0x96, 0xA0, 0x20 -> 小端 uint32 0x20A096E2
	//   - "◆ " = 0xE2, 0x97, 0x86, 0x20 -> 小端 uint32 0x208697E2
	//   - "  " = 0x20, 0x20             -> 小端 uint16 0x2020
	GlyphSnakeLE = 0x20A096E2
	GlyphFoodLE  = 0x208697E2
	GlyphEmptyLE = 0x2020
)

// ============================================================================
// 状态读取与测试注入接缝（对应 state_arm64.s）
// ============================================================================

func getLength() int32           // 返回当前蛇长 ·length ($0-4)
func getHead() int32             // 返回当前蛇头所在格索引 body[headSlot] ($0-4)
func getTail() int32             // 返回当前蛇尾所在格索引 body[tailSlot] ($0-4)
func getFood() int32             // 返回当前食物所在格索引 ·food，无食物为 -1 ($0-4)
func getStatus() int32           // 返回最近一次状态码 ·status ($0-4)
func getTicks() int64            // 返回累计 tick 数 ·ticks ($0-8)
func getCell(idx int32) uint8    // 返回 ·occ[idx] 占用状态 ($0-9: idx+0, ret+8)
func getBodySlot(s int32) int32  // 返回 ·body[s] 槽位值 ($0-12: s+0, ret+8)
func getCyclePos(c int32) int32  // 返回 ·cyclePos[c] 环序号 ($0-12: c+0, ret+8)
func getCycleNext(c int32) int32 // 返回 ·cycleNext[c] 环后继格 ($0-12: c+0, ret+8)
func forceFood(cell int32)       // 测试专用：强制将 ·food 设为 cell ($0-4: cell+0)

// ============================================================================
// 网格步进、食物生成、初始化与单步状态机（对应 state_arm64.s）
// ============================================================================

// stepCell 计算从格子 cell 沿方向 dir (0..3) 走一步的目标格索引；越界或非法方向返回 -1。
//
// 关键边界：
//   - x = cell % gameW, y = cell / gameW（arm64 可用 `SDIVW` 求商 y，再用 `MSUBW` 求余数 x = cell - y*W）。
//   - 左右移动必须检查 x == 0（左移越界）与 x+1 >= gameW（右移越界），防止一维索引跨行！
//
// ABI0 栈布局（TEXT ·stepCell(SB), NOSPLIT, $0-12）：
//   - cell+0(FP) : int32 (4B)
//   - dir+4(FP)  : int32 (4B)
//   - ret+8(FP)  : int32 (4B)
func stepCell(cell, dir int32) int32

// dirBetween 返回从格子 from 到相邻格子 to 的方向编码（0..3）；不相邻时返回 -1。
//
// ABI0 栈布局（TEXT ·dirBetween(SB), NOSPLIT, $0-12）：
//   - from+0(FP) : int32 (4B)
//   - to+4(FP)   : int32 (4B)
//   - ret+8(FP)  : int32 (4B)
func dirBetween(from, to int32) int32

// spawnFood 推进一次 ·rngState，以 uint64(rngState) % uint64(gameN) 为起点循环线性扫描 gameN 格，
// 将遇到的第一个 occ[idx] == 0 的空位设为 ·food 并返回；若 length >= gameN 或无空位则置 ·food = -1 并返回 -1。
//
// ABI0 栈布局（TEXT ·spawnFood(SB), NOSPLIT, $0-4）：
//   - ret+0(FP) : int32 (4B)
func spawnFood() int32

// initGame 初始化或重置整局游戏状态：
//  1. w 夹到 [2, MaxW]，h 夹到 [2, MaxH] 且清除最低位（`BIC $1, Rh`）强制偶数；计算 gameN = w * h。
//  2. 清零 occ[0..gameN) 与 bfsStamp[0..gameN)，重置 visitedStamp = 0。
//  3. headSlot = 0, tailSlot = 0, length = 1, body[0] = 0, occ[0] = 1。
//  4. status = StatusMoved (0), ticks = 0, foodEaten = 0。
//  5. seed == 0 时将 ·rngState 设为 const_DefaultSeed，否则设为 seed。
//  6. 调用 buildCycle() 构造 Hamiltonian 环，再调用 spawnFood() 生成第一颗食物。
//
// ABI0 栈布局（TEXT ·initGame(SB), NOSPLIT, $0-16）：
//   - w+0(FP)    : int32  (4B)
//   - h+4(FP)    : int32  (4B)
//   - seed+8(FP) : uint64 (8B)
func initGame(w, h int32, seed uint64)

// tickWithDir 按给定方向 dir 推进一拍状态机，更新 ·status 并返回状态码：
//  1. 若当前 ·status 已是 StatusWin 或 StatusDead，直接返回 ·status。
//  2. 由 head = body[headSlot] 和 dir 计算 next = stepCell(head, dir)；若 next < 0 则置 StatusDead 并返回。
//  3. 碰撞判定：设 willEat = (next == food)，tail = body[tailSlot]；
//     若 occ[next] != 0 且 (willEat || next != tail)，则置 StatusDead 并返回。
//  4. ·ticks 加 1。
//  5. 若 willEat：
//     - occ[next] = 1，headSlot = advanceSlot(headSlot, gameN)，body[headSlot] = next，length++，foodEaten++；
//     - 若 length == gameN：置 food = -1、status = StatusWin 并返回 StatusWin；
//     - 否则调用 spawnFood()，置 status = StatusAte 并返回 StatusAte。
//  6. 若 !willEat（普通移动）：
//     - 必须【先清旧尾】：occ[tail] = 0，tailSlot = advanceSlot(tailSlot, gameN)；
//     - 【再写新头】：occ[next] = 1，headSlot = advanceSlot(headSlot, gameN)，body[headSlot] = next；
//     - 置 status = StatusMoved 并返回 StatusMoved。
//
// ABI0 栈布局（TEXT ·tickWithDir(SB), NOSPLIT, $0-12）：
//   - dir+0(FP) : int32 (4B，偏移 4..7 为返回值区前的对齐填充)
//   - ret+8(FP) : int32 (4B)
func tickWithDir(dir int32) int32
