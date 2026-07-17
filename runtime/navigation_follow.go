package runtime

import (
	"errors"

	"github.com/QTTQ/nano-master/world"
	"github.com/QTTQ/nano-master/world/navigation"
)

type moveTask struct {
	ID       uint64
	PlayerID string
	ZoneID   string
	SceneID  string
	Target   navigation.Coord
	Path     []navigation.Coord
	Index    int
}

type runtimeNavigationDriver struct {
	runtime *Runtime
	zoneID  string
	sceneID string
}

// MovePlayerTo 让玩家在当前场景内沿权威路径自动移动到目标格。
// 这里会在静态导航图上叠加当前活体占位，避免路径一开始就穿过其他角色。
func (r *Runtime) MovePlayerTo(playerID string, targetX, targetY int) error {
	playerCtx := r.gateway.Player(playerID)
	if playerCtx == nil {
		return errors.New("player not found")
	}
	if err := r.ensureSafeReviveActionUnlocked(playerID); err != nil {
		return err
	}
	zoneID, sceneID := playerCtx.Location()
	scene := r.world.Scene(zoneID, sceneID)
	if scene == nil {
		return errors.New("scene not found")
	}
	actor := scene.Actor(playerID)
	if actor == nil {
		return errors.New("player actor not found")
	}
	if !actor.Alive() {
		return errors.New("player is dead")
	}

	task, err := r.buildMoveTask(scene, playerID, zoneID, sceneID, navigation.Coord{X: targetX, Y: targetY})
	if err != nil {
		return err
	}
	if len(task.Path) <= 1 {
		r.clearMoveTask(playerID)
		return nil
	}

	r.setMoveTask(task)
	r.ensureNavigationDriver(zoneID, sceneID, scene)
	return nil
}

func (r *Runtime) buildMoveTask(scene *world.Scene, playerID, zoneID, sceneID string, target navigation.Coord) (moveTask, error) {
	if scene == nil {
		return moveTask{}, errors.New("scene not found")
	}

	grid := scene.NavigationGridWithOccupancy(playerID)
	if grid.Width <= 0 || grid.Height <= 0 {
		return moveTask{}, errors.New("scene navigation grid is not configured")
	}

	actor := scene.Actor(playerID)
	if actor == nil {
		return moveTask{}, errors.New("player actor not found")
	}
	startX, startY := actor.Position()
	delete(grid.BlockedSet, navigation.Coord{X: startX, Y: startY})
	result := navigation.NewGridNavigator().FindPath(
		grid,
		navigation.Coord{X: startX, Y: startY},
		target,
		navigation.Options{},
	)
	if !result.Found {
		return moveTask{}, errors.New(result.Reason)
	}
	return moveTask{
		PlayerID: playerID,
		ZoneID:   zoneID,
		SceneID:  sceneID,
		Target:   target,
		Path:     append([]navigation.Coord(nil), result.Path.Points...),
		Index:    1,
	}, nil
}

func (r *Runtime) rebuildMoveTask(scene *world.Scene, task moveTask) (moveTask, bool) {
	rebuilt, err := r.buildMoveTask(scene, task.PlayerID, task.ZoneID, task.SceneID, task.Target)
	if err != nil {
		return moveTask{}, false
	}
	rebuilt.ID = task.ID
	return rebuilt, true
}

func nextMoveStep(currentX, currentY int, next navigation.Coord) (int, int, bool) {
	dx := next.X - currentX
	dy := next.Y - currentY
	if (dx == 0 && dy == 0) ||
		dx < -1 || dx > 1 ||
		dy < -1 || dy > 1 ||
		(dx != 0 && dy != 0) {
		return 0, 0, false
	}
	return dx, dy, true
}

func taskNeedsReroute(scene *world.Scene, task moveTask, currentX, currentY int) bool {
	if scene == nil || task.Index >= len(task.Path) {
		return false
	}
	next := task.Path[task.Index]
	dx, dy, ok := nextMoveStep(currentX, currentY, next)
	if !ok {
		return true
	}
	grid := scene.NavigationGridWithOccupancy(task.PlayerID)
	target := navigation.Coord{X: currentX + dx, Y: currentY + dy}
	return grid.Blocked(target)
}

func (r *Runtime) setMoveTask(task moveTask) {
	r.moveTaskMu.Lock()
	defer r.moveTaskMu.Unlock()
	if task.ID == 0 {
		r.nextMoveTaskID++
		task.ID = r.nextMoveTaskID
	}
	r.moveTasks[task.PlayerID] = task
}

// replaceMoveTaskIfCurrent 只允许驱动更新自己抓取的同一代任务。
// 玩家取消、切图或副本重置后，旧快照即使继续运行也不能把已经删除的路径重新写回任务表。
func (r *Runtime) replaceMoveTaskIfCurrent(expected moveTask, updated moveTask) bool {
	r.moveTaskMu.Lock()
	defer r.moveTaskMu.Unlock()

	current, ok := r.moveTasks[expected.PlayerID]
	if !ok || current.ID != expected.ID {
		return false
	}
	updated.ID = expected.ID
	r.moveTasks[expected.PlayerID] = updated
	return true
}

