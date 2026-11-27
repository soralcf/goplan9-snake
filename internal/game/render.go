package game

import _ "goplan9snake/internal/term"

// ============================================================================
// 阶段 5：棋盘几何、十进制格式化、整帧渲染与主循环（对应 render_arm64.s）
// ============================================================================

// computeBoardSize 根据终端尺寸 rows×cols 与上限 maxW×maxH 计算棋盘逻辑宽高 W×H：
//  1. 若 maxW <= 0 或 maxW > MaxW (256)，令 maxW = MaxW；
//     若 maxH <= 0 或 maxH > MaxH (128)，令 maxH = MaxH。
//  2. h = min((rows - 4) &^ 1, maxH)（预留 1 行 HUD + 2 行边框 + 1 行防滚屏，且清除最低位取偶数）。
//  3. w = min((cols - 3) / 2, maxW)（左右边框各 1 列 + 左边框内侧留白 1 列 + 每格 2 列）。
//
// ABI0 栈布局（TEXT ·computeBoardSize(SB), NOSPLIT, $0-24）：
//   - rows+0(FP)  : int32 (4B)
//   - cols+4(FP)  : int32 (4B)
//   - maxW+8(FP)  : int32 (4B)
//   - maxH+12(FP) : int32 (4B)
//   - w+16(FP)    : int32 (4B)
//   - h+20(FP)    : int32 (4B)
func computeBoardSize(rows, cols, maxW, maxH int32) (w, h int32)

// appendUint 将无符号整数 v 转为十进制 ASCII 追加写入 ·frame[pos..]，返回更新后的偏移 pos。
//
// ABI0 栈布局（TEXT ·appendUint(SB), NOSPLIT, $0-20）：
//   - pos+0(FP)  : int32  (4B，偏移 4..7 为 uint64 前的对齐填充)
//   - v+8(FP)    : uint64 (8B)
//   - ret+16(FP) : int32  (4B)
func appendUint(pos int32, v uint64) int32

// buildFrame 在 ·frame 缓冲区内拼装完整一帧并更新 ·frameLen：
//
//	\x1b[HSNAKE <W>x<H>  LEN <length>/<N>  FOOD <foodEaten>  TICK <ticks>\x1b[K\r\n
//	+-----------------------------+\r\n
//	| ■ ■ ■ ■ ■       ◆           |\r\n
//	...
//	+-----------------------------+\r\n
//
// 格子小端字面量（参见 state.go 中的常量）：
//   - 蛇  （"■ "，4B）：const_GlyphSnakeLE (0x20A096E2)，一条 32 位 `MOVW` 写入，pos += 4；
//   - 食物（"◆ "，4B）：const_GlyphFoodLE  (0x208697E2)，一条 32 位 `MOVW` 写入，pos += 4；
//   - 空地（"  "，2B）：const_GlyphEmptyLE (0x2020)，    一条 16 位 `MOVH` 写入，pos += 2。
//
// ABI0 栈布局（TEXT ·buildFrame(SB), NOSPLIT, $0-0）
func buildFrame()

// getFrameLen 与 getFrameByte 供测试读取 ·frame[0..·frameLen) 内容做精确字节比对。
func getFrameLen() int32          // 返回 ·frameLen ($0-4)
func getFrameByte(idx int32) byte // 返回 ·frame[idx] ($0-9: idx+0, ret+8)

// render 调用 buildFrame() 构建当前帧，再调用一次 term.SysWrite(1, &·frame[0], ·frameLen)。
//
// ABI0 栈布局（TEXT ·render(SB), NOSPLIT, $0-0）
func render()

// Run 是程序唯一主入口（由 main.go 调用）：
//  1. 调用 term.TermSize() 获取终端行列，计算棋盘尺寸 (w, h) = computeBoardSize(rows, cols, 14, 14)；
//     若 w < MinW (4) 或 h < MinH (4)，向 stderr (fd=2) 写入错误提示并以 term.SysExit(1) 退出。
//  2. 调用 initGame(w, h, DefaultSeed)，term.TermEnter(1)，render()。
//  3. 循环调用 tick() 直至 status == StatusWin 或 StatusDead，按分段 Turbo 策略渲染并调用 term.SleepUS。
//  4. 满盘后渲染最终帧，调用 term.SleepUS(WinHoldUS) 停留 600ms，调用 term.TermRestore(1)，
//     输出一行通关摘要后调用 term.SysExit(0)。
//
// ABI0 栈布局（TEXT ·Run(SB), NOSPLIT, $0-0）
func Run()
