package main

import (
	"strings"
	"testing"
)

// assertInvariants 校验每一拍结束后的 7 条核心状态机与环序不变量：
//  1. 1 <= length <= N；
//  2. headSlot, tailSlot 均在 [0, N) 内；
//  3. 从 tailSlot 沿环缓冲前进 length-1 步恰好到达 headSlot；
//  4. 有效蛇身槽位内无越界格、无重复格；
//  5. 占用表 occ[c] == 1 当且仅当格子 c 出现在当前有效蛇身槽位中；
//  6. 满盘（length == N）时 food == -1，未满盘时 0 <= food < N 且 occ[food] == 0；
//  7. 所有蛇身格在 Hamiltonian 环上位于前向区间 [tp, hp] 内，且从蛇尾到蛇头沿环序严格递增。
func assertInvariants(t *testing.T, step int64) {
	t.Helper()

	if length < 1 || length > gameN {
		t.Fatalf("tick %d: invalid length=%d (N=%d)", step, length, gameN)
	}
	if headSlot < 0 || headSlot >= gameN || tailSlot < 0 || tailSlot >= gameN {
		t.Fatalf("tick %d: invalid headSlot=%d tailSlot=%d (N=%d)", step, headSlot, tailSlot, gameN)
	}

	seen := make([]uint8, gameN)
	slot := tailSlot
	prevRel := int32(-1)
	tp := cyclePos[body[tailSlot]]
	hp := cyclePos[body[headSlot]]
	span := forwardDist(tp, hp)

	for i := int32(0); i < length; i++ {
		cell := body[slot]
		if cell < 0 || cell >= gameN {
			t.Fatalf("tick %d: body slot %d has out-of-range cell %d", step, slot, cell)
		}
		if seen[cell] != 0 {
			t.Fatalf("tick %d: duplicate cell %d in snake body", step, cell)
		}
		seen[cell] = 1

		rel := forwardDist(tp, cyclePos[cell])
		if rel > span {
			t.Fatalf("tick %d: body cell %d (cyclePos=%d) outside [tp=%d, hp=%d]",
				step, cell, cyclePos[cell], tp, hp)
		}
		if rel <= prevRel {
			t.Fatalf("tick %d: body cycle order not strictly increasing at index %d (rel=%d <= prev=%d)",
				step, i, rel, prevRel)
		}
		prevRel = rel

		if i < length-1 {
			slot = advanceSlot(slot)
		}
	}
	if slot != headSlot {
		t.Fatalf("tick %d: tailSlot(%d) + length(%d) - 1 = %d, want headSlot(%d)",
			step, tailSlot, length, slot, headSlot)
	}

	for c := int32(0); c < gameN; c++ {
		if occ[c] != seen[c] {
			t.Fatalf("tick %d: cell %d occ=%d != bodySeen=%d", step, c, occ[c], seen[c])
		}
	}

	if length == gameN {
		if food != -1 {
			t.Fatalf("tick %d: full board (length==N) must have food=-1, got %d", step, food)
		}
	} else {
		if food < 0 || food >= gameN {
			t.Fatalf("tick %d: invalid food=%d (N=%d)", step, food, gameN)
		}
		if occ[food] != 0 {
			t.Fatalf("tick %d: food=%d landed on occupied snake cell", step, food)
		}
	}
}

// TestRefSnakeBuildFrame 验证整帧渲染的字节布局、实心方形蛇（■）与实心菱形食物（◆）。
func TestRefSnakeBuildFrame(t *testing.T) {
	initGame(4, 4, DefaultSeed)
	forceFood(5)
	buildFrame()

	got := string(frame[:frameLen])
	if !strings.HasPrefix(got, "\x1b[HSNAKE 4x4  LEN 1/16  FOOD 0  TICK 0\x1b[K\r\n") {
		t.Fatalf("unexpected HUD header in frame:\n%q", got)
	}
	if !strings.Contains(got, "+---------+\r\n") {
		t.Fatalf("expected top/bottom border '+---------+' (2*4+1 dashes), got:\n%s", got)
	}
	if !strings.Contains(got, "■ ") {
		t.Fatalf("expected solid square snake glyph '■ ' in frame, got:\n%s", got)
	}
	if !strings.Contains(got, "◆ ") {
		t.Fatalf("expected solid diamond food glyph '◆ ' in frame, got:\n%s", got)
	}
}

// TestRefSnakeFullGameWin 验证多尺寸与固定种子下 100% 满盘通关，且每步均满足 7 条不变量。
func TestRefSnakeFullGameWin(t *testing.T) {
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
		{"large 40x20 seed 7", 40, 20, 7, 500_000},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			initGame(tc.w, tc.h, tc.seed)
			assertInvariants(t, 0)

			for status != StatusWin {
				st := tick()
				if st == StatusDead {
					t.Fatalf("snake died at tick %d (head=%d tail=%d len=%d/%d)",
						ticks, getHead(), getTail(), length, gameN)
				}
				assertInvariants(t, ticks)
				if ticks > tc.maxBudget {
					t.Fatalf("exceeded tick budget %d (len=%d/%d)", tc.maxBudget, length, gameN)
				}
			}

			if length != gameN {
				t.Fatalf("won with length=%d, want %d", length, gameN)
			}
			t.Logf("%s (%dx%d, N=%d): won in %d ticks", tc.name, gameW, gameH, gameN, ticks)
		})
	}
}