func (r *Runtime) clearMoveTask(playerID string) {
	if playerID == "" {
		return
	}
	r.moveTaskMu.Lock()
	defer r.moveTaskMu.Unlock()
	delete(r.moveTasks, playerID)
}

// clearMoveTaskIfCurrent 只清理驱动当前持有的同一代任务，避免旧 Tick 误删玩家刚刚提交的新路径。
func (r *Runtime) clearMoveTaskIfCurrent(task moveTask) {
	if task.PlayerID == "" {
		return
	}
	r.moveTaskMu.Lock()
	defer r.moveTaskMu.Unlock()
	current, ok := r.moveTasks[task.PlayerID]
	if ok && current.ID == task.ID {
		delete(r.moveTasks, task.PlayerID)
	}
}

func (r *Runtime) moveTaskForPlayer(playerID string) (moveTask, bool) {
	r.moveTaskMu.Lock()
	defer r.moveTaskMu.Unlock()
	task, ok := r.moveTasks[playerID]
	return task, ok
}

// enqueueMoveTaskStepIfCurrent 在同一临界区内确认任务有效并压入下一步移动命令。
// 副本重置会先删除任务再清理场景队列；这里不能把“确认”和“入队”拆开，否则旧驱动可能在清理完成后补入过期命令。
func (r *Runtime) enqueueMoveTaskStepIfCurrent(scene *world.Scene, task moveTask, move world.MoveCommand) bool {
	if scene == nil {
		return false
	}
	r.moveTaskMu.Lock()
	defer r.moveTaskMu.Unlock()

	current, ok := r.moveTasks[task.PlayerID]
	if !ok {
		return false
	}
	if current.ID != task.ID ||
		current.PlayerID != task.PlayerID ||
		current.ZoneID != task.ZoneID ||
		current.SceneID != task.SceneID ||
		current.Target != task.Target ||
		current.Index != task.Index ||
		len(current.Path) != len(task.Path) {
		return false
	}
	for i := range current.Path {
		if current.Path[i] != task.Path[i] {
			return false
		}
	}
	return scene.EnqueueCommand(task.PlayerID, move) == nil
}

func (r *Runtime) ensureNavigationDriver(zoneID, sceneID string, scene *world.Scene) {
	if scene == nil {
		return
	}
	if _, loaded := r.sceneNavigationDrivers.LoadOrStore(scene, struct{}{}); loaded {
		return
	}
	scene.AddDriver(&runtimeNavigationDriver{
		runtime: r,
		zoneID:  zoneID,
		sceneID: sceneID,
	})
}

// Tick 推进当前场景内由 Runtime 管理的自动寻路任务。
func (d *runtimeNavigationDriver) Tick(scene *world.Scene) {
	if d == nil || d.runtime == nil || scene == nil {
		return
	}

	tasks := d.runtime.moveTasksForScene(d.zoneID, d.sceneID)
	for _, task := range tasks {
		d.runtime.advanceMoveTask(scene, task)
	}
}

func (r *Runtime) moveTasksForScene(zoneID, sceneID string) []moveTask {
	r.moveTaskMu.Lock()
	defer r.moveTaskMu.Unlock()

	tasks := make([]moveTask, 0, len(r.moveTasks))
	for _, task := range r.moveTasks {
		if task.ZoneID != zoneID || task.SceneID != sceneID {
			continue
		}
		tasks = append(tasks, task)
	}
	return tasks
}

func (r *Runtime) advanceMoveTask(scene *world.Scene, task moveTask) {
	actor := scene.Actor(task.PlayerID)
	if actor == nil || !actor.Alive() {
		r.clearMoveTaskIfCurrent(task)
		return
	}
	if task.Index >= len(task.Path) {
		r.clearMoveTaskIfCurrent(task)
		return
	}

	currentX, currentY := actor.Position()
	if currentX == task.Target.X && currentY == task.Target.Y {
		r.clearMoveTaskIfCurrent(task)
		return
	}
	if currentX == task.Path[task.Index].X && currentY == task.Path[task.Index].Y {
		expected := task
		task.Index++
		if task.Index >= len(task.Path) {
			r.clearMoveTaskIfCurrent(expected)
			return
		}
		if !r.replaceMoveTaskIfCurrent(expected, task) {
			return
		}
	}
	if taskNeedsReroute(scene, task, currentX, currentY) {
		rebuilt, ok := r.rebuildMoveTask(scene, task)
		if !ok {
			r.clearMoveTaskIfCurrent(task)
			return
		}
		if !r.replaceMoveTaskIfCurrent(task, rebuilt) {
			return
		}
		task = rebuilt
	}

	next := task.Path[task.Index]
	dx, dy, ok := nextMoveStep(currentX, currentY, next)
	if !ok {
		r.clearMoveTaskIfCurrent(task)
		return
	}
	r.enqueueMoveTaskStepIfCurrent(scene, task, world.MoveCommand{DX: dx, DY: dy})
}

func (r *Runtime) handleNavigationSceneEvent(_ string, _ string, event world.Event) {
	switch typed := event.(type) {
	case world.ActorDiedEvent:
		r.clearMoveTask(typed.ActorID)
	case world.ActorLeftEvent:
		r.clearMoveTask(typed.ActorID)
	}
}

var _ world.Driver = (*runtimeNavigationDriver)(nil)
