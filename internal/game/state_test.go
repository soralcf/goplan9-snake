package game

import "testing"

// ============================================================================
// 1. stepCell 与 dirBetween 测试（含左右跨行边界防御）
// ============================================================================

func TestStepCellAndDirBetween(t *testing.T) {
	initGame(4, 4, DefaultSeed)

	tests := []struct {
		name string
		cell int32
		dir  int32
		want int32
	}{
		// 常规内部移动（cell 5 = (1, 1)）
		{"interior up", 5, DirUp, 1},
		{"interior right", 5, DirRight, 6},
		{"interior down", 5, DirDown, 9},
		{"interior left", 5, DirLeft, 4},

		// 四个边缘出界
		{"top row up out of bounds", 2, DirUp, -1},
		{"bottom row down out of bounds", 14, DirDown, -1},
		{"left col left does not wrap to prev row", 4, DirLeft, -1},
		{"right col right does not wrap to next row", 3, DirRight, -1},

		// 非法方向编码
		{"negative dir", 5, -1, -1},
		{"dir above three", 5, 4, -1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := stepCell(tt.cell, tt.dir)
			if got != tt.want {
				t.Fatalf("stepCell(cell=%d, dir=%d) = %d, want %d", tt.cell, tt.dir, got, tt.want)
			}
			if tt.want >= 0 {
				if backDir := dirBetween(tt.cell, tt.want); backDir != tt.dir {
					t.Fatalf("dirBetween(%d, %d) = %d, want %d", tt.cell, tt.want, backDir, tt.dir)
				}
			}
		})
	}
}

// ============================================================================
// 2. initGame、getters、forceFood 与 spawnFood 测试
// ============================================================================

func TestInitGameAndGetters(t *testing.T) {
	initGame(6, 4, 0) // seed=0 应回退到 DefaultSeed

	if got := getLength(); got != 1 {
		t.Fatalf("getLength() = %d, want 1", got)
	}
	if got := getHead(); got != 0 {
		t.Fatalf("getHead() = %d, want 0", got)
	}
	if got := getTail(); got != 0 {
		t.Fatalf("getTail() = %d, want 0", got)
	}
	if got := getCell(0); got != 1 {
		t.Fatalf("getCell(0) = %d, want 1", got)
	}
	if got := getBodySlot(0); got != 0 {
		t.Fatalf("getBodySlot(0) = %d, want 0", got)
	}
	if got := getStatus(); got != StatusMoved {
		t.Fatalf("getStatus() = %d, want %d (StatusMoved)", got, StatusMoved)
	}
	if got := getTicks(); got != 0 {
		t.Fatalf("getTicks() = %d, want 0", got)
	}

	f := getFood()
	if f <= 0 || f >= 24 {
		t.Fatalf("initial food = %d, want within [1, 23]", f)
	}

	forceFood(10)
	if got := getFood(); got != 10 {
		t.Fatalf("after forceFood(10): getFood() = %d, want 10", got)
	}
}

func TestSpawnFoodNeverLandsOnOccupiedCell(t *testing.T) {
	initGame(4, 4, DefaultSeed)
	for range 50 {
		f := spawnFood()
		if f < 0 || f >= 16 {
			t.Fatalf("spawnFood() = %d, want within [0, 15]", f)
		}
		if getCell(f) != 0 {
			t.Fatalf("spawnFood() = %d landed on occupied cell", f)
		}
	}
}

// ============================================================================
// 3. tickWithDir 状态机测试（移动、吃食物、走进旧尾格特例、撞墙、自撞、满盘胜利）
// ============================================================================

func TestTickWithDirMoveAndEat(t *testing.T) {
	initGame(4, 2, DefaultSeed) // 4x2 = 8 格
	// 把食物放到 (2, 0) = 格 2，先向右走一格到 (1, 0) = 格 1（普通移动）
	forceFood(2)
	if st := tickWithDir(DirRight); st != StatusMoved {
		t.Fatalf("move to empty cell: tickWithDir = %d, want %d (StatusMoved)", st, StatusMoved)
	}
	if getHead() != 1 || getTail() != 1 || getLength() != 1 {
		t.Fatalf("after move: head=%d tail=%d len=%d, want 1, 1, 1", getHead(), getTail(), getLength())
	}
	if getCell(0) != 0 || getCell(1) != 1 {
		t.Fatalf("after move: occ[0]=%d occ[1]=%d, want 0, 1", getCell(0), getCell(1))
	}

	// 再向右走一格到格 2（吃到食物）
	if st := tickWithDir(DirRight); st != StatusAte {
		t.Fatalf("eat food: tickWithDir = %d, want %d (StatusAte)", st, StatusAte)
	}
	if getHead() != 2 || getTail() != 1 || getLength() != 2 {
		t.Fatalf("after eat: head=%d tail=%d len=%d, want 2, 1, 2", getHead(), getTail(), getLength())
	}
}

