// Command refsnake 是自动寻路贪吃蛇的纯 Go 定档参照实现（Golden Reference）。
//
// # 代码组织与汇编映射原则
//
// 本文件不引用外部设计文档，所有数据布局、算法不变量与实现细节均内聚在代码注释中。
// 为了让每一处逻辑都能 1:1 平滑改写为 Go Plan 9 汇编（darwin/arm64），代码遵循以下约束：
//
//  1. 零动态分配状态：不使用 map、slice 动态扩容或方法接收者，所有游戏状态存放在包级定长数组
//     与标量中，直接对应汇编的 NOPTR BSS 全局符号（GLOBL ·name(SB), NOPTR, $size）。
//  2. 一维线性网格：二维坐标 (x, y) 统一映射为一维下标 idx = y*W + x（0 <= idx < W*H）。
//  3. 环形队列存蛇身：body[0..N-1] 按槽位存放蛇身格子索引，tailSlot 指向蛇尾，headSlot 指向蛇头；
//     普通移动只做“清旧尾 + 写新头”的 O(1) 槽位推进，不搬移数组元素。
//  4. 整帧单次写入：每帧在 frame 缓冲区内拼完所有字节，只调用一次 sysWrite(1, &frame[0], frameLen)。
package main

import (
	"flag"
	"os"
	"syscall"
	"time"
	"unsafe"

	"goplan9snake/internal/consts"
)

// ============================================================================
// 1. 全局常量与 BSS 内存布局
// ============================================================================

const (
	// 静态网格容量上限：所有 BSS 数组按 MaxCells 分配，运行时仅使用前 N = W*H 项。
	MaxW         = 256
	MaxH         = 128
	MaxCells     = MaxW * MaxH // 32768 格
	FrameBufSize = 1 << 20     // 1 MiB 整帧输出缓冲区

	// 默认演示最大棋盘尺寸（14x14 正方形网格，视觉通关约 10~15 秒；可用 -w / -h 调整）。
	DefaultDemoMaxW = 14
	DefaultDemoMaxH = 14

	// 最小合法棋盘尺寸（W >= 4, H >= 4 且 H 为偶数，确保可构造闭合 Hamiltonian 环）。
	MinW = 4
	MinH = 4

	// 非 tty 或 ioctl 查询失败时的回退终端行列数（80 列 × 24 行）。
	FallbackRows = 24
	FallbackCols = 80
)

// 移动方向编码（固定顺序：上 0、右 1、下 2、左 3；BFS 遍历邻居也必须保持此顺序以保证确定性）。
const (
	DirUp    int32 = 0 // 上：y - 1（一维索引 -W）
	DirRight int32 = 1 // 右：x + 1（一维索引 +1）
	DirDown  int32 = 2 // 下：y + 1（一维索引 +W）
	DirLeft  int32 = 3 // 左：x - 1（一维索引 -1）
)

// 单步 tick 返回状态码。
const (
	StatusMoved int32 = 0 // 普通移动：未吃食物，旧尾腾出、新头写入，长度不变
	StatusAte   int32 = 1 // 吃到食物：尾巴不动、新头写入，长度 +1，并刷出新食物
	StatusWin   int32 = 2 // 满盘通关：吃到最后一颗食物后 length == N，停止生成食物与后续移动
	StatusDead  int32 = 3 // 游戏结束：越界撞墙或撞到自身占用格
)

// DefaultSeed 是 Xorshift64 的默认非零种子（传入 0 种子时回退到此值，避免陷入 0 吸收态）。
const DefaultSeed uint64 = 0x9E3779B97F4A7C15

