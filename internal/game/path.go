package game

// ============================================================================
// 阶段 4：Hamiltonian 环与安全窗口 BFS 混合寻路（对应 path_arm64.s）
// ============================================================================

// buildCycle 在当前 ·gameW × ·gameH（H 为偶数）网格上预计算闭合 Hamiltonian 环，
// 填充 ·cycleNext[cell]（环上的下一格索引）与 ·cyclePos[cell]（环上的访问序号 0..N-1）。
//
// 环路拓扑（以 4×4 为例，数字为 cyclePos 序号）：
//
//	0  15  14  13
//	1   8   9  12
//	2   7  10  11
//	3   4   5   6
//
// 构造步骤：
//  1. 第 0 列从上往下：(0,0) -> (0,1) -> ... -> (0,H-1)；
//  2. 第 1..W-1 列从底行 y=H-1 到顶行 y=0 逐行蛇形折返：
//     - 距底行偶数行（rowFromBottom = 0, 2, ...）从左向右：x = 1 -> W-1；
//     - 距底行奇数行（rowFromBottom = 1, 3, ...）从右向左：x = W-1 -> 1；
//  3. 因为 H 是偶数，顶行 y=0 必为从右向左，终点为格子 1 (1,0)，最后将 cycleNext[1] = 0 闭合。
//
// ABI0 栈布局（TEXT ·buildCycle(SB), NOSPLIT, $0-0）
func buildCycle()

// chooseNextByCycle 返回纯 Hamiltonian 环策略下蛇头的下一格索引：·cycleNext[·body[·headSlot]]。
//
// ABI0 栈布局（TEXT ·chooseNextByCycle(SB), NOSPLIT, $0-4）：
//   - ret+0(FP) : int32 (4B)
func chooseNextByCycle() int32

// forwardDist 计算环序号 a 到 b 的前向环距离：(b - a + gameN) mod gameN。
//
// 调用方保证 0 <= a, b < gameN；汇编中计算 d = b - a，若 d < 0 则 d += gameN，无需除法指令。
//
// ABI0 栈布局（TEXT ·forwardDist(SB), NOSPLIT, $0-12）：
//   - a+0(FP)   : int32 (4B)
//   - b+4(FP)   : int32 (4B)
//   - ret+8(FP) : int32 (4B)
func forwardDist(a, b int32) int32

// bfsSafeWindow 在安全窗口内从当前蛇头搜索到 ·food 的最短路径，返回第一步邻居格索引；无路时返回 -1。
//
// 搜索规则：
//  1. ·visitedStamp 加 1 作为本轮 stamp；将 head = body[headSlot] 入队 ·bfsQueue[0]，
//     设 ·bfsStamp[head] = stamp，·bfsFirst[head] = -1。
//  2. 队列循环（qHead < qTail）：取出 cur = bfsQueue[qHead]，按固定顺序 dir = 0(上), 1(右), 2(下), 3(左)
//     枚举邻居 nb = stepCell(cur, dir)。
//  3. 过滤条件：
//     - nb >= 0（未越界）
//     - ·occ[nb] == 0（未被蛇身占用）
//     - ·bfsStamp[nb] != stamp（本轮未访问）
//     - 1 <= forwardDist(hp, ·cyclePos[nb]) <= foodDist（位于安全窗口内且不越过食物环序号）
//  4. 记录 ·bfsStamp[nb] = stamp；若 cur == head 则 first = nb，否则 first = ·bfsFirst[cur]；
//     写入 ·bfsFirst[nb] = first。
//  5. 若 nb == ·food，立即返回 first；否则将 nb 入队 ·bfsQueue[qTail++]。
//  6. 队列耗尽仍未到达 ·food 时返回 -1。
//
// ABI0 栈布局（TEXT ·bfsSafeWindow(SB), NOSPLIT, $0-12）：
//   - hp+0(FP)       : int32 (4B)
//   - foodDist+4(FP) : int32 (4B)
//   - ret+8(FP)      : int32 (4B)
func bfsSafeWindow(hp, foodDist int32) int32

// chooseNext 综合安全窗口 BFS 与 Hamiltonian 环兜底，返回下一步目标格索引：
//  1. 若 ·food < 0，返回 ·cycleNext[head]。
//  2. 设 hp = ·cyclePos[head]，tp = ·cyclePos[tail]；
//     若 ·length == 1 则 distToTail = ·gameN，否则 distToTail = forwardDist(hp, tp)。
//  3. 计算 foodDist = forwardDist(hp, ·cyclePos[·food])；
//     若 1 <= foodDist < distToTail，调用 bfsSafeWindow(hp, foodDist)，返回值 >= 0 时直接作为下一步。
//  4. 否则返回 ·cycleNext[head]。
//
// ABI0 栈布局（TEXT ·chooseNext(SB), NOSPLIT, $0-4）：
//   - ret+0(FP) : int32 (4B)
func chooseNext() int32

// tick 调用 chooseNext() 选出下一格 nextCell，转换为方向 dirBetween(head, nextCell) 后调用 tickWithDir(dir)。
//
// ABI0 栈布局（TEXT ·tick(SB), NOSPLIT, $0-4）：
//   - ret+0(FP) : int32 (4B)
func tick() int32