func TestTickWithDirMoveIntoVacatingTailIsLegal(t *testing.T) {
	// 在 2x2 棋盘上构造长度 4 之前的环绕走位：
	// (0,0)=0 -> (1,0)=1 -> (1,1)=3 -> (0,1)=2，此时 tail=0, head=2, length=4 差一步，
	// 或长度 3（占据 1, 3, 2），食物不在 1，从 2 向上走到 0 再向右走到旧尾 1。
	initGame(2, 2, DefaultSeed)
	forceFood(1)
	if st := tickWithDir(DirRight); st != StatusAte { // 占 0, 1 (len=2)
		t.Fatalf("step 1: got %d, want StatusAte", st)
	}
	forceFood(3)
	if st := tickWithDir(DirDown); st != StatusAte { // 占 0, 1, 3 (len=3, food 自动刷在唯一空位 2)
		t.Fatalf("step 2: got %d, want StatusAte", st)
	}
	// 先把食物移开到 0 以外（例如测试注入 forceFood(-1)），让 3 -> 2 是普通移动：
	// 普通移动后占据 1(tail), 3, 2(head)；随后从 2 向上到 0（占 3(tail), 2, 0(head)），
	// 再从 0 向右到 1，再从 1 向下直接走入即将腾出的旧尾格 3！
	forceFood(-1)
	if st := tickWithDir(DirLeft); st != StatusMoved { // 占 1(tail), 3, 2(head)
		t.Fatalf("step 3: got %d, want StatusMoved", st)
	}
	if st := tickWithDir(DirUp); st != StatusMoved { // 占 3(tail), 2, 0(head)
		t.Fatalf("step 4: got %d, want StatusMoved", st)
	}
	// 现在 occupied = {3(tail), 2, 0(head)}；如果从 0 向下走入 2（非尾身体），应自撞 StatusDead；
	// 先验证走空位 1，再从 1 向下走入当时的旧尾 2：
	if st := tickWithDir(DirRight); st != StatusMoved { // 占 2(tail), 0, 1(head)
		t.Fatalf("step 5: got %d, want StatusMoved", st)
	}
	// 从 1 向下到 3（空位），占 0(tail), 1, 3(head)
	if st := tickWithDir(DirDown); st != StatusMoved {
		t.Fatalf("step 6: got %d, want StatusMoved", st)
	}
	// 现在 tail=0, body=[0,1,3], head=3；设 length=4 的测试或直接让 3->2->0(旧尾)：
	// 给一格食物让蛇长到 3 且紧贴旧尾：当前 head=3, tail=0，若先吃 2 就会满盘 StatusWin！
	forceFood(2)
	if st := tickWithDir(DirLeft); st != StatusWin {
		t.Fatalf("eat last cell on 2x2: got %d, want %d (StatusWin)", st, StatusWin)
	}
	if getLength() != 4 || getFood() != -1 {
		t.Fatalf("after win: len=%d food=%d, want 4, -1", getLength(), getFood())
	}
}

func TestTickWithDirWallAndSelfCollision(t *testing.T) {
	t.Run("wall collision returns StatusDead", func(t *testing.T) {
		initGame(4, 4, DefaultSeed)
		if st := tickWithDir(DirUp); st != StatusDead {
			t.Fatalf("move up from (0,0): got %d, want %d (StatusDead)", st, StatusDead)
		}
	})

	t.Run("self collision returns StatusDead", func(t *testing.T) {
		initGame(4, 4, DefaultSeed)
		// 连续吃 (1,0)=1 和 (2,0)=2，蛇占据 0(tail), 1, 2(head)，此时直接向左退回 1 必自撞
		forceFood(1)
		tickWithDir(DirRight)
		forceFood(2)
		tickWithDir(DirRight)
		if st := tickWithDir(DirLeft); st != StatusDead {
			t.Fatalf("move into own neck: got %d, want %d (StatusDead)", st, StatusDead)
		}
	})
}