// 包级定长数组 —— 对应汇编中的 `GLOBL ·name(SB), NOPTR, $bytes`。
var (
	occ       [MaxCells]uint8    // 占用位图（32768 B）：1 表示该格被蛇身占用，0 表示空地
	body      [MaxCells]int32    // 蛇身环形队列（131072 B）：从 tailSlot 到 headSlot 依次存放蛇身各格索引
	cycleNext [MaxCells]int32    // Hamiltonian 环后继表（131072 B）：cycleNext[c] 为格子 c 在环上的下一格
	cyclePos  [MaxCells]int32    // Hamiltonian 环序号表（131072 B）：cyclePos[c] 为格子 c 在环上的序号 (0..N-1)
	bfsQueue  [MaxCells]int32    // BFS 队列（131072 B）：按层存放待扩展的格子索引
	bfsFirst  [MaxCells]int32    // BFS 首步表（131072 B）：bfsFirst[c] 存从蛇头出发到达 c 的第一步邻居格索引
	bfsStamp  [MaxCells]int32    // BFS 访问代（131072 B）：bfsStamp[c] == visitedStamp 表示当前轮已入队
	frame     [FrameBufSize]byte // 帧字节缓冲区（1048576 B）：存放光标归位、HUD、边框与棋盘 UTF-8/ASCII 字节
)

// 包级状态标量 —— 汇编中统一使用 8 字节槽位（MOVD）或 4 字节槽位（MOVW）读写。
var (
	gameW        int32     // 当前棋盘宽度 W（列数）
	gameH        int32     // 当前棋盘高度 H（行数，必为偶数）
	gameN        int32     // 当前棋盘总格数 N = W * H
	headSlot     int32     // 蛇头在 body 环缓冲中的槽位下标 (0..N-1)
	tailSlot     int32     // 蛇尾在 body 环缓冲中的槽位下标 (0..N-1)
	length       int32     // 当前蛇身长度 (1..N)
	food         int32     // 当前食物所在格索引（满盘通关无食物时为 -1）
	rngState     uint64    // Xorshift64 伪随机数当前状态（恒非零）
	status       int32     // 当前游戏状态码（StatusMoved / StatusAte / StatusWin / StatusDead）
	ticks        int64     // 当前局累计推进的 tick 数
	foodEaten    int64     // 当前局累计吃到的食物数
	visitedStamp int32     // BFS 当前代数（每次 BFS 递增 1，免去每轮清零 bfsStamp 数组）
	termRows     int32     // 终端窗口行数
	termCols     int32     // 终端窗口列数
	frameLen     int32     // 当前帧写入 frame 的总字节数
	winsizeBuf   [4]uint16 // ioctl(TIOCGWINSZ) 写入的 8 字节 winsize 结构 (row, col, xpixel, ypixel)
)

// ============================================================================
// 2. 网格索引、环形槽位与伪随机数
// ============================================================================

// cellIndex 将二维坐标 (x, y) 转换为一维索引：y*w + x。
func cellIndex(x, y, w int32) int32 {
	return y*w + x
}

// advanceSlot 将环缓冲槽位 slot 前进一格：(slot + 1) % gameN。
// 因为 slot 在 [0, gameN-1] 内，用加一后比较替代取模指令。
func advanceSlot(slot int32) int32 {
	slot++
	if slot >= gameN {
		slot = 0
	}
	return slot
}

// xorshift64 执行一步 64 位 Xorshift 伪随机数步进：x ^= x<<13; x ^= x>>7; x ^= x<<17。
func xorshift64(state uint64) uint64 {
	state ^= state << 13
	state ^= state >> 7
	state ^= state << 17
	return state
}

// ============================================================================
// 3. 系统调用与终端控制
// ============================================================================

// sysWrite 将 buf 指向的连续 n 个字节写入 fd，内部循环处理短写与 EINTR：
//   - n <= 0：立即返回 0，不触发系统调用也不解引用 buf；
//   - 短写（0 < written < rem）：推进指针并扣减剩余字节数，继续循环直至写完后返回 n；
//   - EINTR：不推进指针、不扣减剩余，原地重试；
//   - 其他错误：返回负 errno（如 -EBADF = -9）；
//   - 单次写返回 0 字节：返回 -EIO (-5) 避免死循环。
func sysWrite(fd int32, buf *byte, n int32) int64 {
	if n <= 0 {
		return 0
	}
	total := int64(n)
	rem := uintptr(n)
	ptr := uintptr(unsafe.Pointer(buf))

	for rem > 0 {
		written, _, errno := syscall.Syscall(consts.SYS_WRITE, uintptr(fd), ptr, rem)
		if errno != 0 {
			if errno == syscall.EINTR {
				continue
			}
			return -int64(errno)
		}
		if written == 0 {
			return -int64(consts.EIO)
		}
		ptr += written
		rem -= written
	}
	return total
}

