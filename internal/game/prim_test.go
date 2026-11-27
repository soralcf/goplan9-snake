package game

import (
	"bytes"
	"math"
	"math/rand/v2"
	"testing"
)

// ============================================================================
// 1. cellIndex 测试
// ============================================================================

func TestCellIndex(t *testing.T) {
	tests := []struct {
		name    string
		x, y, w int32
		want    int32
	}{
		{"origin", 0, 0, 14, 0},
		{"first row offset", 5, 0, 14, 5},
		{"first col second row", 0, 1, 14, 14},
		{"interior cell", 3, 2, 14, 31},
		{"bottom right of 14x14", 13, 13, 14, 195},
		{"max board bottom right 256x128", 255, 127, 256, 32767},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := cellIndex(tt.x, tt.y, tt.w); got != tt.want {
				t.Fatalf("cellIndex(%d, %d, %d) = %d, want %d", tt.x, tt.y, tt.w, got, tt.want)
			}
		})
	}
}

func TestCellIndexRandom(t *testing.T) {
	rnd := rand.New(rand.NewPCG(0x5eed, 0x5eed))
	for range 10_000 {
		w := int32(2 + rnd.IntN(MaxW-1))
		h := int32(2 + rnd.IntN(MaxH-1))
		x := int32(rnd.IntN(int(w)))
		y := int32(rnd.IntN(int(h)))
		want := y*w + x
		if got := cellIndex(x, y, w); got != want {
			t.Fatalf("cellIndex(%d, %d, %d) = %d, want %d", x, y, w, got, want)
		}
	}
}

// ============================================================================
// 2. advanceSlot 测试
// ============================================================================

func TestAdvanceSlot(t *testing.T) {
	tests := []struct {
		name    string
		slot, n int32
		want    int32
	}{
		{"zero to one", 0, 16, 1},
		{"middle slot", 7, 16, 8},
		{"wrap at last slot", 15, 16, 0},
		{"single cell board wraps to zero", 0, 1, 0},
		{"max cells wrap", MaxCells - 1, MaxCells, 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := advanceSlot(tt.slot, tt.n); got != tt.want {
				t.Fatalf("advanceSlot(%d, %d) = %d, want %d", tt.slot, tt.n, got, tt.want)
			}
		})
	}
}

// ============================================================================
// 3. xorshift64 测试
// ============================================================================

func wantXorshift64(x uint64) uint64 {
	x ^= x << 13
	x ^= x >> 7
	x ^= x << 17
	return x
}

func TestXorshift64(t *testing.T) {
	tests := []struct {
		name  string
		state uint64
		want  uint64
	}{
		{"zero absorbing state", 0, 0},
		{"seed one", 1, 0x0000000040042021},
		{"default seed", DefaultSeed, wantXorshift64(DefaultSeed)},
		{"high bit set tests unsigned LSR", 1 << 63, wantXorshift64(1 << 63)},
		{"all ones", math.MaxUint64, wantXorshift64(math.MaxUint64)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := xorshift64(tt.state); got != tt.want {
				t.Fatalf("xorshift64(%#x) = %#x, want %#x", tt.state, got, tt.want)
			}
		})
	}
}

func TestXorshift64Sequence(t *testing.T) {
	gotState := DefaultSeed
	wantState := DefaultSeed
	for step := range 5000 {
		gotState = xorshift64(gotState)
		wantState = wantXorshift64(wantState)
		if gotState != wantState {
			t.Fatalf("step %d: xorshift64 = %#x, want %#x", step, gotState, wantState)
		}
	}
}

// ============================================================================
// 4. fillByte 测试
// ============================================================================

const testFillSentinel = 0xA5

func TestFillByte(t *testing.T) {
	tests := []struct {
		name string
		size int32
		n    int32
		v    byte
	}{
		{"full buffer zero", 8, 8, 0x00},
		{"full buffer dash", 16, 16, '-'},
		{"single byte", 4, 1, 0x42},
		{"prefix only preserves tail", 8, 3, 0x7E},
		{"zero n writes nothing", 8, 0, 0xFF},
		{"negative n writes nothing", 8, -1, 0xFF},
		{"min int32 writes nothing", 8, math.MinInt32, 0xFF},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			buf := bytes.Repeat([]byte{testFillSentinel}, int(tt.size))
			fillByte(&buf[0], tt.n, tt.v)

			want := bytes.Repeat([]byte{testFillSentinel}, int(tt.size))
			for i := int32(0); i < tt.n; i++ {
				want[i] = tt.v
			}
			if !bytes.Equal(buf, want) {
				t.Fatalf("fillByte(size=%d, n=%d, v=%#x):\ngot  % x\nwant % x",
					tt.size, tt.n, tt.v, buf, want)
			}
		})
	}
}

func TestFillByteNilAndBounds(t *testing.T) {
	t.Run("nil pointer with non positive length is safe", func(t *testing.T) {
		for _, n := range []int32{0, -1, math.MinInt32} {
			fillByte(nil, n, 0xFF)
		}
	})

	t.Run("slice middle does not touch prefix or suffix", func(t *testing.T) {
		buf := bytes.Repeat([]byte{testFillSentinel}, 20)
		fillByte(&buf[4], 10, '-')
		for i, b := range buf {
			want := byte(testFillSentinel)
			if i >= 4 && i < 14 {
				want = '-'
			}
			if b != want {
				t.Fatalf("byte[%d] = %#x, want %#x", i, b, want)
			}
		}
	})
}
