package world

import "github.com/QTTQ/nano-master/world/navigation"

// NavigationChaseDriverConfig 描述一个通用追击驱动的最小配置。
// 它面向“怪物按仇恨或最近目标自动贴近”的常见 MMO 场景，先只覆盖 4 向格子移动。
type NavigationChaseDriverConfig struct {
	OwnerKind              ActorKind
	TargetKind             ActorKind
	MaxDistance            int
	LeashDistance          int
	ReturnToSpawn          bool
	ClearThreatOnDisengage bool
}

// NavigationChaseDriver 根据场景导航图驱动一类 Actor 自动追击目标。
// 它优先追击最高仇恨目标，找不到仇恨时再回退到最近目标，让业务层不必在每个 Demo 或玩法里重复写寻路追击逻辑。
type NavigationChaseDriver struct {
	ownerKind              ActorKind
	targetKind             ActorKind
	maxDistance            int
	leashDistance          int
	returnToSpawn          bool
	clearThreatOnDisengage bool
	navigator              navigation.Navigator
	disengaging            map[string]struct{}
}

// NewNavigationChaseDriver 创建一个基于导航图的通用追击驱动。
func NewNavigationChaseDriver(cfg NavigationChaseDriverConfig) *NavigationChaseDriver {
	if cfg.OwnerKind == "" {
		cfg.OwnerKind = ActorKindMonster
	}
	if cfg.TargetKind == "" {
		cfg.TargetKind = ActorKindPlayer
	}
	return &NavigationChaseDriver{
		ownerKind:              cfg.OwnerKind,
		targetKind:             cfg.TargetKind,
		maxDistance:            cfg.MaxDistance,
		leashDistance:          cfg.LeashDistance,
		returnToSpawn:          cfg.ReturnToSpawn,
		clearThreatOnDisengage: cfg.ClearThreatOnDisengage,
		navigator:              navigation.NewGridNavigator(),
		disengaging:            map[string]struct{}{},
	}
}

// Tick 在每个场景 Tick 中为符合条件的存活 Actor 计算下一步追击位移。
func (d *NavigationChaseDriver) Tick(scene *Scene) {
	if d == nil || scene == nil {
		return
	}
	if d.disengaging == nil {
		d.disengaging = map[string]struct{}{}
	}

	snapshot := scene.Snapshot()
	activeOwners := make(map[string]struct{}, len(snapshot.Actors))
	for _, actor := range snapshot.Actors {
		if actor.Kind != d.ownerKind || !actor.Alive {
			continue
		}
		activeOwners[actor.ActorID] = struct{}{}
		chaser := scene.Actor(actor.ActorID)
		if chaser == nil || !chaser.Alive() {
			continue
		}
		if d.isDisengaging(chaser.ID()) {
			d.tickDisengaging(scene, chaser)
			continue
		}

		target := scene.FindHighestThreatActor(chaser.ID(), d.targetKind, d.maxDistance)
		if target == nil {
			target = scene.FindNearestActor(chaser.ID(), d.targetKind, d.maxDistance)
		}
		if d.shouldDisengage(chaser, target) {
			d.beginDisengage(scene, chaser)
			d.tickDisengaging(scene, chaser)
			continue
		}
		if target == nil || !target.Alive() {
			continue
		}

		dx, dy, ok := d.nextStep(scene, chaser, target)
		if !ok {
			continue
		}
		_ = scene.EnqueueCommand(chaser.ID(), MoveCommand{DX: dx, DY: dy})
	}
	d.cleanupDisengaging(activeOwners)
}

func (d *NavigationChaseDriver) nextStep(scene *Scene, chaser, target *SceneActor) (int, int, bool) {
	if scene == nil || chaser == nil || target == nil {
		return 0, 0, false
	}
	cx, cy := chaser.Position()
	tx, ty := target.Position()
	if abs(tx-cx)+abs(ty-cy) <= 1 {
		return 0, 0, false
	}

	grid := scene.NavigationGridWithOccupancy(chaser.ID())
	if grid.Width <= 0 || grid.Height <= 0 {
		return directChaseStep(cx, cy, tx, ty)
	}
	delete(grid.BlockedSet, navigation.Coord{X: cx, Y: cy})

	navigator := d.navigator
	if navigator == nil {
		navigator = navigation.NewGridNavigator()
		d.navigator = navigator
	}

	start := navigation.Coord{X: cx, Y: cy}
	bestPath := []navigation.Coord(nil)
	for _, candidate := range []navigation.Coord{
		{X: tx + 1, Y: ty},
		{X: tx - 1, Y: ty},
		{X: tx, Y: ty + 1},
		{X: tx, Y: ty - 1},
	} {
		if !grid.InBounds(candidate) || grid.Blocked(candidate) {
			continue
		}
		result := navigator.FindPath(grid, start, candidate, navigation.Options{})
		if !result.Found || len(result.Path.Points) < 2 {
			continue
		}
		if len(bestPath) == 0 || len(result.Path.Points) < len(bestPath) {
			bestPath = append([]navigation.Coord(nil), result.Path.Points...)
		}
	}
	if len(bestPath) < 2 {
		return 0, 0, false
	}

	step := bestPath[1]
	return step.X - cx, step.Y - cy, true
}

