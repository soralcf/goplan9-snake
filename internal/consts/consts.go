// Package consts 集中定义全项目与具体业务无关的底层全局常量（Darwin/arm64 系统调用号、errno、ioctl 请求码等）。
//
// # 为什么需要本包与包内常量转发
//
//   - 真源唯一：所有跨模块通用的底层魔数与平台约定集中在此维护，业务包不再各自硬编码字面量。
//   - 配合 go_asm.h：Go 编译器在构建带 .s 文件的包时，只会把“该包自身顶层 const”导出到
//     该包的 go_asm.h（宏名为 const_Name），不会自动展开被 import 包的常量。
//     因此，需要从汇编访问这些常量的包（如 internal/term）只需在自己的 .go 文件里写
//     const SYS_WRITE = consts.SYS_WRITE 做一层无魔数转发，即可在汇编中使用 const_SYS_WRITE。
//
// # Darwin arm64 系统调用与 errno 来源
//
//   - 系统调用号核对：$GOROOT/src/syscall/zsysnum_darwin_arm64.go、
//     XNU bsd/kern/syscalls.master。Darwin arm64 直接使用裸编号（如 1/4/54），
//     不加 amd64 的 0x2000000 类别偏移。
//   - errno 与 ioctl 核对：$GOROOT/src/syscall/zerrors_darwin_arm64.go。
//   - 本项目不读 stdin、也不打开/关闭文件，只收录实际用到的 exit/write/ioctl 及相关 errno。
package consts

// Darwin arm64 系统调用号（汇编放入 R16 后执行 SVC $0x80）。
const (
	SYS_EXIT  = 1  // exit(code)
	SYS_WRITE = 4  // write(fd, buf, n)
	SYS_IOCTL = 54 // ioctl(fd, req, arg)
)

// Darwin errno（SVC $0x80 返回时若 carry 置位，R0 即为下列正 errno）。
const (
	EINTR  = 4  // 被信号打断；sysWrite 原地重试
	EIO    = 5  // 通用 I/O 错误；sysWrite 用它表示“单次写了 0 字节”
	EBADF  = 9  // fd 无效或不可写
	ENOTTY = 25 // fd 不是 tty；termSize 据此回退
	EPIPE  = 32 // 管道读端已关闭（未屏蔽 SIGPIPE 时进程通常先被信号终止）
	EAGAIN = 35 // 非阻塞 fd 暂时不可写
)

// TIOCGWINSZ 是 ioctl 获取终端尺寸的请求码（不是系统调用号）。
// 参数指向 8 字节 struct winsize（4 个 uint16：ws_row、ws_col、ws_xpixel、ws_ypixel）。
const TIOCGWINSZ = 0x40087468
