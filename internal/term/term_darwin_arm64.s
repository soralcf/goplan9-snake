#include "textflag.h"
#include "go_asm.h"

// ============================================================================
// 数据段与 BSS 段定义
// ============================================================================

// ·winsize 存放 ioctl(TIOCGWINSZ) 写入的 8 字节 struct winsize：
//   +0: ws_row    (uint16, 2B)
//   +2: ws_col    (uint16, 2B)
//   +4: ws_xpixel (uint16, 2B)
//   +6: ws_ypixel (uint16, 2B)
GLOBL ·winsize(SB), NOPTR, $8

// ·ansiEnter 只读常量数据："\x1b[?1049h\x1b[?25l\x1b[H\x1b[2J"（18 字节）
DATA ·ansiEnter+0(SB)/8, $"\x1b[?1049h"
DATA ·ansiEnter+8(SB)/8, $"\x1b[?25l\x1b["
DATA ·ansiEnter+16(SB)/2, $"H\x1b"
DATA ·ansiEnter+18(SB)/3, $"[2J"
GLOBL ·ansiEnter(SB), RODATA|NOPTR, $21

// ·ansiRestore 只读常量数据："\x1b[?25h\x1b[?1049l"（14 字节）
DATA ·ansiRestore+0(SB)/8, $"\x1b[?25h\x1b["
DATA ·ansiRestore+8(SB)/6, $"?1049l"
GLOBL ·ansiRestore(SB), RODATA|NOPTR, $14

// ============================================================================
// 阶段 2-1：SysWrite
//
// 签名：func SysWrite(fd int32, buf *byte, n int32) int64
// 栈偏移：fd+0(FP) [4B], buf+8(FP) [8B], n+16(FP) [4B], ret+24(FP) [8B]
//
// 实现提示：
//  1. 有符号读取 n：`MOVW n+16(FP), R22`（自动符号扩展为 64 位），`CMP $0, R22` + `BLE` 处理 n <= 0 返回 0。
//  2. 保存循环状态到 callee-saved 寄存器：R19=fd, R20=buf 指针, R21=原始 n（用于成功返回）, R22=剩余字节 rem。
//  3. 循环体内设置 R0=R19, R1=R20, R2=R22, R16=$const_SYS_WRITE，执行 `SVC $0x80`。
//  4. `BCS` 跳错误分支：若 `CMP $const_EINTR, R0` 相等则跳回循环重试；否则 `NEG R0, R0` 写回 ret+24(FP)。
//  5. `CBZ R0, ...` 处理单次写 0 字节（返回 -$const_EIO）；否则 R20 += R0, R22 -= R0，`CBNZ R22` 继续循环。
// ============================================================================
TEXT ·SysWrite(SB), NOSPLIT, $0-32
	// TODO: 实现 SysWrite（参照 cmd/refsnake/main.go 中的 sysWrite）
	MOVD $0, ret+24(FP)
	RET

// ============================================================================
// 阶段 2-2：SysExit
//
// 签名：func SysExit(code int32)
// 栈偏移：code+0(FP) [4B]
//
// 实现提示：
//  1. `MOVW code+0(FP), R0`
//  2. `MOVD $const_SYS_EXIT, R16`
//  3. `SVC $0x80`
// ============================================================================
TEXT ·SysExit(SB), NOSPLIT, $0-4
	// TODO: 实现 SysExit（参照 cmd/refsnake/main.go 中的 sysExit）
	RET

