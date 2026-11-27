package term

import (
	"bytes"
	"errors"
	"io"
	"math"
	"math/rand/v2"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"testing"
	"time"
)

// TestMain 支持通过环境变量 GOPLAN9SNAKE_TEST_EXIT 在子进程中直接调用 SysExit(code)，
// 用于在不终止主测试进程的前提下验证 SysExit 的真实进程退出码。
func TestMain(m *testing.M) {
	if raw := os.Getenv("GOPLAN9SNAKE_TEST_EXIT"); raw != "" {
		code, err := strconv.Atoi(raw)
		if err != nil {
			os.Exit(99)
		}
		SysExit(int32(code))
		// 如果 SysExit 没有终止进程而返回了，以特殊退出码 98 报错。
		os.Exit(98)
	}
	os.Exit(m.Run())
}

// ============================================================================
// 1. SysWrite 测试（正常写入、n <= 0 边界、随机对拍、负 errno 与短写续写）
// ============================================================================

func TestSysWrite(t *testing.T) {
	large := make([]byte, 1<<20)
	for i := range large {
		large[i] = byte(i*31 + 7)
	}

	tests := []struct {
		name     string
		data     []byte
		n        int32
		wantRet  int64
		wantPipe []byte
	}{
		// 常规：整段写入、前缀、单字节、1 MiB 跨管道容量
		{"small buffer", []byte("hello"), 5, 5, []byte("hello")},
		{"prefix of buffer", []byte("hello"), 3, 3, []byte("hel")},
		{"single byte", []byte{0x42}, 1, 1, []byte{0x42}},
		{"large buffer across pipe capacity", large, int32(len(large)), int64(len(large)), large},

		// 精确边界：n == 0 时立即返回 0，且不解引用 buf
		{"zero length nil buffer", nil, 0, 0, nil},
		{"zero length valid buffer", []byte("abc"), 0, 0, nil},

		// 契约角落：n < 0 返回 0（MinInt32 检验有符号 MOVW 与 BLE）
		{"negative length writes nothing", []byte("abc"), -1, 0, nil},
		{"min int32 length writes nothing", []byte("abc"), math.MinInt32, 0, nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, wfd := newBlockingPipe(t)
			buf := slicePtr(tt.data)

			if tt.wantPipe == nil {
				gotRet := SysWrite(wfd, buf, tt.n)
				if gotRet != tt.wantRet {
					t.Fatalf("SysWrite(fd=%d, n=%d) = %d, want %d", wfd, tt.n, gotRet, tt.wantRet)
				}
				assertPipeEmpty(t, r)
				return
			}

			readCh := startAsyncRead(r, len(tt.wantPipe))
			gotRet := SysWrite(wfd, buf, tt.n)
			gotPipe := waitRead(t, readCh)

			if gotRet != tt.wantRet {
				t.Fatalf("SysWrite(fd=%d, n=%d) = %d, want %d", wfd, tt.n, gotRet, tt.wantRet)
			}
			if !bytes.Equal(gotPipe, tt.wantPipe) {
				i := firstDiffIndex(gotPipe, tt.wantPipe)
				t.Fatalf("pipe byte[%d] mismatch: got %#x, want %#x", i, gotPipe[i], tt.wantPipe[i])
			}
		})
	}
}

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
			if got := SysWrite(wfd, nil, 0); got != 0 {
				t.Fatalf("round %d (n=0): SysWrite = %d, want 0", round, got)
			}
			continue
		}

		readCh := startAsyncRead(r, n)
		gotRet := SysWrite(wfd, &data[0], int32(n))
		gotPipe := waitRead(t, readCh)

		if gotRet != int64(n) {
			t.Fatalf("round %d (n=%d): SysWrite = %d, want %d", round, n, gotRet, n)
		}
		if !bytes.Equal(gotPipe, data) {
			i := firstDiffIndex(gotPipe, data)
			t.Fatalf("round %d (n=%d): byte[%d] got %#x, want %#x",
				round, n, i, gotPipe[i], data[i])
		}
	}
}