// sysExit 立即以退出码 code 终止进程。调用前必须先执行 termRestore 恢复终端。
func sysExit(code int32) {
	os.Exit(int(code))
}

// sleepUS 按 5000 微秒（5ms）分片睡眠，总时长约等于 usec 微秒。
// 在汇编中通过 `BL libc_usleep(SB)` 分片调用，规避 Go 运行时异步抢占信号导致的提前唤醒。
func sleepUS(usec int32) {
	if usec <= 0 {
		return
	}
	for rem := usec; rem > 0; {
		chunk := min(rem, 5000)
		time.Sleep(time.Duration(chunk) * time.Microsecond)
		rem -= chunk
	}
}

// sysIoctl 调用 ioctl(fd, req, arg)，成功返回 0，失败返回正 errno。
func sysIoctl(fd int32, req uint64, arg *byte) int32 {
	_, _, errno := syscall.Syscall(
		consts.SYS_IOCTL,
		uintptr(fd),
		uintptr(req),
		uintptr(unsafe.Pointer(arg)),
	)
	return int32(errno)
}

// termSize 通过 ioctl(1, TIOCGWINSZ, &winsizeBuf) 查询终端尺寸，打包返回 (rows<<32) | cols。
// 当 stdout 不是终端（如管道/测试环境）或任一维为 0 时，回退为 (24<<32) | 80。
func termSize() int64 {
	rc := sysIoctl(1, consts.TIOCGWINSZ, (*byte)(unsafe.Pointer(&winsizeBuf[0])))
	rows := int64(winsizeBuf[0])
	cols := int64(winsizeBuf[1])
	if rc != 0 || rows <= 0 || cols <= 0 {
		rows = FallbackRows
		cols = FallbackCols
	}
	return (rows << 32) | cols
}

var (
	// 进入序列：启用备用屏幕 (\x1b[?1049h) → 隐藏光标 (\x1b[?25l) → 光标归位 (\x1b[H) → 清屏 (\x1b[2J)。
	ansiEnter = []byte("\x1b[?1049h\x1b[?25l\x1b[H\x1b[2J")
	// 恢复序列：显示光标 (\x1b[?25h) → 离开备用屏幕 (\x1b[?1049l)。
	ansiRestore = []byte("\x1b[?25h\x1b[?1049l")
)

func termEnter(fd int32)   { sysWrite(fd, &ansiEnter[0], int32(len(ansiEnter))) }
func termRestore(fd int32) { sysWrite(fd, &ansiRestore[0], int32(len(ansiRestore))) }

// ============================================================================
// 4. 游戏状态读取、食物生成与单步移动状态机
// ============================================================================

func getLength() int32          { return length }
func getHead() int32            { return body[headSlot] }
func getTail() int32            { return body[tailSlot] }
func getFood() int32            { return food }
func getStatus() int32          { return status }
func getTicks() int64           { return ticks }
func getCell(idx int32) uint8   { return occ[idx] }
func getBodySlot(s int32) int32 { return body[s] }
func getCyclePos(c int32) int32 { return cyclePos[c] }
func forceFood(cell int32)      { food = cell }

// spawnFood 推进一次 rngState，从 start = rngState % N 起循环线性扫描 N 格，
// 将遇到的第一个空位（occ[idx] == 0）设为新食物并返回；满盘无空位时设为 -1 并返回 -1。
// 相比拒绝采样，线性扫描在接近满盘时仍保证 O(N) 确定性终止。
func spawnFood() int32 {
	if length >= gameN {
		food = -1
		return -1
	}
	rngState = xorshift64(rngState)
	idx := int32(rngState % uint64(gameN))
	for range gameN {
		if occ[idx] == 0 {
			food = idx
			return idx
		}
		idx = advanceSlot(idx)
	}
	food = -1
	return -1
}

