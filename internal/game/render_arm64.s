#include "textflag.h"
#include "go_asm.h"

// ============================================================================
// 阶段 5-1：computeBoardSize
//
// 签名：func computeBoardSize(rows, cols, maxW, maxH int32) (w, h int32)
// 栈偏移：rows+0(FP) [4B], cols+4(FP) [4B], maxW+8(FP) [4B], maxH+12(FP) [4B], w+16(FP) [4B], h+20(FP) [4B]
// ============================================================================
TEXT ·computeBoardSize(SB), NOSPLIT, $0-24
	// TODO: 实现 computeBoardSize（参照 cmd/refsnake/main.go 中的 computeBoardSize）
	MOVW $0, w+16(FP)
	MOVW $0, h+20(FP)
	RET

// ============================================================================
// 阶段 5-2：appendUint
//
// 签名：func appendUint(pos int32, v uint64) int32
// 栈偏移：pos+0(FP) [4B], (pad 4B), v+8(FP) [8B], ret+16(FP) [4B]
//
// 实现提示：
//  1. 若 v == 0，写单字节 `'0'` 到 `·frame[pos]`，返回 `pos + 1`。
//  2. 否则循环 `UDIV` / `MSUB` 除以 10 取余数（+'0'），先压入临时缓冲或原地反转，
//     按高位到低位顺序写入 `·frame[pos..]`，返回新 `pos`。
// ============================================================================
TEXT ·appendUint(SB), NOSPLIT, $0-20
	// TODO: 实现 appendUint（参照 cmd/refsnake/main.go 中的 appendUint）
	MOVW $0, ret+16(FP)
	RET

// ============================================================================
// 阶段 5-3：buildFrame、getFrameLen、getFrameByte & render
// ============================================================================

TEXT ·buildFrame(SB), NOSPLIT, $0-0
	// TODO: 实现 buildFrame（参照 cmd/refsnake/main.go 中的 buildFrame）
	RET

TEXT ·getFrameLen(SB), NOSPLIT, $0-4
	// TODO: 返回 ·frameLen(SB)
	MOVW $0, ret+0(FP)
	RET

// idx+0(FP) [4B], (pad 4B), ret+8(FP) [1B]
TEXT ·getFrameByte(SB), NOSPLIT, $0-9
	// TODO: 返回 ·frame[idx]
	MOVB $0, ret+8(FP)
	RET

TEXT ·render(SB), NOSPLIT, $0-0
	// TODO: 调用 ·buildFrame(SB) 并通过 goplan9snake/internal/term·SysWrite(SB) 写到 fd=1
	RET

// ============================================================================
// 阶段 5-4：Run 主循环
// ============================================================================

TEXT ·Run(SB), NOSPLIT, $0-0
	// TODO: 实现 Run（参照 cmd/refsnake/main.go 中的 Run）
	RET