func TestSysWriteErrors(t *testing.T) {
	oneByte := []byte{0x42}

	t.Run("invalid fd returns negative errno", func(t *testing.T) {
		got := SysWrite(-1, &oneByte[0], 1)
		if got != -int64(EBADF) {
			t.Fatalf("SysWrite(fd=-1) = %d, want %d (-EBADF)", got, -int64(EBADF))
		}
	})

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
		if got := SysWrite(wfd, &oneByte[0], 1); got != -int64(EBADF) {
			t.Fatalf("SysWrite(closed fd=%d) = %d, want %d (-EBADF)", wfd, got, -int64(EBADF))
		}
	})

	t.Run("read only fd returns negative errno", func(t *testing.T) {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatalf("os.Pipe: %v", err)
		}
		defer r.Close()
		defer w.Close()

		rfd := int32(r.Fd())
		if got := SysWrite(rfd, &oneByte[0], 1); got != -int64(EBADF) {
			t.Fatalf("SysWrite(read-only fd=%d) = %d, want %d (-EBADF)", rfd, got, -int64(EBADF))
		}
	})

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

		if got := SysWrite(wfd, &oneByte[0], 1); got != -int64(EAGAIN) {
			t.Fatalf("SysWrite(full pipe fd=%d) = %d, want %d (-EAGAIN)", wfd, got, -int64(EAGAIN))
		}
	})
}

func TestSysWriteShortWrite(t *testing.T) {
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
	pipeCap := fillNonblockPipe(t, wfd)

	drainedRoom := make([]byte, shortRoom)
	if err := r.SetReadDeadline(time.Now().Add(testIODeadline)); err != nil {
		t.Fatalf("SetReadDeadline: %v", err)
	}
	if _, err := io.ReadFull(r, drainedRoom); err != nil {
		t.Fatalf("drain 100-byte room: %v", err)
	}

	payload := bytes.Repeat([]byte{0xAB}, 4096)
	got := SysWrite(wfd, &payload[0], int32(len(payload)))
	if got != -int64(EAGAIN) {
		t.Fatalf("SysWrite after short write = %d, want %d (-EAGAIN)", got, -int64(EAGAIN))
	}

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
// 2. SysExit 测试（通过子进程 re-exec 验证退出码 0、1、7）
// ============================================================================

func TestSysExit(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}

	for _, wantCode := range []int{0, 1, 7} {
		t.Run("exit code "+strconv.Itoa(wantCode), func(t *testing.T) {
			cmd := exec.Command(exe, "-test.run=^$")
			cmd.Env = append(os.Environ(), "GOPLAN9SNAKE_TEST_EXIT="+strconv.Itoa(wantCode))
			out, err := cmd.CombinedOutput()
			if len(out) != 0 {
				t.Fatalf("SysExit(%d) produced unexpected output: %q", wantCode, out)
			}
			if wantCode == 0 {
				if err != nil {
					t.Fatalf("SysExit(0) returned error: %v", err)
				}
				return
			}
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) {
				t.Fatalf("SysExit(%d): err = %v, want *exec.ExitError", wantCode, err)
			}
			if got := exitErr.ExitCode(); got != wantCode {
				t.Fatalf("SysExit(%d) exit code = %d, want %d (98 means SysExit returned without exiting)",
					wantCode, got, wantCode)
			}
		})
	}
}

// ============================================================================
// 3. SleepUS 测试（0/负数立即返回，正微秒按 5ms 分片休眠）
// ============================================================================

func TestSleepUS(t *testing.T) {
	t.Run("non positive returns immediately", func(t *testing.T) {
		start := time.Now()
		for _, us := range []int32{0, -1, -5000, math.MinInt32} {
			SleepUS(us)
		}
		if elapsed := time.Since(start); elapsed > 50*time.Millisecond {
			t.Fatalf("non-positive SleepUS took %v, want < 50ms", elapsed)
		}
	})

	t.Run("positive duration sleeps across multiple chunks", func(t *testing.T) {
		start := time.Now()
		SleepUS(60_000) // 60ms = 12 个 5ms 分片
		elapsed := time.Since(start)
		if elapsed < 40*time.Millisecond || elapsed > 250*time.Millisecond {
			t.Fatalf("SleepUS(60000) elapsed = %v, want within [40ms, 250ms]", elapsed)
		}
	})
}

