package swarm

import "errors"

var (
	errEmptyGroupID        = errors.New("swarm: group id is required")
	errInvalidUnitCount    = errors.New("swarm: unit count must be greater than zero")
	errInvalidUnitMaxHP    = errors.New("swarm: unit max hp must be greater than zero")
	errInvalidAttackDamage = errors.New("swarm: attack damage must not be negative")
	errInvalidTargetMode   = errors.New("swarm: target mode is invalid")
	errInvalidBehavior     = errors.New("swarm: behavior config is invalid")
	errEmptySpawnPoints    = errors.New("swarm: spawn points are required")
	errInvalidSnapshot     = errors.New("swarm: snapshot is invalid")
)

type unitState struct {
	hp         int
	alive      bool
	spawnPoint Point
}

// Group 表示一个纯内存怪群模型。
// 它只维护怪物单位的组成与受伤结果，不负责仇恨、寻路和事件派发。
type Group struct {
	groupID       string
	unitMaxHP     int
	attackDamage  int
	targetMode    TargetMode
	behavior      BehaviorConfig
	spawnPoints   []Point
	units         []unitState
	behaviorState BehaviorState
}

// NewGroup 根据配置创建怪群初始状态。
// 每个单位共享同一套基础血量和攻击配置，出生点不足时按顺序循环复用。
func NewGroup(cfg Config) (*Group, error) {
	if err := validateConfig(cfg); err != nil {
		return nil, err
	}

	spawnPoints := clonePoints(cfg.SpawnPoints)
	units := make([]unitState, cfg.UnitCount)
	for i := range units {
		units[i] = unitState{
			hp:         cfg.UnitMaxHP,
			alive:      true,
			spawnPoint: spawnPoints[i%len(spawnPoints)],
		}
	}

	return &Group{
		groupID:      cfg.GroupID,
		unitMaxHP:    cfg.UnitMaxHP,
		attackDamage: cfg.AttackDamage,
		targetMode:   cfg.TargetMode,
		behavior:     cfg.Behavior,
		spawnPoints:  spawnPoints,
		units:        units,
	}, nil
}

// RestoreGroup 从快照重建怪群状态。
// 这里要求快照自洽，避免把损坏的持久化数据带回运行时。
func RestoreGroup(snapshot GroupSnapshot) (*Group, error) {
	if snapshot.GroupID == "" {
		return nil, errEmptyGroupID
	}
	if snapshot.UnitMaxHP <= 0 {
		return nil, errInvalidUnitMaxHP
	}
	if snapshot.AttackDamage < 0 {
		return nil, errInvalidAttackDamage
	}
	if !snapshot.TargetMode.Valid() {
		return nil, errInvalidTargetMode
	}
	if !validateBehaviorConfig(snapshot.Behavior) {
		return nil, errInvalidBehavior
	}
	if snapshot.TotalCount <= 0 || len(snapshot.Units) != snapshot.TotalCount {
		return nil, errInvalidSnapshot
	}
	if len(snapshot.SpawnPoints) == 0 {
		return nil, errEmptySpawnPoints
	}

	units := make([]unitState, len(snapshot.Units))
	aliveCount := 0
	for i, unit := range snapshot.Units {
		if unit.Alive {
			if unit.HP <= 0 || unit.HP > snapshot.UnitMaxHP {
				return nil, errInvalidSnapshot
			}
			aliveCount++
		} else if unit.HP != 0 {
			return nil, errInvalidSnapshot
		}
		units[i] = unitState{
			hp:         unit.HP,
			alive:      unit.Alive,
			spawnPoint: unit.SpawnPoint,
		}
	}
	if aliveCount != snapshot.AliveCount {
		return nil, errInvalidSnapshot
	}
	if !validateBehaviorState(snapshot.BehaviorState, aliveCount) {
		return nil, errInvalidSnapshot
	}

	return &Group{
		groupID:       snapshot.GroupID,
		unitMaxHP:     snapshot.UnitMaxHP,
		attackDamage:  snapshot.AttackDamage,
		targetMode:    snapshot.TargetMode,
		behavior:      snapshot.Behavior,
		spawnPoints:   clonePoints(snapshot.SpawnPoints),
		units:         units,
		behaviorState: snapshot.BehaviorState,
	}, nil
}

