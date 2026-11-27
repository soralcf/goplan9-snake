// Package term 封装本项目用到的 Darwin/arm64 系统调用、终端尺寸和终端序列。
//
// # Darwin arm64 系统调用约定
//
// 手写汇编直接执行 SVC，约定如下：
//
//	R16   = 系统调用号
//	R0–R5 = 参数，R0 同时是返回值
//	SVC $0x80
//	carry 清空 = 成功，R0 = 返回值
//	carry 置位 = 失败，R0 = errno
//
// 要点：
//
//   - Darwin arm64 的系统调用号是 1/4/54 这样的裸值，没有 amd64 的
//     0x2000000 偏移。核对来源：$GOROOT/src/syscall/zsysnum_darwin_arm64.go、
//     XNU bsd/kern/syscalls.master。
//   - 裸 SVC 不经过 runtime 的 entersyscall/exitsyscall。本项目只做
//     write/ioctl/exit 这类短调用；睡眠走 libc usleep（M2-03），避免裸
//     poll/select 被 Go 的异步抢占反复打断。
//   - 返回时只有 R0（个别调用还有 R1）有定义；需要跨 SVC 保存的循环状态
//     放在 R19–R25。Go ABI 把它们当 scratch，Darwin 内核在返回时恢复。
//   - 封装统一用“成功返回非负值、失败返回 -errno”的单个 int 形式，不拆成
//     (n, err) 多返回值；errno 值见下面常量。
//   - 本项目不读 stdin、也不打开/关闭文件，所以只列 exit/write/ioctl 三个
//     系统调用号，不引入 SYS_READ、SYS_OPEN、SYS_CLOSE。
//
// # 错误与 errno
//
// errno 数值来自 $GOROOT/src/syscall/zerrors_darwin_arm64.go，只列本项目
// 会用到的值。向已关闭的管道写入时，进程通常先收到 SIGPIPE 而终止，EPIPE
// 未必能作为返回值观察到；本项目不屏蔽 SIGPIPE。
package term

import "goplan9snake/internal/consts"

// 为本包 go_asm.h（const_Name）转发业务无关的全局系统调用与 errno 常量；
// 数值真源与平台说明统一维护在 internal/consts。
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

// termSize 失败或读到 0 时的终端业务回退尺寸。
const (
	FallbackRows = 24
	FallbackCols = 80
)

// sysWrite 把 buf 指向的 n 个字节写到 fd，处理短写和 EINTR。
//
// 契约（docs/2.2-CONTRACTS.md §4.2）：
//
//   - n <= 0 返回 0，不解引用 buf；nil + n == 0 合法。
//   - 成功返回 n。
//   - 短写时推进 buf、减少剩余，继续写，直到写完或出错。
//   - EINTR 原地重试，不推进、不减少。
//   - 其他错误返回 -errno（例如 EBADF → -9），不单独报告已写字节数。
//   - 单次写返回 0 且仍有剩余时返回 -EIO，避免死循环。
//   - nil + n > 0 未定义，测试不覆盖。
//
// 实现见 term_darwin_arm64.s。
func sysWrite(fd int32, buf *byte, n int32) int64
