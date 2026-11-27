#include "textflag.h"
#include "go_asm.h"

// ============================================================================
// 全局无指针 BSS 段定义（GLOBL ·name(SB), NOPTR, $bytes）
// ============================================================================

// 网格数组与帧缓冲区
GLOBL ·occ(SB), NOPTR, $const_MaxCells            // [32768]uint8   (32 KiB)
GLOBL ·body(SB), NOPTR, $const_MaxCellsBytes4     // [32768]int32   (128 KiB)
GLOBL ·cycleNext(SB), NOPTR, $const_MaxCellsBytes4 // [32768]int32   (128 KiB)
GLOBL ·cyclePos(SB), NOPTR, $const_MaxCellsBytes4  // [32768]int32   (128 KiB)
GLOBL ·bfsQueue(SB), NOPTR, $const_MaxCellsBytes4  // [32768]int32   (128 KiB)
GLOBL ·bfsFirst(SB), NOPTR, $const_MaxCellsBytes4  // [32768]int32   (128 KiB)
GLOBL ·bfsStamp(SB), NOPTR, $const_MaxCellsBytes4  // [32768]int32   (128 KiB)
GLOBL ·frame(SB), NOPTR, $const_FrameBufSize       // [1048576]byte  (1 MiB)

// 8 字节全局状态标量（统一分配 8 字节槽位，避免 4/8 字节混读写踩相邻变量）
GLOBL ·gameW(SB), NOPTR, $8
GLOBL ·gameH(SB), NOPTR, $8
GLOBL ·gameN(SB), NOPTR, $8
GLOBL ·headSlot(SB), NOPTR, $8
GLOBL ·tailSlot(SB), NOPTR, $8
GLOBL ·length(SB), NOPTR, $8
GLOBL ·food(SB), NOPTR, $8
GLOBL ·rngState(SB), NOPTR, $8
GLOBL ·status(SB), NOPTR, $8
GLOBL ·ticks(SB), NOPTR, $8
GLOBL ·foodEaten(SB), NOPTR, $8
GLOBL ·visitedStamp(SB), NOPTR, $8
GLOBL ·termRows(SB), NOPTR, $8
GLOBL ·termCols(SB), NOPTR, $8
GLOBL ·frameLen(SB), NOPTR, $8

// ============================================================================
// 阶段 3-1：状态读取与测试注入（getters & forceFood）
// ============================================================================

TEXT ·getLength(SB), NOSPLIT, $0-4
	// TODO: 返回 ·length(SB)
	MOVW $0, ret+0(FP)
	RET

TEXT ·getHead(SB), NOSPLIT, $0-4
	// TODO: 返回 ·body[·headSlot]（注意 int32 数组下标需左移 2 位 `LSL $2`）
	MOVW $0, ret+0(FP)
	RET

TEXT ·getTail(SB), NOSPLIT, $0-4
	// TODO: 返回 ·body[·tailSlot]
	MOVW $0, ret+0(FP)
	RET

TEXT ·getFood(SB), NOSPLIT, $0-4
	// TODO: 返回 ·food(SB)
	MOVW $0, ret+0(FP)
	RET

TEXT ·getStatus(SB), NOSPLIT, $0-4
	// TODO: 返回 ·status(SB)
	MOVW $0, ret+0(FP)
	RET

TEXT ·getTicks(SB), NOSPLIT, $0-8
	// TODO: 返回 ·ticks(SB)（64 位 int64）
	MOVD $0, ret+0(FP)
	RET

// idx+0(FP) [4B], (pad 4B), ret+8(FP) [1B]
TEXT ·getCell(SB), NOSPLIT, $0-9
	// TODO: 返回 ·occ[idx]（uint8 单字节，`MOVBU`）
	MOVB $0, ret+8(FP)
	RET

// s+0(FP) [4B], (pad 4B), ret+8(FP) [4B]
TEXT ·getBodySlot(SB), NOSPLIT, $0-12
	// TODO: 返回 ·body[s]（int32，`LSL $2` 计算字节偏移）
	MOVW $0, ret+8(FP)
	RET

// c+0(FP) [4B], (pad 4B), ret+8(FP) [4B]
TEXT ·getCyclePos(SB), NOSPLIT, $0-12
	// TODO: 返回 ·cyclePos[c]
	MOVW $0, ret+8(FP)
	RET

// c+0(FP) [4B], (pad 4B), ret+8(FP) [4B]
TEXT ·getCycleNext(SB), NOSPLIT, $0-12
	// TODO: 返回 ·cycleNext[c]
	MOVW $0, ret+8(FP)
	RET

// cell+0(FP) [4B]
TEXT ·forceFood(SB), NOSPLIT, $0-4
	// TODO: 将 cell 写入 ·food(SB)
	RET

// ============================================================================
// 阶段 3-2：stepCell & dirBetween
//
// stepCell 栈偏移：cell+0(FP) [4B], dir+4(FP) [4B], ret+8(FP) [4B]
// dirBetween 栈偏移：from+0(FP) [4B], to+4(FP) [4B], ret+8(FP) [4B]
// ============================================================================

TEXT ·stepCell(SB), NOSPLIT, $0-12
	// TODO: 实现 stepCell（参照 cmd/refsnake/main.go 中的 stepCell）
	MOVW $-1, R0
	MOVW R0, ret+8(FP)
	RET

TEXT ·dirBetween(SB), NOSPLIT, $0-12
	// TODO: 实现 dirBetween（参照 cmd/refsnake/main.go 中的 dirBetween）
	MOVW $-1, R0
	MOVW R0, ret+8(FP)
	RET

// ============================================================================
// 阶段 3-3：spawnFood
//
// 签名：func spawnFood() int32
// 栈偏移：ret+0(FP) [4B]
//
// 实现提示：
//  1. 若 `·length >= ·gameN`，置 `·food = -1` 并返回 -1。
//  2. 读取 `·rngState(SB)` 执行一步 xorshift64 并写回 `·rngState(SB)`。
//  3. 计算起点 `idx = uint64(rngState) % uint64(gameN)`（无符号除法 `UDIV` + `MSUB`）。
//  4. 循环扫描 `gameN` 次：若 `·occ[idx] == 0`，置 `·food = idx` 并返回 `idx`；
//     否则 `idx = (idx + 1 == gameN) ? 0 : idx + 1`。
// ============================================================================
TEXT ·spawnFood(SB), NOSPLIT, $0-4
	// TODO: 实现 spawnFood（参照 cmd/refsnake/main.go 中的 spawnFood）
	MOVW $-1, R0
	MOVW R0, ret+0(FP)
	RET

// ============================================================================
// 阶段 3-4：initGame
//
// 签名：func initGame(w, h int32, seed uint64)
// 栈偏移：w+0(FP) [4B], h+4(FP) [4B], seed+8(FP) [8B]
// ============================================================================
TEXT ·initGame(SB), NOSPLIT, $0-16
	// TODO: 实现 initGame（参照 cmd/refsnake/main.go 中的 initGame）
	RET

// ============================================================================
// 阶段 3-5：tickWithDir
//
// 签名：func tickWithDir(dir int32) int32
// 栈偏移：dir+0(FP) [4B], (pad 4B), ret+8(FP) [4B]
// ============================================================================
TEXT ·tickWithDir(SB), NOSPLIT, $0-12
	// TODO: 实现 tickWithDir（参照 cmd/refsnake/main.go 中的 tickWithDir）
	MOVW $0, ret+8(FP)
	RET