// ============================================================================
// 4. SysIoctl 与 TermSize 测试（非 tty 回退与错误码）
// ============================================================================

func TestSysIoctl(t *testing.T) {
	var ws [8]byte

	t.Run("pipe fd returns ENOTTY", func(t *testing.T) {
		r, wfd := newBlockingPipe(t)
		_ = r
		got := SysIoctl(wfd, TIOCGWINSZ, &ws[0])
		if got != ENOTTY {
			t.Fatalf("SysIoctl(pipe, TIOCGWINSZ) = %d, want %d (ENOTTY)", got, ENOTTY)
		}
	})

	t.Run("invalid fd returns EBADF", func(t *testing.T) {
		got := SysIoctl(-1, TIOCGWINSZ, &ws[0])
		if got != EBADF {
			t.Fatalf("SysIoctl(-1, TIOCGWINSZ) = %d, want %d (EBADF)", got, EBADF)
		}
	})
}

func TestTermSize(t *testing.T) {
	packed := TermSize()
	rows := int32(uint64(packed) >> 32)
	cols := int32(packed & 0xFFFFFFFF)

	// 在 `go test` 默认管道 stdout 下应回退到 24x80；在 pty 下也必须为正尺寸。
	if rows <= 0 || cols <= 0 {
		t.Fatalf("TermSize() = %#x (rows=%d, cols=%d), want positive dimensions", packed, rows, cols)
	}
	var ws [8]byte
	if SysIoctl(1, TIOCGWINSZ, &ws[0]) != 0 {
		if rows != FallbackRows || cols != FallbackCols {
			t.Fatalf("non-tty TermSize() = (%d, %d), want fallback (%d, %d)",
				rows, cols, FallbackRows, FallbackCols)
		}
	}
}

// ============================================================================
// 5. TermEnter 与 TermRestore 测试（管道捕获 ANSI 序列逐字节比对）
// ============================================================================

func TestTermEnterAndRestore(t *testing.T) {
	t.Run("term enter sequence", func(t *testing.T) {
		r, wfd := newBlockingPipe(t)
		want := []byte("\x1b[?1049h\x1b[?25l\x1b[H\x1b[2J")
		readCh := startAsyncRead(r, len(want))
		TermEnter(wfd)
		got := waitRead(t, readCh)
		if !bytes.Equal(got, want) {
			t.Fatalf("TermEnter bytes = %q, want %q", got, want)
		}
	})

	t.Run("term restore sequence", func(t *testing.T) {
		r, wfd := newBlockingPipe(t)
		want := []byte("\x1b[?25h\x1b[?1049l")
		readCh := startAsyncRead(r, len(want))
		TermRestore(wfd)
		got := waitRead(t, readCh)
		if !bytes.Equal(got, want) {
			t.Fatalf("TermRestore bytes = %q, want %q", got, want)
		}
	})
}

// ============================================================================
// 测试辅助函数（管道构造、后台异步读取与字节对比）
// ============================================================================

const (
	testIODeadline = 3 * time.Second
	shortRoom      = 100
	noOutputWait   = 80 * time.Millisecond
	tailReadWait   = 300 * time.Millisecond
)

type asyncReadResult struct {
	data []byte
	err  error
}

func slicePtr(b []byte) *byte {
	if len(b) == 0 {
		return nil
	}
	return &b[0]
}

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

func startAsyncRead(r *os.File, n int) <-chan asyncReadResult {
	ch := make(chan asyncReadResult, 1)
	go func() {
		buf := make([]byte, n)
		_, err := io.ReadFull(r, buf)
		ch <- asyncReadResult{data: buf, err: err}
	}()
	return ch
}

func waitRead(t *testing.T, ch <-chan asyncReadResult) []byte {
	t.Helper()
	select {
	case res := <-ch:
		if res.err != nil {
			t.Fatalf("pipe reader failed: %v", res.err)
		}
		return res.data
	case <-time.After(testIODeadline):
		t.Fatal("pipe reader timed out: 汇编函数可能未写入字节或写入长度少于期望值")
		return nil
	}
}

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