// ============================================================================
// 阶段 2-3：SleepUS
//
// 签名：func SleepUS(usec int32)
// 栈偏移：usec+0(FP) [4B]
//
// 实现提示：
//  1. 本函数内部要调用 `BL libc_usleep(SB)`，会覆盖 LR (R30)，因此帧大小设为 $16-4
//     （Go 汇编器会自动生成保存/恢复 LR 的序言与尾声，且满足 arm64 16 字节栈对齐）。
//  2. `MOVW usec+0(FP), R19`（R19 在 C ABI 中是 callee-saved，跨 BL 调用不会被改写）。
//  3. 循环：若 `CMP $0, R19` + `BLE` 则返回；否则取 `chunk = min(R19, $const_SleepChunkUS)` 放入 R0，
//     `SUB R0, R19, R19` 扣减剩余微秒，再 `BL libc_usleep(SB)`。
// ============================================================================
TEXT ·SleepUS(SB), NOSPLIT, $16-4
	// TODO: 实现 SleepUS（参照 cmd/refsnake/main.go 中的 sleepUS）
	RET

// ============================================================================
// 阶段 2-4：SysIoctl
//
// 签名：func SysIoctl(fd int32, req uint64, arg *byte) int32
// 栈偏移：fd+0(FP) [4B], req+8(FP) [8B], arg+16(FP) [8B], ret+24(FP) [4B]
//
// 实现提示：
//  1. `MOVW fd+0(FP), R0`、`MOVD req+8(FP), R1`、`MOVD arg+16(FP), R2`
//  2. `MOVD $const_SYS_IOCTL, R16`、`SVC $0x80`
//  3. `BCS` 失败时 R0 已是正 errno；`BCC` 成功时将 R0 置 0；最后 `MOVW R0, ret+24(FP)`。
// ============================================================================
TEXT ·SysIoctl(SB), NOSPLIT, $0-28
	// TODO: 实现 SysIoctl（参照 cmd/refsnake/main.go 中的 sysIoctl）
	MOVW $0, ret+24(FP)
	RET

// ============================================================================
// 阶段 2-5：TermSize
//
// 签名：func TermSize() int64
// 栈偏移：ret+0(FP) [8B]
//
// 实现提示：
//  1. 对 fd=1 执行 ioctl：`MOVD $1, R0`、`MOVD $const_TIOCGWINSZ, R1`、`MOVD $·winsize(SB), R2`、
//     `MOVD $const_SYS_IOCTL, R16`、`SVC $0x80`。
//  2. `BCS` 跳回退分支；成功则用 `MOVHU` 从 `·winsize(SB)` 偏移 0 和 2 读出 uint16 的 rows 和 cols。
//  3. 若 rows == 0 (`CBZ`) 或 cols == 0 (`CBZ`)，同样跳回退分支（rows=$const_FallbackRows, cols=$const_FallbackCols）。
//  4. 打包返回：`LSL $32, R_rows, R0` + `ORR R_cols, R0, R0` -> `MOVD R0, ret+0(FP)`。
// ============================================================================
TEXT ·TermSize(SB), NOSPLIT, $0-8
	// TODO: 实现 TermSize（参照 cmd/refsnake/main.go 中的 termSize）
	MOVD $0, ret+0(FP)
	RET

// ============================================================================
// 阶段 2-6：TermEnter & TermRestore
//
// 签名：func TermEnter(fd int32) / func TermRestore(fd int32)
// 栈偏移：fd+0(FP) [4B]
//
// 实现提示：
//  - `TermEnter` 向 fd 写入 `·ansiEnter(SB)`（共 21 字节："\x1b[?1049h\x1b[?25l\x1b[H\x1b[2J"）；
//  - `TermRestore` 向 fd 写入 `·ansiRestore(SB)`（共 14 字节："\x1b[?25h\x1b[?1049l"）。
//  - 可在栈上开辟 32 字节帧调用 `BL ·SysWrite(SB)`，或直接复用與 SysWrite 相同的 SVC 写循环。
// ============================================================================
TEXT ·TermEnter(SB), NOSPLIT, $0-4
	// TODO: 实现 TermEnter（参照 cmd/refsnake/main.go 中的 termEnter）
	RET

TEXT ·TermRestore(SB), NOSPLIT, $0-4
	// TODO: 实现 TermRestore（参照 cmd/refsnake/main.go 中的 termRestore）
	RET
