package term

import (
	"bytes"
	"errors"
	"io"
	"math"
	"math/rand/v2"
	"os"
	"syscall"
	"testing"
	"time"
)

// ============================================================================
// M2-01 sysWrite 单元测试
//
// 对照契约（见 term.go 与 docs/2.2-CONTRACTS.md §4.2），汇编实现需要覆盖 4 条主路径：
//
//  1. 入口防御（n <= 0）  ：直接返回 0，不触发 SVC，也不解引用 buf（见 TestSysWrite）
//  2. 循环写入（短写续写）：单次 SVC 写入字节 k < rem 时，buf += k、rem -= k 继续循环，
//                          全部写完后返回原始总长度 n（见 TestSysWrite / TestSysWriteShortWrite）
//  3. 错误处理（Carry=1）：SVC 返回时若 Carry 置位（BCS），R0 为正 errno：
//                          - 若 R0 == EINTR (4)，不改 buf/rem 原地重试；
//                          - 其他 errno，取负返回 -errno（见 TestSysWriteErrors）
//  4. 零字节保护（R0==0）：SVC 成功但返回 0 字节时，返回 -EIO (-5) 防止死循环
//
// 注：测试全部通过进程内 os.Pipe() 管道完成，不污染真实终端屏幕。
// ============================================================================

// TestSysWrite 验证正常写入与 n <= 0 边界。
//
// 对应汇编检查点：
//   - 参数读取：n 是 int32，必须用有符号 MOVW 读取（不能用无符号 MOVWU）并用有符号比较（BLE），
//     否则 n = -1 或 MinInt32 会被当成大正数送进内核，导致后面两条负数用例失败。
//   - 返回值保存：循环过程中剩余字节数 rem 会递减到 0，但函数最终要返回“原始请求长度 n”，
//     因此入口处需要保留一份原始 n（或在归零路径上先把 0 写入 ret+24(FP)）。
//   - 1 MiB 大缓冲：macOS 管道默认容量为 64 KiB，一次 SVC 写不完 1 MiB，
//     必须靠循环推进 buf 指针、扣减剩余长度才能通过 "large buffer across pipe capacity"。
func TestSysWrite(t *testing.T) {
	// 构造 1 MiB 递增规律数据，用于跨管道容量的大块写入测试。
	large := make([]byte, 1<<20)
	for i := range large {
		large[i] = byte(i*31 + 7)
	}

	tests := []struct {
		name     string
		data     []byte // 输入切片（nil 表示向 sysWrite 传入空指针 buf = nil）
		n        int32  // 请求写入的字节数
		wantRet  int64  // 期望 sysWrite 的返回值
		wantPipe []byte // 期望管道读端收到的数据（nil 表示管道中不应出现任何字节）
	}{
		// 常规：整段写入、只写前缀、单字节、1 MiB 跨管道容量（触发多次 SVC 循环）。
		{"small buffer", []byte("hello"), 5, 5, []byte("hello")},
		{"prefix of buffer", []byte("hello"), 3, 3, []byte("hel")},
		{"single byte", []byte{0x42}, 1, 1, []byte{0x42}},
		{"large buffer across pipe capacity", large, int32(len(large)), int64(len(large)), large},

		// 精确边界：n == 0 时立即返回 0，且不能解引用 buf（传入 nil 也不会崩溃）。
		{"zero length nil buffer", nil, 0, 0, nil},
		{"zero length valid buffer", []byte("abc"), 0, 0, nil},

		// 契约角落：n < 0 时同样返回 0；MinInt32 专门抓“误用 MOVWU / 无符号条件码”的 bug。
		{"negative length writes nothing", []byte("abc"), -1, 0, nil},
		{"min int32 length writes nothing", []byte("abc"), math.MinInt32, 0, nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, wfd := newBlockingPipe(t)
			buf := slicePtr(tt.data)

			// 分支 A：期望不写入任何字节（n <= 0 用例）。
			if tt.wantPipe == nil {
				gotRet := sysWrite(wfd, buf, tt.n)
				if gotRet != tt.wantRet {
					t.Fatalf("sysWrite(fd=%d, n=%d) = %d, want %d", wfd, tt.n, gotRet, tt.wantRet)
				}
				assertPipeEmpty(t, r)
				return
			}

			// 分支 B：期望写入 wantPipe。
			// 先在后台启动读协程，防止写入量超过管道容量（64 KiB）时 sysWrite 阻塞等读端。
			readCh := startAsyncRead(r, len(tt.wantPipe))
			gotRet := sysWrite(wfd, buf, tt.n)
			gotPipe := waitRead(t, readCh)

			if gotRet != tt.wantRet {
				t.Fatalf("sysWrite(fd=%d, n=%d) = %d, want %d", wfd, tt.n, gotRet, tt.wantRet)
			}
			if !bytes.Equal(gotPipe, tt.wantPipe) {
				i := firstDiffIndex(gotPipe, tt.wantPipe)
				t.Fatalf("pipe byte[%d] mismatch: got %#x, want %#x", i, gotPipe[i], tt.wantPipe[i])
			}
		})
	}
}