// ApplyDamage 按单位顺序把伤害分配到怪群身上。
// 这里采用稳定顺序结算，保证测试、快照和恢复过程都有确定结果。
func (g *Group) ApplyDamage(amount int) DamageResult {
	if g == nil {
		return DamageResult{}
	}
	if amount <= 0 {
		return DamageResult{RemainingAlive: g.aliveCount()}
	}

	result := DamageResult{}
	for i := range g.units {
		if amount <= 0 {
			break
		}
		unit := &g.units[i]
		if !unit.alive {
			continue
		}
		if amount >= unit.hp {
			amount -= unit.hp
			unit.hp = 0
			unit.alive = false
			result.Killed++
			continue
		}
		unit.hp -= amount
		amount = 0
	}
	result.RemainingAlive = g.aliveCount()
	if result.RemainingAlive == 0 {
		g.behaviorState = BehaviorState{}
	}
	return result
}

// Snapshot 返回怪群当前的稳定副本。
// 这里显式复制切片，避免外部持有后反向污染 Group 内部状态。
func (g *Group) Snapshot() GroupSnapshot {
	if g == nil {
		return GroupSnapshot{}
	}

	units := make([]UnitSnapshot, len(g.units))
	aliveCount := 0
	for i, unit := range g.units {
		if unit.alive {
			aliveCount++
		}
		units[i] = UnitSnapshot{
			HP:         unit.hp,
			Alive:      unit.alive,
			SpawnPoint: unit.spawnPoint,
		}
	}
	return GroupSnapshot{
		GroupID:       g.groupID,
		UnitMaxHP:     g.unitMaxHP,
		AttackDamage:  g.attackDamage,
		TargetMode:    g.targetMode,
		Behavior:      g.behavior,
		SpawnPoints:   clonePoints(g.spawnPoints),
		AliveCount:    aliveCount,
		TotalCount:    len(g.units),
		Units:         units,
		BehaviorState: sanitizeBehaviorState(g.behaviorState, aliveCount),
	}
}

// SyncSummary 返回怪群对外同步所需的最小摘要。
// 它与 Snapshot 的区别是不构造单位明细：观察者同步只消费存活数、行为态和刷新点，
// 在怪潮场景里按群复制一份用不到的 Units 属于纯浪费。
func (g *Group) SyncSummary() SyncSummary {
	if g == nil {
		return SyncSummary{}
	}

	aliveCount := g.aliveCount()
	return SyncSummary{
		GroupID:       g.groupID,
		SpawnPoints:   clonePoints(g.spawnPoints),
		AliveCount:    aliveCount,
		TotalCount:    len(g.units),
		Behavior:      g.behavior,
		BehaviorState: sanitizeBehaviorState(g.behaviorState, aliveCount),
	}
}

func validateConfig(cfg Config) error {
	if cfg.GroupID == "" {
		return errEmptyGroupID
	}
	if cfg.UnitCount <= 0 {
		return errInvalidUnitCount
	}
	if cfg.UnitMaxHP <= 0 {
		return errInvalidUnitMaxHP
	}
	if cfg.AttackDamage < 0 {
		return errInvalidAttackDamage
	}
	if len(cfg.SpawnPoints) == 0 {
		return errEmptySpawnPoints
	}
	if !cfg.TargetMode.Valid() {
		return errInvalidTargetMode
	}
	if !validateBehaviorConfig(cfg.Behavior) {
		return errInvalidBehavior
	}
	return nil
}

func clonePoints(points []Point) []Point {
	if len(points) == 0 {
		return nil
	}
	cloned := make([]Point, len(points))
	copy(cloned, points)
	return cloned
}

func (g *Group) aliveCount() int {
	alive := 0
	for _, unit := range g.units {
		if unit.alive {
			alive++
		}
	}
	return alive
}