// initGame 初始化或重置整局游戏：
//  1. 宽高夹到 [2, MaxW] 与 [2, MaxH]，高度 H 清除最低位强制取偶数；
//  2. 清零 occ[0..N) 与 bfsStamp[0..N)，重置 visitedStamp；
//  3. 初始蛇长 1，头尾均位于左上角格子 0 (0,0)，设置 occ[0] = 1；
//  4. 零种子替换为 DefaultSeed，预计算 Hamiltonian 环并生成第一颗食物。
func initGame(w, h int32, seed uint64) {
	w = min(max(w, 2), MaxW)
	h = min(max(h, 2), MaxH) &^ 1 // 强制偶数高度

	gameW = w
	gameH = h
	gameN = w * h

	for i := int32(0); i < gameN; i++ {
		occ[i] = 0
		bfsStamp[i] = 0
	}
	visitedStamp = 0

	headSlot = 0
	tailSlot = 0
	length = 1
	body[0] = 0
	occ[0] = 1

	status = StatusMoved
	ticks = 0
	foodEaten = 0

	if seed == 0 {
		rngState = DefaultSeed
	} else {
		rngState = seed
	}

	buildCycle()
	spawnFood()
}

// stepCell 计算从格子 cell 沿方向 dir 走一步的目标格索引；越界或非法方向返回 -1。
//
// 边界陷阱：左右移动（±1）必须先通过 x = cell % W 检查列边界，
// 绝不能只判断一维索引是否落在 [0, N) 内，否则行首左移会跨行跳到上一行行尾。
func stepCell(cell, dir int32) int32 {
	x := cell % gameW
	y := cell / gameW
	switch dir {
	case DirUp:
		if y == 0 {
			return -1
		}
		return cell - gameW
	case DirRight:
		if x+1 >= gameW {
			return -1
		}
		return cell + 1
	case DirDown:
		if y+1 >= gameH {
			return -1
		}
		return cell + gameW
	case DirLeft:
		if x == 0 {
			return -1
		}
		return cell - 1
	default:
		return -1
	}
}

// dirBetween 返回从格 from 到相邻格 to 的方向编码（0..3）；不相邻时返回 -1。
func dirBetween(from, to int32) int32 {
	switch to - from {
	case -gameW:
		return DirUp
	case 1:
		return DirRight
	case gameW:
		return DirDown
	case -1:
		return DirLeft
	default:
		return -1
	}
}

// tickWithDir 按指定方向 dir 推进一拍游戏状态机：
//
//  1. 已处于终态（StatusWin / StatusDead）时直接返回当前状态；
//  2. 越界（next < 0）或撞身体（occ[next] != 0 且不是本次普通移动即将腾出的旧尾格）返回 StatusDead；
//  3. 吃食物（next == food）：尾巴不动，新头入队，length+1；若 length == N 则置 food = -1 并返回 StatusWin，
//     否则调用 spawnFood 生成新食物并返回 StatusAte；
//  4. 普通移动（next != food）：必须【先清旧尾，再写新头】（若顺序颠倒，当蛇头追着旧尾格走入 next == tail 时，
//     后执行的清尾会把刚写好的新头误清为 0）。
func tickWithDir(dir int32) int32 {
	if status == StatusWin || status == StatusDead {
		return status
	}

	head := body[headSlot]
	tail := body[tailSlot]
	next := stepCell(head, dir)
	if next < 0 {
		status = StatusDead
		return StatusDead
	}

	willEat := (next == food)
	if occ[next] != 0 && (willEat || next != tail) {
		status = StatusDead
		return StatusDead
	}

	ticks++

	if willEat {
		occ[next] = 1
		headSlot = advanceSlot(headSlot)
		body[headSlot] = next
		length++
		foodEaten++

		if length == gameN {
			food = -1
			status = StatusWin
			return StatusWin
		}
		spawnFood()
		status = StatusAte
		return StatusAte
	}

	// 普通移动：先清旧尾，再写新头
	occ[tail] = 0
	tailSlot = advanceSlot(tailSlot)

	occ[next] = 1
	headSlot = advanceSlot(headSlot)
	body[headSlot] = next

	status = StatusMoved
	return StatusMoved
}

