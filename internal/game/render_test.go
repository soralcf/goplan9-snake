package game

import (
	"strconv"
	"strings"
	"testing"
)

func readFrameString() string {
	n := getFrameLen()
	if n <= 0 {
		return ""
	}
	buf := make([]byte, n)
	for i := int32(0); i < n; i++ {
		buf[i] = getFrameByte(i)
	}
	return string(buf)
}

// ============================================================================
// 1. computeBoardSize 测试（偶数高度截断、2 列/格宽度换算与上限保护）
// ============================================================================

func TestComputeBoardSize(t *testing.T) {
	tests := []struct {
		name         string
		rows, cols   int32
		maxW, maxH   int32
		wantW, wantH int32
	}{
		{"fallback 24x80 capped by 14x14 demo limit", 24, 80, 14, 14, 14, 14},
		{"fallback 24x80 uncapped", 24, 80, 256, 128, 38, 20},
		{"odd remaining height rounds down to even", 15, 25, 256, 128, 11, 10},
		{"even remaining height unchanged", 16, 25, 256, 128, 11, 12},
		{"huge terminal clamped to MaxW and MaxH", 500, 1000, 0, 0, MaxW, MaxH},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotW, gotH := computeBoardSize(tt.rows, tt.cols, tt.maxW, tt.maxH)
			if gotW != tt.wantW || gotH != tt.wantH {
				t.Fatalf("computeBoardSize(rows=%d, cols=%d, maxW=%d, maxH=%d) = (%d, %d), want (%d, %d)",
					tt.rows, tt.cols, tt.maxW, tt.maxH, gotW, gotH, tt.wantW, tt.wantH)
			}
		})
	}
}

// ============================================================================
// 2. appendUint 测试（0、单数字、多位数、连续拼接与 uint64 极值）
// ============================================================================

func TestAppendUint(t *testing.T) {
	values := []uint64{0, 1, 9, 10, 42, 196, 1234567890, 18446744073709551615}
	pos := int32(0)
	var wantBuilder strings.Builder

	for _, v := range values {
		wantStr := strconv.FormatUint(v, 10)
		wantBuilder.WriteString(wantStr)

		nextPos := appendUint(pos, v)
		if nextPos-pos != int32(len(wantStr)) {
			t.Fatalf("appendUint(pos=%d, v=%d) returned nextPos=%d, want %d",
				pos, v, nextPos, pos+int32(len(wantStr)))
		}
		pos = nextPos
	}

	got := make([]byte, pos)
	for i := int32(0); i < pos; i++ {
		got[i] = getFrameByte(i)
	}
	if string(got) != wantBuilder.String() {
		t.Fatalf("appendUint sequence = %q, want %q", string(got), wantBuilder.String())
	}
}

// ============================================================================
// 3. buildFrame 测试（HUD、边框、实心方形蛇 '■ ' 与实心菱形食物 '◆ '）
// ============================================================================

func TestBuildFrame(t *testing.T) {
	initGame(4, 4, DefaultSeed)
	forceFood(5)
	buildFrame()

	got := readFrameString()
	if !strings.HasPrefix(got, "\x1b[HSNAKE 4x4  LEN 1/16  FOOD 0  TICK 0\x1b[K\r\n") {
		t.Fatalf("unexpected HUD header in frame:\n%q", got)
	}
	if !strings.Contains(got, "+---------+\r\n") {
		t.Fatalf("expected border '+---------+' (2*4+1 dashes), got:\n%s", got)
	}
	if !strings.Contains(got, "■ ") {
		t.Fatalf("expected solid square snake glyph '■ ' in frame, got:\n%s", got)
	}
	if !strings.Contains(got, "◆ ") {
		t.Fatalf("expected solid diamond food glyph '◆ ' in frame, got:\n%s", got)
	}
}