// TestSysWriteRandom 使用固定随机种子（0x5eed）对拍 50 轮随机长度与随机内容。
//
// 目的：覆盖手写表格没穷举到的各种中间长度（0 ~ 200 KB），验证指针推进
// （ADD R0, R20）与剩余字节扣减（SUB R0, R22）在多轮拼接后不会错位或漏字节。
func TestSysWriteRandom(t *testing.T) {
	const (
		rounds = 50
		maxLen = 200_000
		seed   = 0x5eed
	)

	rnd := rand.New(rand.NewPCG(seed, seed))
	for round := range rounds {
		n := rnd.IntN(maxLen)
		data := make([]byte, n)
		for i := range data {
			data[i] = byte(rnd.Uint32())
		}

		r, wfd := newBlockingPipe(t)
		if n == 0 {
			if got := sysWrite(wfd, nil, 0); got != 0 {
				t.Fatalf("round %d (n=0): sysWrite = %d, want 0", round, got)
			}
			continue
		}

		readCh := startAsyncRead(r, n)
		gotRet := sysWrite(wfd, &data[0], int32(n))
		gotPipe := waitRead(t, readCh)

		if gotRet != int64(n) {
			t.Fatalf("round %d (n=%d): sysWrite = %d, want %d", round, n, gotRet, n)
		}
		if !bytes.Equal(gotPipe, data) {
			i := firstDiffIndex(gotPipe, data)
			t.Fatalf("round %d (n=%d): byte[%d] got %#x, want %#x",
				round, n, i, gotPipe[i], data[i])
		}
	}
}

// TestSysWriteErrors 验证系统调用失败时的错误码转换契约。
//
// 对应汇编检查点：
//   - Darwin arm64 执行 SVC $0x80 后，若出错会置位 PSTATE.C（Carry 标志，可用 BCS/BHS 捕获），
//     此时 R0 存放的是正数 errno（如 EBADF=9、EAGAIN=35）。
//   - 契约要求返回 -errno（如 -9、-35）：汇编需用 NEG R0, R0 取负后再写入 ret+24(FP)。
//     如果忘了检查 Carry 直接把 R0 当成功字节数，或固定返回 -1，本测试会失败。
func TestSysWriteErrors(t *testing.T) {
	oneByte := []byte{0x42}

	// 场景 1：传入非法负 fd（-1），内核直接返回 EBADF (9)，sysWrite 应返回 -9。
	t.Run("invalid fd returns negative errno", func(t *testing.T) {
		got := sysWrite(-1, &oneByte[0], 1)
		if got != -int64(EBADF) {
			t.Fatalf("sysWrite(fd=-1) = %d, want %d (-EBADF)", got, -int64(EBADF))
		}
	})

	// 场景 2：写端 fd 已经关闭，写入时返回 -EBADF (-9)。
	t.Run("closed fd returns negative errno", func(t *testing.T) {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatalf("os.Pipe: %v", err)
		}
		defer r.Close()

		wfd := int32(w.Fd())
		if err := w.Close(); err != nil {
			t.Fatalf("close write end: %v", err)
		}
		if got := sysWrite(wfd, &oneByte[0], 1); got != -int64(EBADF) {
			t.Fatalf("sysWrite(closed fd=%d) = %d, want %d (-EBADF)", wfd, got, -int64(EBADF))
		}
	})

	// 场景 3：向只读端（管道读端 rfd）执行写入，内核返回 EBADF (9)，sysWrite 应返回 -9。
	t.Run("read only fd returns negative errno", func(t *testing.T) {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatalf("os.Pipe: %v", err)
		}
		defer r.Close()
		defer w.Close()

		rfd := int32(r.Fd())
		if got := sysWrite(rfd, &oneByte[0], 1); got != -int64(EBADF) {
			t.Fatalf("sysWrite(read-only fd=%d) = %d, want %d (-EBADF)", rfd, got, -int64(EBADF))
		}
	})

	// 场景 4：非阻塞管道被写满后再写 1 字节，内核返回 EAGAIN (35)，sysWrite 应返回 -35。
	t.Run("full nonblocking pipe returns negative errno", func(t *testing.T) {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatalf("os.Pipe: %v", err)
		}
		defer r.Close()
		defer w.Close()

		wfd := int32(w.Fd())
		if err := syscall.SetNonblock(int(wfd), true); err != nil {
			t.Fatalf("SetNonblock: %v", err)
		}
		fillNonblockPipe(t, wfd)

		if got := sysWrite(wfd, &oneByte[0], 1); got != -int64(EAGAIN) {
			t.Fatalf("sysWrite(full pipe fd=%d) = %d, want %d (-EAGAIN)", wfd, got, -int64(EAGAIN))
		}
	})
}