// ============================================================================
// 5. Hamiltonian 环构造
// ============================================================================

// buildCycle 在 W×H（W >= 2, H >= 2 且 H 为偶数）网格上构造闭合 Hamiltonian 环，
// 同时填充 cycleNext[cell]（环上下一格）和 cyclePos[cell]（环上访问序号 0..N-1）。
//
// 环路拓扑（以 4×4 为例，数字为 cyclePos 序号）：
//
//	0  15  14  13
//	1   8   9  12
//	2   7  10  11
//	3   4   5   6
//
// 1. 第 0 列从顶到底：(0,0) -> (0,1) -> ... -> (0,H-1)；
// 2. 右侧第 1..W-1 列从底行 y=H-1 到顶行 y=0 逐行蛇形折返：
//   - 距底行偶数行（rowFromBottom = 0, 2, ...）向右走：x = 1 -> W-1；
//   - 距底行奇数行（rowFromBottom = 1, 3, ...）向左走：x = W-1 -> 1；
//
// 3. 因为 H 是偶数，顶行 y=0 必为向左走，终点落在 (1,0)，最后将 (1,0) 连回起点 (0,0)。
func buildCycle() {
	var pos int32
	var prev int32 = -1

	visit := func(cell int32) {
		cyclePos[cell] = pos
		if prev >= 0 {
			cycleNext[prev] = cell
		}
		prev = cell
		pos++
	}

	for y := int32(0); y < gameH; y++ {
		visit(cellIndex(0, y, gameW))
	}

	for rowFromBottom := int32(0); rowFromBottom < gameH; rowFromBottom++ {
		y := gameH - 1 - rowFromBottom
		if rowFromBottom%2 == 0 {
			for x := int32(1); x < gameW; x++ {
				visit(cellIndex(x, y, gameW))
			}
		} else {
			for x := gameW - 1; x >= 1; x-- {
				visit(cellIndex(x, y, gameW))
			}
		}
	}

	cycleNext[prev] = 0
}

// chooseNextByCycle 返回蛇头沿 Hamiltonian 环的下一格索引。
func chooseNextByCycle() int32 {
	return cycleNext[body[headSlot]]
}

// ============================================================================
// 6. 安全窗口判定与 BFS 最短路寻路
// ============================================================================

// forwardDist 计算环序号 a 到 b 的前向环距离：(b - a + N) mod N。
// 由于 a, b 均在 [0, N) 内，b - a 的范围为 (-N, N)，负数时加 N 即可，无需除法取模指令。
func forwardDist(a, b int32) int32 {
	d := b - a
	if d < 0 {
		d += gameN
	}
	return d
}