func (d *NavigationChaseDriver) nextStepToSpawn(scene *Scene, chaser *SceneActor) (int, int, bool) {
	if scene == nil || chaser == nil {
		return 0, 0, false
	}
	cx, cy := chaser.Position()
	spawnX, spawnY := chaser.SpawnPosition()
	if cx == spawnX && cy == spawnY {
		return 0, 0, false
	}

	grid := scene.NavigationGridWithOccupancy(chaser.ID())
	if grid.Width <= 0 || grid.Height <= 0 {
		return directChaseStep(cx, cy, spawnX, spawnY)
	}
	delete(grid.BlockedSet, navigation.Coord{X: cx, Y: cy})

	navigator := d.navigator
	if navigator == nil {
		navigator = navigation.NewGridNavigator()
		d.navigator = navigator
	}

	start := navigation.Coord{X: cx, Y: cy}
	bestPath := []navigation.Coord(nil)
	for _, candidate := range []navigation.Coord{
		{X: spawnX, Y: spawnY},
		{X: spawnX + 1, Y: spawnY},
		{X: spawnX - 1, Y: spawnY},
		{X: spawnX, Y: spawnY + 1},
		{X: spawnX, Y: spawnY - 1},
	} {
		if !grid.InBounds(candidate) || grid.Blocked(candidate) {
			continue
		}
		result := navigator.FindPath(grid, start, candidate, navigation.Options{})
		if !result.Found || len(result.Path.Points) < 2 {
			continue
		}
		if len(bestPath) == 0 || len(result.Path.Points) < len(bestPath) {
			bestPath = append([]navigation.Coord(nil), result.Path.Points...)
		}
	}
	if len(bestPath) < 2 {
		return 0, 0, false
	}

	step := bestPath[1]
	return step.X - cx, step.Y - cy, true
}

func (d *NavigationChaseDriver) shouldDisengage(chaser, target *SceneActor) bool {
	if d == nil || chaser == nil || !d.returnToSpawn {
		return false
	}
	cx, cy := chaser.Position()
	spawnX, spawnY := chaser.SpawnPosition()
	if target == nil || !target.Alive() {
		return cx != spawnX || cy != spawnY
	}
	if d.leashDistance <= 0 {
		return false
	}
	tx, ty := target.Position()
	return abs(tx-spawnX)+abs(ty-spawnY) > d.leashDistance || abs(cx-spawnX)+abs(cy-spawnY) > d.leashDistance
}

func (d *NavigationChaseDriver) beginDisengage(scene *Scene, chaser *SceneActor) {
	if d == nil || chaser == nil {
		return
	}
	if d.clearThreatOnDisengage && scene != nil {
		scene.ClearThreat(chaser.ID())
	}
	d.disengaging[chaser.ID()] = struct{}{}
}

func (d *NavigationChaseDriver) tickDisengaging(scene *Scene, chaser *SceneActor) {
	if d == nil || scene == nil || chaser == nil {
		return
	}
	cx, cy := chaser.Position()
	spawnX, spawnY := chaser.SpawnPosition()
	if cx == spawnX && cy == spawnY {
		delete(d.disengaging, chaser.ID())
		return
	}
	dx, dy, ok := d.nextStepToSpawn(scene, chaser)
	if !ok {
		delete(d.disengaging, chaser.ID())
		return
	}
	_ = scene.EnqueueCommand(chaser.ID(), MoveCommand{DX: dx, DY: dy})
}

func (d *NavigationChaseDriver) isDisengaging(actorID string) bool {
	if d == nil || actorID == "" {
		return false
	}
	_, ok := d.disengaging[actorID]
	return ok
}

func (d *NavigationChaseDriver) cleanupDisengaging(activeOwners map[string]struct{}) {
	if d == nil {
		return
	}
	for actorID := range d.disengaging {
		if _, ok := activeOwners[actorID]; ok {
			continue
		}
		delete(d.disengaging, actorID)
	}
}

func directChaseStep(currentX, currentY, targetX, targetY int) (int, int, bool) {
	switch {
	case targetX > currentX:
		return 1, 0, true
	case targetX < currentX:
		return -1, 0, true
	case targetY > currentY:
		return 0, 1, true
	case targetY < currentY:
		return 0, -1, true
	default:
		return 0, 0, false
	}
}

var _ Driver = (*NavigationChaseDriver)(nil)