// TestSysWriteShortWrite 确定性地构造一次“短写（Partial Write）”，验证汇编循环不会半途而废。
//
// 为什么要专门构造这个测试？
//
//	在普通阻塞管道上写小数据，内核一次 SVC 就能全部收下；只有当管道剩余空间小于请求长度时，
//	单次 write 才会只写入一部分字节（短写）。
//
// 实验步骤：
//  1. 把非阻塞管道彻底灌满（假设容量为 C 字节，里面全是 0x00），再从读端抽走 100 字节，
//     此时管道里只剩 100 字节的空位。
//  2. 调用 sysWrite 写入 4096 个 0xAB：
//     - 第 1 轮 SVC：内核只能收下 100 个 0xAB（返回 R0 = 100）；
//     - 汇编扣减剩余长度（4096 - 100 = 3996 > 0），推进指针并进入第 2 轮 SVC；
//     - 第 2 轮 SVC：管道已满，内核置 Carry=1、R0=EAGAIN(35)，汇编返回 -35。
//  3. 如果汇编没写循环（调一次 SVC 就直接返回 R0），这里会返回正数 +100 而不是 -35，测试立刻报错。
func TestSysWriteShortWrite(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	defer r.Close()
	defer w.Close()

	// 步骤 1：将写端设为非阻塞并灌满 0x00，然后读走 shortRoom (100) 字节腾出固定空位。
	wfd := int32(w.Fd())
	if err := syscall.SetNonblock(int(wfd), true); err != nil {
		t.Fatalf("SetNonblock: %v", err)
	}
	pipeCap := fillNonblockPipe(t, wfd)

	drainedRoom := make([]byte, shortRoom)
	if err := r.SetReadDeadline(time.Now().Add(testIODeadline)); err != nil {
		t.Fatalf("SetReadDeadline: %v", err)
	}
	if _, err := io.ReadFull(r, drainedRoom); err != nil {
		t.Fatalf("drain 100-byte room: %v", err)
	}

	// 步骤 2：请求写 4096 字节的 0xAB；期望第 1 轮短写成功后，第 2 轮遇到 EAGAIN 返回 -35。
	payload := bytes.Repeat([]byte{0xAB}, 4096)
	got := sysWrite(wfd, &payload[0], int32(len(payload)))
	if got != -int64(EAGAIN) {
		t.Fatalf("sysWrite after short write = %d, want %d (-EAGAIN); "+
			"若返回了正数，说明第一次短写后没有继续循环", got, -int64(EAGAIN))
	}

	// 步骤 3：先把管道前段残余的 0x00 填充字节读光，再验证尾部确实写进了第 1 轮的 0xAB。
	remainingZeros := make([]byte, pipeCap-shortRoom)
	if err := r.SetReadDeadline(time.Now().Add(testIODeadline)); err != nil {
		t.Fatalf("SetReadDeadline: %v", err)
	}
	if _, err := io.ReadFull(r, remainingZeros); err != nil {
		t.Fatalf("drain remaining zero filler: %v", err)
	}

	if err := r.SetReadDeadline(time.Now().Add(tailReadWait)); err != nil {
		t.Fatalf("SetReadDeadline: %v", err)
	}
	tail := make([]byte, len(payload))
	n, err := r.Read(tail)
	if err != nil && !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("read short-write tail: %v", err)
	}
	if n <= 0 || n > shortRoom {
		t.Fatalf("short write landed %d bytes in pipe, want within [1, %d]", n, shortRoom)
	}
	for i := range n {
		if tail[i] != 0xAB {
			t.Fatalf("tail byte[%d] = %#x, want 0xab", i, tail[i])
		}
	}
}