// bfsSafeWindow 在安全窗口内从蛇头搜索到食物的最短路，返回第一步邻居格索引；无路时返回 -1。
//
// 核心安全不变量：
//   - 整条蛇的身体在环上始终位于前向闭区间 [tp, hp] 内（tp = cyclePos[tail], hp = cyclePos[head]），
//     且从蛇尾到蛇头的环序号沿环单调递增。
//   - 头前方到尾之前的开区间满足 1 <= forwardDist(hp, c) < distToTail。
//   - 当食物位于该安全窗口内（1 <= foodDist < distToTail）时，BFS 仅允许扩展满足
//     occ[nb] == 0 且 1 <= forwardDist(hp, cyclePos[nb]) <= foodDist 的格子：
//     1) <= foodDist (< distToTail) 保证走出第一步后新蛇头绝不会超越蛇尾，破坏环序不变量；
//     2) <= foodDist 同时保证捷径第一步不会在环序上“跨过食物”，避免把食物甩到身后造成死循环。
func bfsSafeWindow(hp, foodDist int32) int32 {
	head := body[headSlot]

	visitedStamp++
	stamp := visitedStamp

	qHead := int32(0)
	qTail := int32(0)

	bfsQueue[qTail] = head
	qTail++
	bfsStamp[head] = stamp
	bfsFirst[head] = -1

	for qHead < qTail {
		cur := bfsQueue[qHead]
		qHead++

		for dir := int32(0); dir < 4; dir++ {
			nb := stepCell(cur, dir)
			if nb < 0 || occ[nb] != 0 || bfsStamp[nb] == stamp {
				continue
			}

			d := forwardDist(hp, cyclePos[nb])
			if d < 1 || d > foodDist {
				continue
			}

			first := bfsFirst[cur]
			if cur == head {
				first = nb
			}
			bfsStamp[nb] = stamp
			bfsFirst[nb] = first

			if nb == food {
				return first
			}

			bfsQueue[qTail] = nb
			qTail++
		}
	}

	return -1
}

// chooseNext 决定下一步目标格：
//   - 若食物在安全窗口 [1, distToTail) 内且窗口 BFS 可达，走 BFS 首步捷径；
//   - 否则退回 Hamiltonian 环走 cycleNext[head]（当 distToTail == 1 时，cycleNext[head] 即为即将让开的旧尾格）。
func chooseNext() int32 {
	head := body[headSlot]
	if food < 0 {
		return cycleNext[head]
	}

	hp := cyclePos[head]
	tp := cyclePos[body[tailSlot]]

	// length == 1 时头尾同格（hp == tp），头前方的全部 N-1 个空格均在安全窗口内，因此 distToTail = N。
	distToTail := gameN
	if length > 1 {
		distToTail = forwardDist(hp, tp)
	}

	foodDist := forwardDist(hp, cyclePos[food])
	if foodDist >= 1 && foodDist < distToTail {
		if next := bfsSafeWindow(hp, foodDist); next >= 0 {
			return next
		}
	}

	return cycleNext[head]
}

// tick 自动选择下一步并推进一拍状态机。
func tick() int32 {
	nextCell := chooseNext()
	return tickWithDir(dirBetween(body[headSlot], nextCell))
}

// ============================================================================
// 7. 棋盘几何、整帧渲染与主循环
// ============================================================================

// computeBoardSize 由终端行列数 rows×cols 计算棋盘逻辑宽高 W×H：
//   - 高度 H = rows - 4（1 行 HUD + 2 行上下边框 + 1 行底部防滚屏余量），并向下取偶数；
//   - 宽度 W = (cols - 3) / 2（左右边框 '|' 各 1 列 + 左边框内侧留白 1 列 + 每格占 2 列“符号+空格”）；
//   - 最终夹到上限 [maxW, maxH]（不超过 MaxW=256, MaxH=128）。
func computeBoardSize(rows, cols, maxW, maxH int32) (w, h int32) {
	if maxW <= 0 || maxW > MaxW {
		maxW = MaxW
	}
	if maxH <= 0 || maxH > MaxH {
		maxH = MaxH
	}
	h = min((rows-4)&^1, maxH)
	w = min((cols-3)/2, maxW)
	return w, h
}

// appendBytes 将字符串 s 的字节依次写入 frame[pos..]，返回更新后的偏移。
func appendBytes(pos int32, s string) int32 {
	for i := 0; i < len(s); i++ {
		frame[pos] = s[i]
		pos++
	}
	return pos
}

// appendUint 将无符号整数 v 转为十进制 ASCII 写入 frame[pos..]，返回更新后的偏移。
func appendUint(pos int32, v uint64) int32 {
	if v == 0 {
		frame[pos] = '0'
		return pos + 1
	}
	var digits [20]byte
	n := 0
	for v > 0 {
		digits[n] = byte('0' + (v % 10))
		v /= 10
		n++
	}
	for i := n - 1; i >= 0; i-- {
		frame[pos] = digits[i]
		pos++
	}
	return pos
}

