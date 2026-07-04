package navigation

// GridNavigator 实现第一版基于格子的权威寻路。
// 它先只支持稳定的 4 向 A*，让运行时尽快具备可测试的 MoveTo 能力。
type GridNavigator struct{}

type gridNode struct {
	coord Coord
	g     int
	f     int
}

// NewGridNavigator 创建一个格子寻路器。
func NewGridNavigator() *GridNavigator {
	return &GridNavigator{}
}

// FindPath 在给定格子图上查询从起点到终点的路径。
func (n *GridNavigator) FindPath(grid GridMap, start, goal Coord, opts Options) Result {
	if !grid.InBounds(start) || !grid.InBounds(goal) {
		return Result{Reason: "start_or_goal_out_of_bounds"}
	}
	if grid.Blocked(start) || grid.Blocked(goal) {
		return Result{Reason: "start_or_goal_blocked"}
	}
	if start == goal {
		return Result{
			Found: true,
			Path:  Path{Points: []Coord{start}},
		}
	}

	open := []gridNode{{
		coord: start,
		g:     0,
		f:     manhattan(start, goal),
	}}
	cameFrom := map[Coord]Coord{}
	gScore := map[Coord]int{start: 0}
	closed := map[Coord]struct{}{}

	for len(open) > 0 {
		currentIndex := bestOpenIndex(open)
		current := open[currentIndex]
		open = append(open[:currentIndex], open[currentIndex+1:]...)

		if current.coord == goal {
			return Result{
				Found: true,
				Path: Path{
					Points: rebuildPath(cameFrom, current.coord),
				},
			}
		}
		closed[current.coord] = struct{}{}

		for _, next := range neighbors4(current.coord, opts) {
			if !grid.InBounds(next) || grid.Blocked(next) {
				continue
			}
			if _, seen := closed[next]; seen {
				continue
			}

			candidateG := current.g + 1
			bestKnown, seen := gScore[next]
			if seen && candidateG >= bestKnown {
				continue
			}

			cameFrom[next] = current.coord
			gScore[next] = candidateG
			nextNode := gridNode{
				coord: next,
				g:     candidateG,
				f:     candidateG + manhattan(next, goal),
			}
			upsertOpen(&open, nextNode)
		}
	}

	return Result{Reason: "goal_unreachable"}
}

func neighbors4(current Coord, opts Options) []Coord {
	neighbors := []Coord{
		{X: current.X + 1, Y: current.Y},
		{X: current.X - 1, Y: current.Y},
		{X: current.X, Y: current.Y + 1},
		{X: current.X, Y: current.Y - 1},
	}
	if !opts.AllowDiagonal {
		return neighbors
	}
	return append(neighbors,
		Coord{X: current.X + 1, Y: current.Y + 1},
		Coord{X: current.X + 1, Y: current.Y - 1},
		Coord{X: current.X - 1, Y: current.Y + 1},
		Coord{X: current.X - 1, Y: current.Y - 1},
	)
}

func bestOpenIndex(open []gridNode) int {
	best := 0
	for i := 1; i < len(open); i++ {
		if open[i].f < open[best].f {
			best = i
			continue
		}
		if open[i].f == open[best].f && open[i].g > open[best].g {
			best = i
			continue
		}
		if open[i].f == open[best].f && open[i].g == open[best].g {
			if open[i].coord.X < open[best].coord.X || (open[i].coord.X == open[best].coord.X && open[i].coord.Y < open[best].coord.Y) {
				best = i
			}
		}
	}
	return best
}

func upsertOpen(open *[]gridNode, candidate gridNode) {
	for i := range *open {
		if (*open)[i].coord == candidate.coord {
			(*open)[i] = candidate
			return
		}
	}
	*open = append(*open, candidate)
}

func rebuildPath(cameFrom map[Coord]Coord, current Coord) []Coord {
	path := []Coord{current}
	for {
		prev, ok := cameFrom[current]
		if !ok {
			break
		}
		path = append(path, prev)
		current = prev
	}
	for left, right := 0, len(path)-1; left < right; left, right = left+1, right-1 {
		path[left], path[right] = path[right], path[left]
	}
	return path
}

func manhattan(a, b Coord) int {
	return abs(a.X-b.X) + abs(a.Y-b.Y)
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
