#include "textflag.h"

// ============================================================================
// 阶段 1-1：cellIndex
//
// 签名：func cellIndex(x, y, w int32) int32
// 栈偏移：x+0(FP) [4B], y+4(FP) [4B], w+8(FP) [4B], (pad 4B), ret+16(FP) [4B]
//
// 实现提示：
//  1. `MOVW x+0(FP), R0`、`MOVW y+4(FP), R1`、`MOVW w+8(FP), R2`
//  2. 可用一条乘加指令 `MADDW R1, R0, R2, R0`（语义：R0 = R0 + R1 * R2），
//     或分两步 `MULW R2, R1, R1` + `ADDW R0, R1, R0`。
//  3. `MOVW R0, ret+16(FP)`、`RET`。
// ============================================================================
TEXT ·cellIndex(SB), NOSPLIT, $0-20
	// TODO: 实现 cellIndex（参照 cmd/refsnake/main.go 中的 cellIndex）
	MOVW $0, ret+16(FP)
	RET

// ============================================================================
// 阶段 1-2：advanceSlot
//
// 签名：func advanceSlot(slot, n int32) int32
// 栈偏移：slot+0(FP) [4B], n+4(FP) [4B], ret+8(FP) [4B]
//
// 实现提示：
//  1. `MOVW slot+0(FP), R0`、`MOVW n+4(FP), R1`
//  2. `ADDW $1, R0, R0`
//  3. `CMPW R1, R0`：若 R0 >= R1 则置 0（可用 `CSEL GE, ZR, R0, R0` 或条件分支 `BLT`）。
//  4. `MOVW R0, ret+8(FP)`、`RET`。
// ============================================================================
TEXT ·advanceSlot(SB), NOSPLIT, $0-12
	// TODO: 实现 advanceSlot（参照 cmd/refsnake/main.go 中的 advanceSlot）
	MOVW $0, ret+8(FP)
	RET

// ============================================================================
// 阶段 1-3：xorshift64
//
// 签名：func xorshift64(state uint64) uint64
// 栈偏移：state+0(FP) [8B], ret+8(FP) [8B]
//
// 实现提示：
//  1. `MOVD state+0(FP), R0`
//  2. 依次做三次移位异或（注意右移必须是无符号逻辑右移 `LSR`，不能用算术右移 `ASR`）：
//     - `LSL $13, R0, R1` + `EOR R1, R0, R0`
//     - `LSR $7, R0, R1`  + `EOR R1, R0, R0`
//     - `LSL $17, R0, R1` + `EOR R1, R0, R0`
//  3. `MOVD R0, ret+8(FP)`、`RET`。
// ============================================================================
TEXT ·xorshift64(SB), NOSPLIT, $0-16
	// TODO: 实现 xorshift64（参照 cmd/refsnake/main.go 中的 xorshift64）
	MOVD $0, ret+8(FP)
	RET

// ============================================================================
// 阶段 1-4：fillByte
//
// 签名：func fillByte(buf *byte, n int32, v byte)
// 栈偏移：buf+0(FP) [8B], n+8(FP) [4B], v+12(FP) [1B]
//
// 实现提示：
//  1. 先用有符号 `MOVW n+8(FP), R1` 读取长度，`CMP $0, R1` + `BLE` 处理 n <= 0 直接返回（不读 buf）。
//  2. `MOVD buf+0(FP), R0`、`MOVBU v+12(FP), R2`。
//  3. 循环写单字节：可用后变址 `MOVB.P R2, 1(R0)`（写 1 字节并令 R0 += 1），
//     配合 `SUBS $1, R1, R1` + `BNE` 循环。
// ============================================================================
TEXT ·fillByte(SB), NOSPLIT, $0-13
	// TODO: 实现 fillByte
	RET