// appendBorderLine 向 frame[pos..] 写入一行上下边框：`+` + (2W+1) 个 `-` + `+\r\n`。
// 在汇编中，中间连续的 (2W+1) 个 '-' 可直接调用 FillByte 完成。
func appendBorderLine(pos, innerCols int32) int32 {
	frame[pos] = '+'
	pos++
	for range innerCols {
		frame[pos] = '-'
		pos++
	}
	frame[pos] = '+'
	pos++
	return appendBytes(pos, "\r\n")
}

// buildFrame 在 frame 缓冲区内构建完整一帧并更新 frameLen。
//
// 视觉规范（等宽字体下单个字符高宽比约 2:1；每格渲染为“1 个图形字符 + 1 个空格”共 2 列，
// 左边框 '|' 后额外补 1 个空格，使上下步长与左右步长严格 1:1 等宽且左右留白对称）：
//
//	SNAKE 14x14  LEN 5/196  FOOD 4  TICK 23\r\n
//	+-----------------------------+\r\n
//	| ■ ■ ■ ■ ■       ◆           |\r\n
//	| ■                           |\r\n
//	...
//	+-----------------------------+\r\n
//
// 格子 UTF-8 字节编码（对汇编十分友好）：
//   - 蛇  （"■ "）：U+25A0 实心方形（0xE2 0x96 0xA0）+ 空格（0x20）= 4 字节（小端 uint32: 0x20A096E2，一条 MOVW）
//   - 食物（"◆ "）：U+25C6 实心菱形（0xE2 0x97 0x86）+ 空格（0x20）= 4 字节（小端 uint32: 0x208697E2，一条 MOVW）
//   - 空地（"  "）：两个空格（0x20 0x20）                        = 2 字节（小端 uint16: 0x2020，一条 MOVH）
func buildFrame() {
	pos := int32(0)
	innerCols := gameW*2 + 1

	// 1. 光标归位（\x1b[H）：直接覆盖上一帧，避免每帧清屏引起的闪烁
	pos = appendBytes(pos, "\x1b[H")

	// 2. 顶部 HUD 状态栏（行尾加 \x1b[K 清除可能残留的旧长数字）
	pos = appendBytes(pos, "SNAKE ")
	pos = appendUint(pos, uint64(gameW))
	pos = appendBytes(pos, "x")
	pos = appendUint(pos, uint64(gameH))
	pos = appendBytes(pos, "  LEN ")
	pos = appendUint(pos, uint64(length))
	pos = appendBytes(pos, "/")
	pos = appendUint(pos, uint64(gameN))
	pos = appendBytes(pos, "  FOOD ")
	pos = appendUint(pos, uint64(foodEaten))
	pos = appendBytes(pos, "  TICK ")
	pos = appendUint(pos, uint64(ticks))
	pos = appendBytes(pos, "\x1b[K\r\n")

	// 3. 上边框
	pos = appendBorderLine(pos, innerCols)

	// 4. H 行棋盘格子
	for y := int32(0); y < gameH; y++ {
		frame[pos] = '|'
		frame[pos+1] = ' '
		pos += 2

		rowBase := y * gameW
		for x := int32(0); x < gameW; x++ {
			idx := rowBase + x
			switch {
			case occ[idx] != 0:
				// "■ "（U+25A0 + ' '，4 字节）
				frame[pos] = 0xe2
				frame[pos+1] = 0x96
				frame[pos+2] = 0xa0
				frame[pos+3] = ' '
				pos += 4
			case idx == food:
				// "◆ "（U+25C6 + ' '，4 字节）
				frame[pos] = 0xe2
				frame[pos+1] = 0x97
				frame[pos+2] = 0x86
				frame[pos+3] = ' '
				pos += 4
			default:
				// "  "（2 字节）
				frame[pos] = ' '
				frame[pos+1] = ' '
				pos += 2
			}
		}

		frame[pos] = '|'
		pos++
		pos = appendBytes(pos, "\r\n")
	}

	// 5. 下边框
	pos = appendBorderLine(pos, innerCols)
	frameLen = pos
}