// ============================================================================
// 测试辅助函数（管道构造、后台异步读取与字节对比）
// ============================================================================

const (
	testIODeadline = 5 * time.Second        // 单次管道读写的超时保护上限，防止汇编死循环时挂死测试
	shortRoom      = 100                    // 短写测试中预先腾出的管道空位（字节）
	noOutputWait   = 100 * time.Millisecond // 验证“无任何字节写入”时的读等待时间
	tailReadWait   = 500 * time.Millisecond // 短写测试读取尾部字节的超时上限
)

type asyncReadResult struct {
	data []byte
	err  error
}

// slicePtr 返回切片首字节指针；空切片或 nil 返回 nil。
func slicePtr(b []byte) *byte {
	if len(b) == 0 {
		return nil
	}
	return &b[0]
}

// newBlockingPipe 创建一对管道，并返回读端 *os.File 与“阻塞模式”的写端 fd。
//
// 说明：Go 的 os.Pipe() 默认处于非阻塞模式（由 runtime poller 托管）；
// 调用 w.Fd() 会由标准库自动将其切回操作系统默认的阻塞模式，与真实终端 stdout 行为一致。
func newBlockingPipe(t *testing.T) (*os.File, int32) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	t.Cleanup(func() {
		r.Close()
		w.Close()
	})
	return r, int32(w.Fd())
}

// startAsyncRead 在后台启动协程，从 r 精确读取 n 个字节；配合 waitRead 取回结果。
func startAsyncRead(r *os.File, n int) <-chan asyncReadResult {
	ch := make(chan asyncReadResult, 1)
	go func() {
		buf := make([]byte, n)
		_, err := io.ReadFull(r, buf)
		ch <- asyncReadResult{data: buf, err: err}
	}()
	return ch
}

// waitRead 等待后台读协程完成，超时（5 秒）则直接判定失败，避免测试无限挂起。
func waitRead(t *testing.T, ch <-chan asyncReadResult) []byte {
	t.Helper()
	select {
	case res := <-ch:
		if res.err != nil {
			t.Fatalf("pipe reader failed: %v", res.err)
		}
		return res.data
	case <-time.After(testIODeadline):
		t.Fatal("pipe reader timed out: sysWrite 可能卡在循环中，或实际写入字节数少于请求值 n")
		return nil
	}
}

// assertPipeEmpty 断言管道读端在 noOutputWait 内读不到任何字节（用于 n <= 0 用例）。
func assertPipeEmpty(t *testing.T, r *os.File) {
	t.Helper()
	if err := r.SetReadDeadline(time.Now().Add(noOutputWait)); err != nil {
		t.Fatalf("SetReadDeadline: %v", err)
	}
	var one [1]byte
	n, err := r.Read(one[:])
	if err == nil {
		t.Fatalf("expected no output, but read %d byte(s) (first=%#x)", n, one[0])
	}
	if !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("Read error = %v, want os.ErrDeadlineExceeded", err)
	}
}

// fillNonblockPipe 向非阻塞写端持续灌入 0x00 直到触发 EAGAIN，返回灌入的总字节数（即管道容量）。
func fillNonblockPipe(t *testing.T, fd int32) int {
	t.Helper()
	zeros := make([]byte, 4096)
	filled := 0
	for filled <= 1<<20 {
		n, err := syscall.Write(int(fd), zeros)
		if err == syscall.EAGAIN {
			if filled == 0 {
				t.Fatalf("pipe reported full before accepting any bytes")
			}
			return filled
		}
		if err != nil {
			t.Fatalf("fill pipe after %d bytes: %v", filled, err)
		}
		if n == 0 {
			t.Fatalf("fill pipe: zero-length write at %d bytes", filled)
		}
		filled += n
	}
	t.Fatalf("pipe did not fill after %d bytes", filled)
	return 0
}

// firstDiffIndex 返回两个切片首个不相等字节的下标；完全相同时返回 -1。
func firstDiffIndex(got, want []byte) int {
	limit := min(len(got), len(want))
	for i := range limit {
		if got[i] != want[i] {
			return i
		}
	}
	if len(got) != len(want) {
		return limit
	}
	return -1
}
