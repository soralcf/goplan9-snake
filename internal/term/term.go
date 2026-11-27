// Package term 封装 Darwin/arm64 终端系统调用、窗口尺寸查询与 ANSI 屏幕切换（M2）。
//
// # 1. Darwin/arm64 裸系统调用速查（SVC $0x80）
//
// 本包的底层 I/O 在 term_darwin_arm64.s 中直接通过 SVC 指令陷入 Darwin 内核：
//
//	寄存器 / 标志       作用
//	-----------------  ----------------------------------------------------------
//	R16                系统调用号（如 const_SYS_WRITE = 4，裸编号，无 0x2000000 偏移）
//	R0–R5              系统调用第 1～6 个入参（例如 write: R0=fd, R1=buf, R2=count）
//	SVC $0x80          触发系统调用陷入内核
//	Carry=0 (BCC/BLO)  调用成功：R0 存放返回值（如本次实际写入的字节数）
//	Carry=1 (BCS/BHS)  调用失败：R0 存放正数 errno（如 EBADF=9、EAGAIN=35）
//
// # 2. 跨 SVC 的寄存器规划
//
//   - R0（及少数调用的 R1）每次执行 SVC $0x80 后都会被内核改写为返回值或 errno。
//   - 循环中需要跨多次 SVC 保持不变的变量（如 fd、当前 buf 指针、剩余字节数、原始长度 n），
//     建议放在 R19–R25：Darwin 内核在 SVC 返回时会原样保留它们，无需每次压栈。
//   - 永远不要触碰保留寄存器：R18（macOS 平台保留）、R27（汇编器临时寄存器）、
//     R28（Go 当前协程 g）、R29（栈帧指针 FP）、R30（链接寄存器 LR）。
//
// # 3. 关联文件与参考文档
//
//   - 本包汇编实现：term_darwin_arm64.s
//   - 本包单元测试：term_test.go
//   - 全局常量真源：[consts]（internal/consts/consts.go）
//   - 契约与栈布局：docs/2.2-CONTRACTS.md（§4.2–§4.3、§5）
//   - 设计与探针结论：docs/3.1-DESIGN.md（§1、§9、§10）
//   - 标准库汇编参考：$GOROOT/src/syscall/asm_darwin_arm64.s
package term

import "goplan9snake/internal/consts"

// 转发 [consts] 中的底层常量，供编译器生成本包的 go_asm.h（汇编中以 const_SYS_WRITE 等名称访问）。
// Go 编译器仅为“当前包顶层 const”生成 go_asm.h 宏，不会自动展开被 import 包的常量。
const (
	SYS_EXIT   = consts.SYS_EXIT
	SYS_WRITE  = consts.SYS_WRITE
	SYS_IOCTL  = consts.SYS_IOCTL
	EINTR      = consts.EINTR
	EIO        = consts.EIO
	EBADF      = consts.EBADF
	ENOTTY     = consts.ENOTTY
	EPIPE      = consts.EPIPE
	EAGAIN     = consts.EAGAIN
	TIOCGWINSZ = consts.TIOCGWINSZ
)

// FallbackRows 与 FallbackCols 是 termSize 在非 tty 或查询失败时的默认终端行列数（80×24）。
const (
	FallbackRows = 24
	FallbackCols = 80
)

// sysWrite 将 buf 指向的连续 n 个字节写入文件描述符 fd，内部循环处理短写与 EINTR。
//
// ABI0 栈帧布局（TEXT ·sysWrite(SB), NOSPLIT, $0-32）：
//
//	偏移         参数 / 返回值   类型    宽度与对齐说明
//	----------  -------------  -----  ------------------------------------
//	fd+0(FP)    fd             int32  4 字节（偏移 4..7 为指针前的对齐填充）
//	buf+8(FP)   buf            *byte  8 字节
//	n+16(FP)    n              int32  4 字节（偏移 20..23 为返回值区前的对齐填充）
//	ret+24(FP)  返回值          int64  8 字节
//
// 行为契约（docs/2.2-CONTRACTS.md §4.2）：
//
//  1. 入口防御（n <= 0）：直接返回 0，不执行 SVC，也不解引用 buf（buf=nil 且 n<=0 合法）。
//  2. 正常与短写：若单次 write 写入字节数 k < 剩余字节数 rem，则推进指针（buf += k）、
//     扣减剩余（rem -= k）继续循环，直到全部写完后返回原始请求总字节数 n。
//  3. 信号中断（Carry=1 且 R0 == EINTR）：不修改 buf 与 rem，直接跳回循环重试。
//  4. 其他错误（Carry=1 且 R0 != EINTR）：取负返回 -errno（如 EBADF 返回 -9）。
//  5. 零字节保护（Carry=0 但 R0 == 0）：仍有剩余字节却写出 0 字节时，返回 -EIO (-5) 防止死循环。
//
// 汇编实现见 term_darwin_arm64.s；测试见 term_test.go。
func sysWrite(fd int32, buf *byte, n int32) int64