// render 构建当前帧并通过单次 sysWrite 写到标准输出 (fd=1)。
func render() {
	buildFrame()
	sysWrite(1, &frame[0], frameLen)
}

// writeSummary 在退出备用屏幕后向主屏幕输出一行通关或失败摘要。
func writeSummary(won bool) {
	pos := int32(0)
	if won {
		pos = appendBytes(pos, "[WIN] ")
	} else {
		pos = appendBytes(pos, "[DEAD] ")
	}
	pos = appendBytes(pos, "board=")
	pos = appendUint(pos, uint64(gameW))
	pos = appendBytes(pos, "x")
	pos = appendUint(pos, uint64(gameH))
	pos = appendBytes(pos, " length=")
	pos = appendUint(pos, uint64(length))
	pos = appendBytes(pos, "/")
	pos = appendUint(pos, uint64(gameN))
	pos = appendBytes(pos, " ticks=")
	pos = appendUint(pos, uint64(ticks))
	pos = appendBytes(pos, "\n")
	sysWrite(1, &frame[0], pos)
}

// Run 串联终端尺寸探测、游戏初始化、自动寻路主循环、动态 Turbo 调速与终端恢复。
func Run(maxW, maxH, baseDelayUS int32, seed uint64, headless bool) int32 {
	packed := termSize()
	termRows = int32(uint64(packed) >> 32)
	termCols = int32(packed & 0xFFFFFFFF)

	w, h := computeBoardSize(termRows, termCols, maxW, maxH)
	if w < MinW || h < MinH {
		msg := []byte("snake: terminal too small (need at least 11 cols x 8 rows)\n")
		sysWrite(2, &msg[0], int32(len(msg)))
		return 1
	}

	initGame(w, h, seed)

	if !headless {
		termEnter(1)
		render()
	}

	for status != StatusWin && status != StatusDead {
		tick()

		if !headless {
			// 分段 Turbo 调速：
			//   - 前期（length < N/2）：每步渲染，清晰展示 BFS 捷径追逐食物；
			//   - 中期（N/2 <= length < 3N/4）：每 4 步渲染 1 帧，睡眠缩短为 1/4；
			//   - 后期（length >= 3N/4）：安全窗口收窄、沿环步数变多，每 12 步渲染 1 帧，睡眠缩短为 1/10；
			//   - 吃到食物或到达终态的瞬间必渲染，确保每次增长都肉眼可见。
			renderEvery := int64(1)
			delay := baseDelayUS
			if length*2 >= gameN {
				renderEvery = 4
				delay = baseDelayUS / 4
			}
			if length*4 >= gameN*3 {
				renderEvery = 12
				delay = baseDelayUS / 10
			}
			if status == StatusWin || status == StatusDead || status == StatusAte || ticks%renderEvery == 0 {
				render()
				if delay > 0 {
					sleepUS(delay)
				}
			}
		}
	}

	if !headless {
		// 满盘最终帧停留 600ms，让肉眼看清填满状态后再切回主屏幕
		render()
		sleepUS(600_000)
		termRestore(1)
	}

	won := (status == StatusWin)
	writeSummary(won)
	if !won {
		return 1
	}
	return 0
}

func main() {
	maxW := flag.Int("w", DefaultDemoMaxW, "最大棋盘宽度（列格数）")
	maxH := flag.Int("h", DefaultDemoMaxH, "最大棋盘高度（行格数，自动向下取偶数）")
	delayMS := flag.Int("delay", 18, "基础每步睡眠毫秒数（中后期自动 Turbo 加速）")
	seed := flag.Uint64("seed", DefaultSeed, "Xorshift64 初始非零随机种子")
	headless := flag.Bool("headless", false, "无头模式（不切备用屏幕、不睡眠，仅打印最终通关摘要）")
	flag.Parse()

	sysExit(Run(int32(*maxW), int32(*maxH), int32(*delayMS*1000), *seed, *headless))
}
