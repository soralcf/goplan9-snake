// Package consts 集中管理全项目与具体业务无关的底层全局常量（Darwin/arm64 系统调用号、errno、ioctl 请求码）。
//
// # 1. 职责与汇编桥接（go_asm.h）
//
//   - 唯一真源：所有底层平台魔数只在本包定义字面量，业务包通过 [consts.SYS_WRITE] 等符号引用。
//   - 汇编桥接：Go 编译带 .s 文件的包时，只会把“该包自身顶层 const”写入该包的 go_asm.h（生成 const_Name 宏）。
//     因此，需要在汇编里使用常量的包（如 internal/term/term.go）只需写一行
//     `const SYS_WRITE = consts.SYS_WRITE` 转发，即可在 .s 文件中直接引用 `const_SYS_WRITE`。
//
// # 2. 本机标准库核对来源
//
//   - 系统调用号：$GOROOT/src/syscall/zsysnum_darwin_arm64.go
//   - errno 与 ioctl：$GOROOT/src/syscall/zerrors_darwin_arm64.go
//   - Darwin/arm64 汇编示例：$GOROOT/src/syscall/asm_darwin_arm64.s
package consts

// Darwin/arm64 系统调用号（汇编放入 R16 后执行 SVC $0x80；裸编号，无 amd64 的 0x2000000 偏移）。
const (
	SYS_EXIT  = 1  // exit(code)：终止当前进程
	SYS_WRITE = 4  // write(fd, buf, n)：向文件描述符 fd 写入字节
	SYS_IOCTL = 54 // ioctl(fd, req, arg)：终端设备控制查询
)

// Darwin/arm64 错误码 errno（SVC $0x80 返回且 Carry=1 时，R0 存放下列正整数）。
const (
	EINTR  = 4  // 系统调用被信号打断；SysWrite 应原地重试
	EIO    = 5  // 底层 I/O 错误；SysWrite 用于标记“单次写入返回 0 字节”的异常
	EBADF  = 9  // fd 无效、已关闭或无写权限
	ENOTTY = 25 // fd 不是终端设备（tty）；TermSize 据此回退到默认尺寸
	EPIPE  = 32 // 管道读端已关闭（未忽略 SIGPIPE 时进程通常先被信号终止）
	EAGAIN = 35 // 非阻塞 fd 缓冲区已满，暂时不可写
)

// TIOCGWINSZ 是 ioctl 获取终端窗口尺寸的请求码（作为 ioctl 的第 2 个参数 req，不是系统调用号）。
// 第 3 个参数 arg 指向 8 字节 struct winsize（依次为 4 个 uint16：ws_row、ws_col、ws_xpixel、ws_ypixel）。
const TIOCGWINSZ = 0x40087468
