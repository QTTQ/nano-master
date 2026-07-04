package navigation

// Coord 表示导航网格中的一个整数坐标点。
// 第一版导航直接复用当前场景的整数坐标模型，避免过早引入连续坐标复杂度。
type Coord struct {
	X int
	Y int
}

// Path 表示一次寻路命中的离散路径点序列。
// 点序列包含起点和终点，供运行时逐 Tick 推进时直接复用。
type Path struct {
	Points []Coord
}

// Options 描述一次寻路查询的可选行为。
// 当前只保留最小开关，为后续扩展 8 向移动和不同代价策略留接口。
type Options struct {
	AllowDiagonal bool
}

// Result 表示一次寻路查询的结果。
// 未命中时会返回明确原因，方便上层区分不可达与输入非法。
type Result struct {
	Found  bool
	Path   Path
	Reason string
}

// Navigator 定义统一的导航查询接口。
// 运行时和不同场景地图实现都通过它拿到权威路径，而不是直接耦合某一种图结构。
type Navigator interface {
	FindPath(grid GridMap, start, goal Coord, opts Options) Result
}

// GridMap 表示第一版格子/瓦片导航数据。
// 它只承载宽高和阻挡格集合，刻意保持简单，便于先接通后端权威寻路主路径。
type GridMap struct {
	Width       int
	Height      int
	BlockedSet  map[Coord]struct{}
}

// NewGridMap 创建一份最小格子导航图。
func NewGridMap(width, height int, blocked []Coord) GridMap {
	set := make(map[Coord]struct{}, len(blocked))
	for _, cell := range blocked {
		set[cell] = struct{}{}
	}
	return GridMap{
		Width:      width,
		Height:     height,
		BlockedSet: set,
	}
}

// Clone 返回一份独立副本，避免外部直接持有内部可变阻挡集。
func (g GridMap) Clone() GridMap {
	cloned := make(map[Coord]struct{}, len(g.BlockedSet))
	for cell := range g.BlockedSet {
		cloned[cell] = struct{}{}
	}
	return GridMap{
		Width:      g.Width,
		Height:     g.Height,
		BlockedSet: cloned,
	}
}

// InBounds 判断给定坐标是否仍在地图边界内。
func (g GridMap) InBounds(coord Coord) bool {
	return coord.X >= 0 && coord.Y >= 0 && coord.X < g.Width && coord.Y < g.Height
}

// Blocked 判断给定坐标是否为阻挡格。
func (g GridMap) Blocked(coord Coord) bool {
	_, ok := g.BlockedSet[coord]
	return ok
}
