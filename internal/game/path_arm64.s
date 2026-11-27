#include "textflag.h"
#include "go_asm.h"

// ============================================================================
// 阶段 4-1：buildCycle & chooseNextByCycle
// ============================================================================

TEXT ·buildCycle(SB), NOSPLIT, $0-0
	// TODO: 实现 buildCycle（参照 cmd/refsnake/main.go 中的 buildCycle）
	RET

TEXT ·chooseNextByCycle(SB), NOSPLIT, $0-4
	// TODO: 实现 chooseNextByCycle（返回 ·cycleNext[·body[·headSlot]]）
	MOVW $0, ret+0(FP)
	RET

// ============================================================================
// 阶段 4-2：forwardDist
//
// 签名：func forwardDist(a, b int32) int32
// 栈偏移：a+0(FP) [4B], b+4(FP) [4B], ret+8(FP) [4B]
//
// 实现提示：
//  1. `MOVW a+0(FP), R0`、`MOVW b+4(FP), R1`
//  2. `SUBW R0, R1, R2`（d = b - a）
//  3. 若 d < 0，加上 ·gameN(SB)（可用 `CMPW $0, R2` + `BGE` 或 `ADDW` + `CSEL LT`）。
//  4. `MOVW R2, ret+8(FP)`、`RET`。
// ============================================================================
TEXT ·forwardDist(SB), NOSPLIT, $0-12
	// TODO: 实现 forwardDist（参照 cmd/refsnake/main.go 中的 forwardDist）
	MOVW $0, ret+8(FP)
	RET

// ============================================================================
// 阶段 4-3：bfsSafeWindow
//
// 签名：func bfsSafeWindow(hp, foodDist int32) int32
// 栈偏移：hp+0(FP) [4B], foodDist+4(FP) [4B], ret+8(FP) [4B]
// ============================================================================
TEXT ·bfsSafeWindow(SB), NOSPLIT, $0-12
	// TODO: 实现 bfsSafeWindow（参照 cmd/refsnake/main.go 中的 bfsSafeWindow）
	MOVW $-1, R0
	MOVW R0, ret+8(FP)
	RET

// ============================================================================
// 阶段 4-4：chooseNext & tick
// ============================================================================

TEXT ·chooseNext(SB), NOSPLIT, $0-4
	// TODO: 实现 chooseNext（参照 cmd/refsnake/main.go 中的 chooseNext）
	MOVW $0, ret+0(FP)
	RET

TEXT ·tick(SB), NOSPLIT, $0-4
	// TODO: 实现 tick（参照 cmd/refsnake/main.go 中的 tick）
	MOVW $0, ret+0(FP)
	RET
