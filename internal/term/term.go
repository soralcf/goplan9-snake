// Package term 封装 Darwin/arm64 终端系统调用、窗口尺寸查询与 ANSI 屏幕切换。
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
// # 2. 跨调用寄存器规划
//
//   - R0（及少数调用的 R1）每次执行 SVC $0x80 后都会被内核改写为返回值或 errno。
//   - 循环中需要跨多次 SVC 或 BL libc_usleep(SB) 保持不变的变量（如 fd、buf 指针、剩余长度），
//     应放在 R19–R25（ARM64 C ABI 的 callee-saved 寄存器，内核与 libc 返回时均会原样保留）。
//   - 严禁修改保留寄存器：R18（macOS 平台保留）、R27（汇编器临时寄存器）、
//     R28（Go 当前协程 g）、R29（栈帧指针 FP）、R30（链接寄存器 LR）。
//
// # 3. 关联文件
//
//   - 本包汇编实现：term_darwin_arm64.s
//   - 本包单元测试：term_test.go
//   - 全局常量真源：[consts]（internal/consts/consts.go）
//   - Go 参照实现：cmd/refsnake/main.go
//   - 标准库汇编参考：$GOROOT/src/syscall/asm_darwin_arm64.s、$GOROOT/src/runtime/sys_darwin_arm64.s
package term

import "goplan9snake/internal/consts"

// 动态导入 macOS libSystem.B.dylib 的 usleep，供汇编中 `BL libc_usleep(SB)` 调用。
//
//go:cgo_import_dynamic libc_usleep usleep "/usr/lib/libSystem.B.dylib"

// 转发 [consts] 中的底层常量，供编译器生成本包的 go_asm.h（汇编中以 const_SYS_WRITE 等名称访问）。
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

// 终端尺寸回退值与睡眠分片常量（同样会导出到本包 go_asm.h）。
const (
	FallbackRows = 24   // TermSize 查询失败或行数为 0 时的默认行数
	FallbackCols = 80   // TermSize 查询失败或列数为 0 时的默认列数
	SleepChunkUS = 5000 // SleepUS 单次调用 libc_usleep 的最大分片微秒数（5ms）
)

// SysWrite 将 buf 指向的连续 n 个字节写入文件描述符 fd，内部循环处理短写与 EINTR。
//
// ABI0 栈布局（TEXT ·SysWrite(SB), NOSPLIT, $0-32）：
//   - fd+0(FP)   : int32 (4B，偏移 4..7 为指针前的对齐填充)
//   - buf+8(FP)  : *byte (8B)
//   - n+16(FP)   : int32 (4B，偏移 20..23 为返回值区前的对齐填充)
//   - ret+24(FP) : int64 (8B)
//
// 行为约定：
//  1. n <= 0：立即返回 0，不执行 SVC，也不解引用 buf（buf=nil 且 n<=0 合法）。
//  2. 正常与短写：若单次 write 返回写入字节数 0 < k < rem，则 buf += k、rem -= k 继续循环，
//     全部写完后返回原始请求长度 int64(n)。
//  3. 信号中断（Carry=1 且 R0 == EINTR）：不修改 buf 与 rem，直接重试。
//  4. 其他错误（Carry=1 且 R0 != EINTR）：返回负 errno（如 EBADF 返回 -9）。
//  5. 零字节保护（Carry=0 但 R0 == 0）：返回 -EIO (-5) 防止死循环。
func SysWrite(fd int32, buf *byte, n int32) int64

// SysExit 调用 Darwin exit(1) 系统调用立即终止当前进程（不返回，不触发 Go defer）。
//
// ABI0 栈布局（TEXT ·SysExit(SB), NOSPLIT, $0-4）：
//   - code+0(FP) : int32 (4B)
//
// 行为约定：
//   - R0 = code（MOVW code+0(FP), R0），R16 = const_SYS_EXIT (1)，执行 SVC $0x80。
//   - 调用前必须由调用方先执行 TermRestore(1) 恢复终端状态。
func SysExit(code int32)

// SleepUS 按 5000 微秒（5ms）分片循环调用 `BL libc_usleep(SB)`，休眠约 usec 微秒。
//
// ABI0 栈布局（TEXT ·SleepUS(SB), NOSPLIT, $0-4）：
//   - usec+0(FP) : int32 (4B)
//
// 行为约定：
//  1. usec <= 0：立即返回。
//  2. usec > 0：将剩余微秒数保存在 callee-saved 寄存器（如 R19）中；每轮取
//     chunk = min(rem, const_SleepChunkUS) 放入 R0，调用 `BL libc_usleep(SB)`，
//     忽略其返回值，rem -= chunk 直至 rem <= 0。
//  3. 注意：`BL` 会覆盖 LR (R30)，因此有 `BL` 的非叶子函数不能写 `$0-4` 裸 RET，
//     或者使用 `$16-4` 栈帧（Go 汇编器会自动在序言/尾声保存与恢复 LR）。
func SleepUS(usec int32)

// SysIoctl 对文件描述符 fd 执行 Darwin ioctl(54) 系统调用。
//
// ABI0 栈布局（TEXT ·SysIoctl(SB), NOSPLIT, $0-28）：
//   - fd+0(FP)   : int32  (4B，偏移 4..7 为 uint64 前的对齐填充)
//   - req+8(FP)  : uint64 (8B)
//   - arg+16(FP) : *byte  (8B)
//   - ret+24(FP) : int32  (4B)
//
// 行为约定：
//   - R0 = fd, R1 = req, R2 = arg, R16 = const_SYS_IOCTL (54)，执行 SVC $0x80。
//   - Carry=0（成功）：返回 0。
//   - Carry=1（失败）：直接返回 R0 中的正数 errno（如 ENOTTY=25、EBADF=9）。
func SysIoctl(fd int32, req uint64, arg *byte) int32

// TermSize 对标准输出 (fd=1) 调用 ioctl(TIOCGWINSZ) 获取终端尺寸，打包返回 (rows<<32) | cols。
//
// ABI0 栈布局（TEXT ·TermSize(SB), NOSPLIT, $0-8）：
//   - ret+0(FP) : int64 (8B)
//
// 行为约定：
//  1. 以 fd=1、req=const_TIOCGWINSZ (0x40087468)、arg=&·winsize(SB)（8 字节 NOPTR BSS）调用 ioctl。
//  2. winsize 结构含 4 个 uint16：偏移 0 为 ws_row（2B），偏移 2 为 ws_col（2B）。
//     用无符号半字加载 `MOVHU` 读出 rows 与 cols。
//  3. 若 ioctl 失败（Carry=1）或 rows == 0 或 cols == 0，则回退为
//     rows = const_FallbackRows (24)，cols = const_FallbackCols (80)。
//  4. 返回 (int64(rows) << 32) | int64(cols)。
func TermSize() int64

// TermEnter 向 fd 写入进入备用屏幕、隐藏光标、归位并清屏的 ANSI 序列：
// "\x1b[?1049h\x1b[?25l\x1b[H\x1b[2J"（共 18 字节）。
//
// ABI0 栈布局（TEXT ·TermEnter(SB), NOSPLIT, $0-4）：
//   - fd+0(FP) : int32 (4B)
func TermEnter(fd int32)

// TermRestore 向 fd 写入显示光标并退出备用屏幕的 ANSI 序列：
// "\x1b[?25h\x1b[?1049l"（共 14 字节）。
//
// ABI0 栈布局（TEXT ·TermRestore(SB), NOSPLIT, $0-4）：
//   - fd+0(FP) : int32 (4B)
func TermRestore(fd int32)
