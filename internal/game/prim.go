// Package game 实现自动寻路贪吃蛇的核心逻辑（基础原语、BSS 状态机、Hamiltonian 环、安全窗口 BFS 与整帧渲染）。
//
// # 模块划分（同包共享 NOPTR BSS 与 go_asm.h，避免跨包符号访问开销）
//
//  1. prim.go   / prim_arm64.s   / prim_test.go   ：基础原语（cellIndex、advanceSlot、xorshift64、fillByte）
//  2. state.go  / state_arm64.s  / state_test.go  ：全局 BSS 布局、状态读取、spawnFood、initGame、stepCell、dirBetween、tickWithDir
//  3. path.go   / path_arm64.s   / path_test.go   ：Hamiltonian 环（buildCycle）与安全窗口 BFS（forwardDist、bfsSafeWindow、chooseNext、tick）
//  4. render.go / render_arm64.s / render_test.go ：棋盘几何（computeBoardSize）、整数格式化（appendUint）、整帧拼装（buildFrame、render）与主循环（Run）
//
// 所有函数在 cmd/refsnake/main.go 中均有同名同签名的纯 Go 参照实现可供逐行比照。
package game

// cellIndex 计算二维网格坐标 (x, y) 在宽度为 w 的棋盘上的一维索引：y*w + x（32 位有符号补码运算）。
//
// ABI0 栈布局（TEXT ·cellIndex(SB), NOSPLIT, $0-20）：
//   - x+0(FP)    : int32 (4B)
//   - y+4(FP)    : int32 (4B)
//   - w+8(FP)    : int32 (4B，偏移 12..15 为返回值区前的 8 字节对齐填充)
//   - ret+16(FP) : int32 (4B)
func cellIndex(x, y, w int32) int32

// advanceSlot 将环形队列槽位 slot 在容量 n 下前进一格：若 slot+1 >= n 则归零，否则返回 slot+1。
//
// 调用方保证 n > 0 且 0 <= slot < n；汇编中用加一后比较（ADD + CMP + CSEL/BGE）替代除法取模。
//
// ABI0 栈布局（TEXT ·advanceSlot(SB), NOSPLIT, $0-12）：
//   - slot+0(FP) : int32 (4B)
//   - n+4(FP)    : int32 (4B)
//   - ret+8(FP)  : int32 (4B)
func advanceSlot(slot, n int32) int32

// xorshift64 执行一步 64 位 Xorshift 伪随机数变换：
//
//	state ^= state << 13
//	state ^= state >> 7
//	state ^= state << 17
//
// 0 是吸收态（传入 0 返回 0），调用方负责保证种子非零。
//
// ABI0 栈布局（TEXT ·xorshift64(SB), NOSPLIT, $0-16）：
//   - state+0(FP) : uint64 (8B)
//   - ret+8(FP)   : uint64 (8B)
func xorshift64(state uint64) uint64

// fillByte 将 [buf, buf+n) 连续 n 个字节填充为 v；用于初始化清零和渲染上下边框 '-'。
//
// 行为约定：
//   - n <= 0：空操作，立即返回且不解引用 buf（buf=nil 且 n<=0 合法）。
//   - n > 0 ：严格只写 [buf, buf+n)，不越界写前后相邻字节。
//
// ABI0 栈布局（TEXT ·fillByte(SB), NOSPLIT, $0-13）：
//   - buf+0(FP) : *byte (8B)
//   - n+8(FP)   : int32 (4B)
//   - v+12(FP)  : byte  (1B)
func fillByte(buf *byte, n int32, v byte)
