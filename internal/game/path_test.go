package game

import "testing"

// ============================================================================
// 1. Hamiltonian 环性质测试（全覆盖、每步相邻、首尾闭合、pos 与 next 互逆）
// ============================================================================

func TestBuildCycle(t *testing.T) {
	sizes := []struct {
		name string
		w, h int32
	}{
		{"minimal 2x2", 2, 2},
		{"small 4x4", 4, 4},
		{"rectangular 6x4", 6, 4},
		{"demo 14x14", 14, 14},
		{"large 40x20", 40, 20},
	}

	for _, sz := range sizes {
		t.Run(sz.name, func(t *testing.T) {
			initGame(sz.w, sz.h, DefaultSeed)
			n := sz.w * sz.h
			visited := make([]bool, n)

			cur := int32(0)
			for step := int32(0); step < n; step++ {
				if cur < 0 || cur >= n {
					t.Fatalf("step %d: cell %d out of range [0, %d)", step, cur, n)
				}
				if visited[cur] {
					t.Fatalf("step %d: cell %d visited twice before full cycle", step, cur)
				}
				visited[cur] = true

				if gotPos := getCyclePos(cur); gotPos != step {
					t.Fatalf("cell %d: getCyclePos = %d, want %d", cur, gotPos, step)
				}

				next := getCycleNext(cur)
				if dirBetween(cur, next) < 0 {
					t.Fatalf("step %d: cell %d and cycleNext %d are not grid neighbors", step, cur, next)
				}
				cur = next
			}

			if cur != 0 {
				t.Fatalf("after %d steps: cycle ended at %d, want 0 (closed cycle)", n, cur)
			}
		})
	}
}

// ============================================================================
// 2. forwardDist 测试
// ============================================================================

func TestForwardDist(t *testing.T) {
	initGame(4, 4, DefaultSeed) // N = 16

	tests := []struct {
		name string
		a, b int32
		want int32
	}{
		{"same position is zero", 5, 5, 0},
		{"direct successor is one", 5, 6, 1},
		{"forward without wrap", 2, 10, 8},
		{"wrap around cycle end", 14, 2, 4},
		{"last to first wraps to one", 15, 0, 1},
		{"first to last is n minus one", 0, 15, 15},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := forwardDist(tt.a, tt.b); got != tt.want {
				t.Fatalf("forwardDist(%d, %d) = %d, want %d (N=16)", tt.a, tt.b, got, tt.want)
			}
		})
	}
}

// ============================================================================
// 3. 安全窗口 BFS 与混合策略无头满盘通关 + 7 条不变量验证
// ============================================================================

func assertGameInvariants(t *testing.T, w, h int32, step int64) {
	t.Helper()
	n := w * h

	l := getLength()
	if l < 1 || l > n {
		t.Fatalf("tick %d: invalid length=%d (N=%d)", step, l, n)
	}

	head := getHead()
	tail := getTail()
	if head < 0 || head >= n || tail < 0 || tail >= n {
		t.Fatalf("tick %d: invalid head=%d tail=%d (N=%d)", step, head, tail, n)
	}

	// 统计 occ 位图中为 1 的格数必须恰好等于 length，且 head 与 tail 均为占用态
	occCount := int32(0)
	for c := int32(0); c < n; c++ {
		v := getCell(c)
		if v != 0 && v != 1 {
			t.Fatalf("tick %d: occ[%d] = %d, want 0 or 1", step, c, v)
		}
		occCount += int32(v)
	}
	if occCount != l {
		t.Fatalf("tick %d: occupied cell count = %d, want length=%d", step, occCount, l)
	}
	if getCell(head) != 1 || getCell(tail) != 1 {
		t.Fatalf("tick %d: head(%d) or tail(%d) not marked occupied", step, head, tail)
	}

	// 验证所有占用的蛇身格都在环序区间 [tp, hp] 内
	tp := getCyclePos(tail)
	hp := getCyclePos(head)
	span := forwardDist(tp, hp)
	for c := int32(0); c < n; c++ {
		if getCell(c) != 0 {
			rel := forwardDist(tp, getCyclePos(c))
			if rel > span {
				t.Fatalf("tick %d: occupied cell %d (pos=%d) outside cycle span [tp=%d, hp=%d]",
					step, c, getCyclePos(c), tp, hp)
			}
		}
	}

	f := getFood()
	if l == n {
		if f != -1 {
			t.Fatalf("tick %d: full board must have food=-1, got %d", step, f)
		}
	} else {
		if f < 0 || f >= n || getCell(f) != 0 {
			t.Fatalf("tick %d: invalid food=%d (occ=%d)", step, f, getCell(max(0, f)))
		}
	}
}

func TestFullGameWinAndInvariants(t *testing.T) {
	cases := []struct {
		name      string
		w, h      int32
		seed      uint64
		maxBudget int64
	}{
		{"small 6x4 seed 1", 6, 4, 1, 2000},
		{"medium 8x6 default seed", 8, 6, DefaultSeed, 5000},
		{"square 14x14 default seed", 14, 14, DefaultSeed, 40_000},
		{"standard 16x12 seed 42", 16, 12, 42, 40_000},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			initGame(tc.w, tc.h, tc.seed)
			assertGameInvariants(t, tc.w, tc.h, 0)

			for getStatus() != StatusWin {
				st := tick()
				if st == StatusDead {
					t.Fatalf("snake died at tick %d (head=%d tail=%d len=%d/%d)",
						getTicks(), getHead(), getTail(), getLength(), tc.w*tc.h)
				}
				assertGameInvariants(t, tc.w, tc.h, getTicks())
				if getTicks() > tc.maxBudget {
					t.Fatalf("exceeded tick budget %d (len=%d/%d)", tc.maxBudget, getLength(), tc.w*tc.h)
				}
			}

			if got := getLength(); got != tc.w*tc.h {
				t.Fatalf("won with length=%d, want %d", got, tc.w*tc.h)
			}
		})
	}
}
