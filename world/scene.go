package world

import (
	"context"
	"errors"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QTTQ/nano-master/game"
	"github.com/QTTQ/nano-master/player"
	"github.com/QTTQ/nano-master/world/navigation"
	"github.com/QTTQ/nano-master/world/swarm"
)

// ErrCommandSequenceNotIncreasing 表示玩家命令序号重复、倒序或为零。
// 权威场景只接受严格递增序号，避免网络重试把同一动作结算多次。
var ErrCommandSequenceNotIncreasing = errors.New("command sequence must be strictly increasing")

// ErrCommandQueueFull 表示场景当前无法继续接收玩家命令。
// 调用方应等待后续快照再重试，而不是阻塞网络读取协程。
var ErrCommandQueueFull = errors.New("scene command queue is full")

// Driver 表示场景 Tick 驱动器。
// 可以用来挂接 AI、刷怪、环境效果等周期逻辑。
type Driver interface {
	Tick(*Scene)
}

type driverInitializer interface {
	initializeDriver(*Scene)
}

// Scene 表示 MMO 中的一个独立仿真单元。
// 它负责维护场景内 Actor、消费命令队列，并对外发出场景事件。
type Scene struct {
	id        string
	interval  time.Duration
	aoiRadius int
	ticks     atomic.Int64
	version   atomic.Uint64
	// droppedEvents 统计因慢消费者保护而未能实时投递到 Events() 的事件数量。
	// 这些事件仍会进入事件窗口，供回放与权威快照纠偏继续使用。
	droppedEvents atomic.Uint64

	mu                  sync.RWMutex
	actors              map[string]*SceneActor
	swarms              map[string]*swarm.Group
	swarmRevisions      map[string]SwarmSyncRevisions
	threatTables        map[string]map[string]int
	actorSkills         map[string]*actorSkillState
	drivers             []Driver
	navigationGrid      *navigation.GridMap
	playerSpawnPoints   []navigation.Coord
	combat              CombatResolver
	started             bool
	closed              bool
	playerCombatEnabled bool
	// commandObserver 是可选的命令消费观察者。
	// 回合制等外部扩展通过它感知"某 Actor 的行动已结算"，不设置时行为与原有逻辑完全一致。
	commandObserver CommandObserver
	eventWindowSize int
	eventWindow     []SceneEvent

	commands chan actorCommand
	// commandsMu 把命令入队、批量消费和按 Actor 清理串成同一条临界区，
	// 避免副本重置这类恢复路径在清理旧命令时与并发入队/出队交错，留下“重置后还能多走一步”的残留动作。
	commandsMu sync.Mutex
	// acceptedSequences 在入队时推进，阻止尚未到 Tick 的同序号命令再次进入队列。
	acceptedSequences map[string]uint64
	// acknowledgedSequences 只在 Tick 消费命令后推进，客户端不能把“已入队”误认为“已结算”。
	acknowledgedSequences map[string]uint64
	events   chan SceneEvent
	stopOnce sync.Once

	// cleanupInterval 控制 scene 自动清理过期状态的周期；零值表示不自动清理。
	cleanupInterval time.Duration
	// nextCleanupTick 记录下次执行清理的 Tick 计数。
	nextCleanupTick int64
}

// SwarmDamagedEvent 表示场景内某个怪群已经完成一次权威伤害结算。
// 这个事件把怪群生命值变化纳入统一版本流，避免快照版本推进后事件窗口缺少对应增量。
type SwarmDamagedEvent struct {
	GroupID string              `json:"groupId"`
	State   swarm.GroupSnapshot `json:"state"`
}

// EventType 返回事件类型。
func (SwarmDamagedEvent) EventType() string {
	return "swarm_damaged"
}

// EventWindowStatus 表示场景最近事件窗口的诊断快照。
// 这层状态方便运行时判断当前回放窗口还剩多少历史版本可用。
type EventWindowStatus struct {
	ConfiguredSize int    `json:"configuredSize"`
	StoredEvents   int    `json:"storedEvents"`
	OldestVersion  uint64 `json:"oldestVersion,omitempty"`
	NewestVersion  uint64 `json:"newestVersion,omitempty"`
	DroppedEvents  uint64 `json:"droppedEvents,omitempty"`
}

// SwarmSyncRevisions 描述单个 swarm 摘要字段组的修订号。
// 当前先只维护摘要组，后续如果拆出单位明细或行为态同步，可以继续在这里扩展。
type SwarmSyncRevisions struct {
	Summary uint64
}

// MoveCommand 表示一次二维位移命令。
type MoveCommand struct {
	DX int
	DY int
}

// AttackCommand 表示一次攻击命令。
type AttackCommand struct {
	TargetID string
	Kind     CombatActionKind
	SkillID  string
	EffectID string
	Damage   int
}

// ReviveCommand 表示一次复活命令。
type ReviveCommand struct{}

// HealCommand 表示一次治疗命令。
type HealCommand struct {
	TargetID string
	EffectID string
	Amount   int
	Formula  *CombatFormulaSnapshot
}

// ShieldCommand 表示一次护盾命令。
type ShieldCommand struct {
	TargetID string
	Layer    ShieldLayer
	EffectID string
	Amount   int
}

// actorCommand 是场景内部消费的命令包装。
type actorCommand struct {
	actorID  string
	sequence uint64
	move     *MoveCommand
	attack   *AttackCommand
	heal     *HealCommand
	shield   *ShieldCommand
	skill    *SkillCommand
	revive   *ReviveCommand
}

// NewScene 创建一个场景。
func NewScene(id string, interval time.Duration) *Scene {
	return &Scene{
		id:                    id,
		interval:              interval,
		actors:                map[string]*SceneActor{},
		swarms:                map[string]*swarm.Group{},
		swarmRevisions:        map[string]SwarmSyncRevisions{},
		threatTables:          map[string]map[string]int{},
		actorSkills:           map[string]*actorSkillState{},
		combat:                NewDefaultCombatResolver(nil),
		commands:              make(chan actorCommand, 128),
		acceptedSequences:     map[string]uint64{},
		acknowledgedSequences: map[string]uint64{},
		events:                make(chan SceneEvent, 128),
		eventWindowSize:       64,
		playerCombatEnabled:   true,
	}
}

// ID 返回场景 ID。
func (s *Scene) ID() string {
	return s.id
}

// Start 使用非空上下文启动场景 Tick 循环。
// 同一个场景实例只允许启动一次，上下文负责结束 Tick，避免产生无人管理的后台仿真。
func (s *Scene) Start(ctx context.Context) error {
	if s == nil {
		return errors.New("scene is required")
	}
	if s.interval <= 0 {
		return errors.New("scene interval must be positive")
	}
	if ctx == nil {
		return errors.New("scene context is required")
	}
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return errors.New("scene already started")
	}
	s.started = true
	s.mu.Unlock()

	ticker := time.NewTicker(s.interval)
	go func() {
		defer ticker.Stop()
		defer s.stopOnce.Do(func() {
			s.mu.Lock()
			s.closed = true
			close(s.events)
			s.mu.Unlock()
		})

		for {
			select {
			case <-ticker.C:
				s.processCommands()
				s.runDrivers()
				s.ticks.Add(1)
				s.maybeCleanupStaleEntriesLocked()
			case <-ctx.Done():
				return
			}
		}
	}()
	return nil
}

// AddDriver 向场景注册一个 Tick 驱动器；nil 驱动会被忽略。
func (s *Scene) AddDriver(driver Driver) {
	if s == nil || driver == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if initializer, ok := driver.(driverInitializer); ok {
		initializer.initializeDriver(s)
	}
	s.drivers = append(s.drivers, driver)
}

// SetAOIRadius 设置场景 AOI 半径。
// 小于等于 0 表示关闭 AOI 过滤，默认广播给同场景所有玩家。
func (s *Scene) SetAOIRadius(radius int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.aoiRadius = radius
}

// SetNavigationGrid 为场景挂载一份静态格子导航图。
// 这里会复制一份数据，避免外部在场景运行期间继续修改同一份导航定义。
func (s *Scene) SetNavigationGrid(grid navigation.GridMap) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cloned := grid.Clone()
	s.navigationGrid = &cloned
}

// NavigationGrid 返回当前场景挂载的静态格子导航图副本。
// 调用方拿到的是拷贝，避免越过场景边界直接改动内部导航状态。
func (s *Scene) NavigationGrid() navigation.GridMap {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.navigationGrid == nil {
		return navigation.GridMap{}
	}
	return s.navigationGrid.Clone()
}

// NavigationGridWithOccupancy 返回叠加当前活体 Actor 占位后的导航图副本。
// 这个入口给运行时 MoveTo、怪物 AI 和后续 Godot 服务端校验共用，保证动态阻挡判断都以场景权威状态为准。
func (s *Scene) NavigationGridWithOccupancy(excludedActorIDs ...string) navigation.GridMap {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.navigationGridWithOccupancyLocked(excludedActorIDs...)
}

// SetPlayerSpawnPoints 设置场景的玩家默认出生点序列。
// 新进入场景的玩家会优先按顺序占用这些格子；单点锚位可以通过只传一个坐标来表达。
func (s *Scene) SetPlayerSpawnPoints(points []navigation.Coord) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cloned := append([]navigation.Coord(nil), points...)
	s.playerSpawnPoints = cloned
}

// PlayerSpawnPoints 返回当前场景配置的玩家默认出生点副本。
func (s *Scene) PlayerSpawnPoints() []navigation.Coord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]navigation.Coord(nil), s.playerSpawnPoints...)
}

// RepositionPlayerToSpawn 把指定玩家重新安置到场景当前配置的出生点序列。
// 这个入口主要给副本重置、营地回位和脚本重开时复用；它会同时更新玩家当前位置和后续复活锚点。
func (s *Scene) RepositionPlayerToSpawn(playerID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	actor := s.actors[playerID]
	if actor == nil || actor.Kind() != ActorKindPlayer {
		return false
	}
	currentX, currentY := actor.Position()
	targetX, targetY := s.preferredPlayerSpawnCoordLocked(currentX, currentY, actor.ID())
	resolvedX, resolvedY := s.resolveAvailableEntryCoordLocked(targetX, targetY, actor.ID())
	actor.SetPosition(resolvedX, resolvedY)
	actor.SetSpawnPosition(resolvedX, resolvedY)
	return true
}

// RepositionPlayer 把指定玩家重新安置到给定目标附近的可用格子。
// 当 updateSpawn 为 true 时，这次回位也会覆盖玩家后续复活锚点，避免重置后仍回到旧错误落点。
func (s *Scene) RepositionPlayer(playerID string, preferredX, preferredY int, updateSpawn bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	actor := s.actors[playerID]
	if actor == nil || actor.Kind() != ActorKindPlayer {
		return false
	}
	resolvedX, resolvedY := s.resolveAvailableEntryCoordLocked(preferredX, preferredY, actor.ID())
	actor.SetPosition(resolvedX, resolvedY)
	if updateSpawn {
		actor.SetSpawnPosition(resolvedX, resolvedY)
	}
	return true
}

// SetPlayerCombatEnabled 设置当前场景是否允许玩家之间直接互相攻击。
// 这个开关用于安全区、主城和准备区这类默认禁止玩家互殴的 MMO 场景。
func (s *Scene) SetPlayerCombatEnabled(enabled bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.playerCombatEnabled = enabled
}

// PlayerCombatEnabled 返回当前场景是否允许玩家之间直接互相攻击。
func (s *Scene) PlayerCombatEnabled() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.playerCombatEnabled
}

// AOIRadius 返回当前场景使用的 AOI 半径。
func (s *Scene) AOIRadius() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.aoiRadius
}

// SetEventWindowSize 设置场景保留的最近事件窗口大小。
// 这个窗口用于客户端按版本回放缺失事件；窗口不足时，运行时会回退到权威快照纠偏。
func (s *Scene) SetEventWindowSize(size int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if size < 0 {
		size = 0
	}
	s.eventWindowSize = size
	s.trimEventWindowLocked()
}

// SetCombatResolver 设置场景战斗结算器。
// 通过替换它，可以把技能、属性、Buff 等规则从场景命令流中解耦出去。
func (s *Scene) SetCombatResolver(resolver CombatResolver) {
	if resolver == nil {
		resolver = NewDefaultCombatResolver(nil)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.combat = resolver
}

// SetDamageCalculator 替换默认战斗结算器的伤害计算器。
// 如果当前场景已经使用了自定义 CombatResolver，则保持不变，避免覆盖业务自定义结算。
func (s *Scene) SetDamageCalculator(calculator DamageCalculator) {
	s.mu.Lock()
	defer s.mu.Unlock()

	resolver, ok := s.combat.(*DefaultCombatResolver)
	if !ok || resolver == nil {
		return
	}
	resolver.SetCalculator(calculator)
}

// Enter 把一个通用实体放入场景。
// 实体为空、ID 为空或同 ID Actor 已存在时返回 nil，已有权威状态不会被静默覆盖。
func (s *Scene) Enter(entity Entity) *SceneActor {
	if s == nil || entity == nil || entity.ID() == "" {
		return nil
	}
	s.mu.Lock()
	if s.actors[entity.ID()] != nil {
		s.mu.Unlock()
		return nil
	}

	actor := newSceneActorFromEntity(entity)
	s.enterActorLocked(actor)
	s.mu.Unlock()
	return actor
}

// EnterPlayer 把玩家上下文转换成场景内 Actor。
// 上下文无效或同 ID Actor 已存在时返回 nil。
func (s *Scene) EnterPlayer(ctx *player.Context) *SceneActor {
	if s == nil || ctx == nil || ctx.ID() == "" {
		return nil
	}
	s.mu.Lock()
	if s.actors[ctx.ID()] != nil {
		s.mu.Unlock()
		return nil
	}

	actor := newPlayerSceneActor(ctx)
	s.allocatePlayerEntryLocked(actor, true)
	s.enterActorLocked(actor)
	s.mu.Unlock()
	return actor
}

// EnterTransferredPlayer 把一个已有运行时状态的玩家迁移进目标场景。
// 这个入口用于跨图、跨分片或跨副本迁移；上下文无效或目标场景已有同 ID Actor 时返回 nil。
func (s *Scene) EnterTransferredPlayer(ctx *player.Context, from *SceneActor) *SceneActor {
	if s == nil || ctx == nil || ctx.ID() == "" {
		return nil
	}
	s.mu.Lock()
	if s.actors[ctx.ID()] != nil {
		s.mu.Unlock()
		return nil
	}

	actor := newTransferredPlayerSceneActor(ctx, from)
	s.allocatePlayerEntryLocked(actor, false)
	s.enterActorLocked(actor)
	s.mu.Unlock()
	return actor
}

// LeavePlayer 让玩家离开场景，并返回原有 Actor。
func (s *Scene) LeavePlayer(playerID string) *SceneActor {
	return s.LeaveActor(playerID)
}

// LeaveActor 让任意 Actor 离开场景，并返回原有 Actor。
func (s *Scene) LeaveActor(actorID string) *SceneActor {
	s.mu.Lock()

	actor := s.actors[actorID]
	if actor != nil {
		x, y := actor.Position()
		delete(s.actors, actorID)
		delete(s.actorSkills, actorID)
		s.clearThreatLocked(actorID)
		s.emitEventLocked(ActorLeftEvent{
			ActorID: actor.ID(),
			Kind:    actor.Kind(),
			X:       x,
			Y:       y,
		})
	}
	s.mu.Unlock()
	return actor
}

// AddThreat 为指定持有者追加一份目标仇恨值。
// 这个入口用于怪物 AI、嘲讽脚本和战斗驱动统一写入仇恨，而不是把目标选择逻辑散落在各个驱动里。
func (s *Scene) AddThreat(ownerID, targetID string, amount int) {
	if ownerID == "" || targetID == "" || amount <= 0 {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.addThreatLocked(ownerID, targetID, amount)
}

// ClearThreat 清空指定持有者的整张仇恨表。
// 这个入口适合怪物脱战、Boss 重置和脚本显式洗仇恨时统一复用。
func (s *Scene) ClearThreat(ownerID string) {
	if ownerID == "" {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.threatTables, ownerID)
}

// ClearAllThreats 清空当前场景内所有仇恨表。
// 这个入口适合副本重置、房间关闭和整场战斗中断时做统一清场。
func (s *Scene) ClearAllThreats() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.threatTables = map[string]map[string]int{}
}

// ThreatSnapshot 返回指定持有者当前的稳定仇恨快照。
// 返回值会复制内部 map，避免外部调用方直接持有场景内部可变状态。
func (s *Scene) ThreatSnapshot(ownerID string) map[string]int {
	s.mu.RLock()
	defer s.mu.RUnlock()

	table := s.threatTables[ownerID]
	if len(table) == 0 {
		return map[string]int{}
	}
	snapshot := make(map[string]int, len(table))
	for targetID, value := range table {
		if value <= 0 {
			continue
		}
		snapshot[targetID] = value
	}
	return snapshot
}

// RegisterSwarm 把一个轻量怪群注册到场景内。
// 这里会基于输入快照恢复出 scene-owned 内部对象，避免外部继续持有原始 Group 指针后直接污染场景权威状态。
func (s *Scene) RegisterSwarm(group *swarm.Group) error {
	if group == nil {
		return errors.New("swarm group is nil")
	}

	snapshot := group.Snapshot()
	if snapshot.GroupID == "" {
		return errors.New("swarm group id is required")
	}
	owned, err := swarm.RestoreGroup(snapshot)
	if err != nil {
		return err
	}

	s.mu.Lock()
	if _, exists := s.swarms[snapshot.GroupID]; exists {
		s.mu.Unlock()
		return errors.New("swarm group already registered")
	}
	s.swarms[snapshot.GroupID] = owned
	s.bumpSwarmSummaryRevisionLocked(snapshot.GroupID)
	s.emitEventLocked(SwarmRegisteredEvent{
		GroupID: snapshot.GroupID,
		Anchor:  swarmAnchorPoint(snapshot),
	})
	s.mu.Unlock()
	return nil
}

// RemoveSwarm 从场景中移除指定怪群。
// 缺失 ID 时保持幂等，方便运行时在清理链路里重复调用而不需要额外探测。
func (s *Scene) RemoveSwarm(groupID string) {
	if groupID == "" {
		return
	}

	s.mu.Lock()
	group, exists := s.swarms[groupID]
	if !exists {
		s.mu.Unlock()
		return
	}
	snapshot := group.Snapshot()
	delete(s.swarms, groupID)
	s.bumpSwarmSummaryRevisionLocked(groupID)
	s.emitEventLocked(SwarmRemovedEvent{
		GroupID: groupID,
		Anchor:  swarmAnchorPoint(snapshot),
	})
	s.mu.Unlock()
}

// SwarmSnapshot 返回指定怪群的稳定快照副本。
// 返回副本而不是内部切片引用，避免上层修改后污染场景权威状态。
func (s *Scene) SwarmSnapshot(groupID string) (swarm.GroupSnapshot, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	group, ok := s.swarms[groupID]
	if !ok || group == nil {
		return swarm.GroupSnapshot{}, false
	}
	return cloneGroupSnapshot(group.Snapshot()), true
}

// SwarmSyncRevisions 返回指定怪群当前摘要字段组的修订号。
// 即使怪群已经被移除，只要该 ID 曾在场景内发生过摘要变化，这里仍保留最后一次修订号。
func (s *Scene) SwarmSyncRevisions(groupID string) SwarmSyncRevisions {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.swarmRevisions[groupID]
}

// ApplySwarmDamage 对场景拥有的怪群施加一次权威伤害。
// 这里返回的是本次结算摘要，而不是内部 Group 指针，避免调用方绕过场景边界直接修改 swarm 状态。
func (s *Scene) ApplySwarmDamage(groupID string, amount int) (swarm.DamageResult, error) {
	if groupID == "" {
		return swarm.DamageResult{}, errors.New("swarm group not found")
	}

	s.mu.Lock()

	group := s.swarms[groupID]
	if group == nil {
		s.mu.Unlock()
		return swarm.DamageResult{}, errors.New("swarm group not found")
	}
	before := group.Snapshot()
	result := group.ApplyDamage(amount)
	after := group.Snapshot()
	if !sameSwarmSnapshot(before, after) {
		s.bumpSwarmSummaryRevisionLocked(groupID)
		s.emitEventLocked(SwarmDamagedEvent{
			GroupID: groupID,
			State:   cloneGroupSnapshot(after),
		})
		s.mu.Unlock()
		return result, nil
	}
	s.mu.Unlock()
	return result, nil
}

func (s *Scene) bumpSwarmSummaryRevisionLocked(groupID string) {
	revisions := s.swarmRevisions[groupID]
	revisions.Summary++
	s.swarmRevisions[groupID] = revisions
}

// TickCount 返回场景已执行的 Tick 数量。
func (s *Scene) TickCount() int64 {
	return s.ticks.Load()
}

// SetCleanupInterval 设置场景自动清理过期状态的周期。
// 零值表示禁用自动清理。清理操作会移除已不存在 Actor 的威胁表条目
// 和已不存在怪群的修订号记录，避免长期运行后 map 无界增长。
func (s *Scene) SetCleanupInterval(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cleanupInterval = d
	if d > 0 {
		// 首次清理在下一个 cleanupInterval 后触发
		s.nextCleanupTick = s.ticks.Load() + durationTicks(d, s.interval)
	}
}

// CleanupStaleEntries 清理场景内已过期状态条目。
// 当前清理以下内容：
//   - swarmRevisions：移除已不存在的怪群对应的修订号
//   - threatTables：移除已不存在的 Actor 对应的威胁条目
//
// 这个方法可以在场景外由运行时定期调用，也可以由 SetCleanupInterval 自动触发。
func (s *Scene) CleanupStaleEntries() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cleanupStaleEntriesLocked()
}

// maybeCleanupStaleEntriesLocked 在 scene Tick 末尾检查是否需要执行过期状态清理。
// 只有在 cleanupInterval 已设置且当前 Tick 达到清理阈值时才会执行。
func (s *Scene) maybeCleanupStaleEntriesLocked() {
	s.mu.Lock()
	interval := s.cleanupInterval
	next := s.nextCleanupTick
	s.mu.Unlock()

	if interval <= 0 {
		return
	}
	if s.ticks.Load() < next {
		return
	}

	s.mu.Lock()
	s.cleanupStaleEntriesLocked()
	s.nextCleanupTick = s.ticks.Load() + durationTicks(interval, s.interval)
	s.mu.Unlock()
}

func (s *Scene) cleanupStaleEntriesLocked() {

	// 清理 swarmRevisions：只保留仍存在于场景中的怪群
	for groupID := range s.swarmRevisions {
		if _, exists := s.swarms[groupID]; !exists {
			delete(s.swarmRevisions, groupID)
		}
	}

	// 清理 threatTables：移除所有引用已不存在 Actor 的条目
	for ownerID, table := range s.threatTables {
		if _, exists := s.actors[ownerID]; !exists && len(table) == 0 {
			delete(s.threatTables, ownerID)
			continue
		}
		for targetID := range table {
			if _, exists := s.actors[targetID]; !exists {
				delete(table, targetID)
			}
		}
		if len(table) == 0 {
			delete(s.threatTables, ownerID)
		}
	}
}

// PlayerCount 返回当前场景内玩家数量。
func (s *Scene) PlayerCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()

	count := 0
	for _, actor := range s.actors {
		if actor.Kind() == ActorKindPlayer {
			count++
		}
	}
	return count
}

// ActorCount 返回当前场景内 Actor 数量。
func (s *Scene) ActorCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.actors)
}

// TickInterval 返回场景 Tick 间隔。
func (s *Scene) TickInterval() time.Duration {
	return s.interval
}

// EnqueueCommand 把移动命令压入场景队列，等待下一个 Tick 消费。
func (s *Scene) EnqueueCommand(actorID string, move MoveCommand) error {
	moveCopy := move
	return s.enqueue(actorCommand{actorID: actorID, move: &moveCopy})
}

// EnqueueSequencedMove 把一条带客户端序号的移动命令压入权威 Tick。
// 序号只表示命令顺序；是否真的移动仍由碰撞、导航和 Actor 状态裁定。
func (s *Scene) EnqueueSequencedMove(actorID string, sequence uint64, move MoveCommand) error {
	moveCopy := move
	return s.enqueueSequenced(actorID, sequence, actorCommand{actorID: actorID, move: &moveCopy})
}

// EnqueueAttack 把攻击命令压入场景队列。
func (s *Scene) EnqueueAttack(actorID string, attack AttackCommand) error {
	attackCopy := attack
	return s.enqueue(actorCommand{actorID: actorID, attack: &attackCopy})
}

// EnqueueSequencedAttack 把一条带客户端序号的攻击命令压入权威 Tick。
func (s *Scene) EnqueueSequencedAttack(actorID string, sequence uint64, attack AttackCommand) error {
	attackCopy := attack
	return s.enqueueSequenced(actorID, sequence, actorCommand{actorID: actorID, attack: &attackCopy})
}

// EnqueueSkill 把服务端内部技能意图加入场景 Tick。
func (s *Scene) EnqueueSkill(actorID, targetID string, skill game.Skill) error {
	command := SkillCommand{TargetID: targetID, Skill: skill}
	return s.enqueue(actorCommand{actorID: actorID, skill: &command})
}

// EnqueueSequencedSkill 把 Godot 玩家技能意图加入场景 Tick，并参与权威序号确认。
func (s *Scene) EnqueueSequencedSkill(actorID string, sequence uint64, targetID string, skill game.Skill) error {
	command := SkillCommand{TargetID: targetID, Skill: skill}
	return s.enqueueSequenced(actorID, sequence, actorCommand{actorID: actorID, skill: &command})
}

func (s *Scene) enqueueSequenced(actorID string, sequence uint64, command actorCommand) error {
	s.commandsMu.Lock()
	defer s.commandsMu.Unlock()
	if sequence == 0 || sequence <= s.acceptedSequences[actorID] {
		return ErrCommandSequenceNotIncreasing
	}
	command.sequence = sequence
	select {
	case s.commands <- command:
		s.acceptedSequences[actorID] = sequence
		return nil
	default:
		return ErrCommandQueueFull
	}
}

func (s *Scene) enqueue(command actorCommand) error {
	s.commandsMu.Lock()
	defer s.commandsMu.Unlock()
	select {
	case s.commands <- command:
		return nil
	default:
		return ErrCommandQueueFull
	}
}

// AcknowledgedSequence 返回某个 Actor 已由 Tick 完成裁定的最大命令序号。
func (s *Scene) AcknowledgedSequence(actorID string) uint64 {
	s.commandsMu.Lock()
	defer s.commandsMu.Unlock()
	return s.acknowledgedSequences[actorID]
}

// EnqueueHeal 把治疗命令压入场景队列。
func (s *Scene) EnqueueHeal(actorID string, heal HealCommand) error {
	healCopy := heal
	return s.enqueue(actorCommand{actorID: actorID, heal: &healCopy})
}

// EnqueueShield 把护盾命令压入场景队列。
func (s *Scene) EnqueueShield(actorID string, shield ShieldCommand) error {
	shieldCopy := shield
	return s.enqueue(actorCommand{actorID: actorID, shield: &shieldCopy})
}

// EnqueueRevive 把复活命令压入场景队列。
func (s *Scene) EnqueueRevive(actorID string) error {
	revive := ReviveCommand{}
	return s.enqueue(actorCommand{actorID: actorID, revive: &revive})
}

// EmitCastStarted 发出一条施法开始事件。
func (s *Scene) EmitCastStarted(casterID, targetID, skillID string, castTime time.Duration, completeAt time.Time) {
	s.mu.Lock()

	caster := s.actors[casterID]
	if caster == nil {
		s.mu.Unlock()
		return
	}
	targetKind := ActorKind("")
	if target := s.actors[targetID]; target != nil {
		targetKind = target.Kind()
	}
	s.emitEventLocked(ActorCastStartedEvent{
		CasterID:            casterID,
		CasterKind:          caster.Kind(),
		TargetID:            targetID,
		TargetKind:          targetKind,
		SkillID:             skillID,
		CastTime:            castTime.Milliseconds(),
		CompleteAtUnixMilli: completeAt.UnixMilli(),
	})
	s.mu.Unlock()
}

// EmitCastInterrupted 发出一条施法中断事件。
func (s *Scene) EmitCastInterrupted(casterID, targetID, skillID, reason string) {
	s.mu.Lock()

	caster := s.actors[casterID]
	if caster == nil {
		s.mu.Unlock()
		return
	}
	targetKind := ActorKind("")
	if target := s.actors[targetID]; target != nil {
		targetKind = target.Kind()
	}
	s.emitEventLocked(ActorCastInterruptedEvent{
		CasterID:   casterID,
		CasterKind: caster.Kind(),
		TargetID:   targetID,
		TargetKind: targetKind,
		SkillID:    skillID,
		Reason:     reason,
	})
	s.mu.Unlock()
}

// EmitCastCompleted 发出一条施法完成事件。
func (s *Scene) EmitCastCompleted(casterID, targetID, skillID string, completedAt time.Time) {
	s.mu.Lock()

	caster := s.actors[casterID]
	if caster == nil {
		s.mu.Unlock()
		return
	}
	targetKind := ActorKind("")
	if target := s.actors[targetID]; target != nil {
		targetKind = target.Kind()
	}
	s.emitEventLocked(ActorCastCompletedEvent{
		CasterID:    casterID,
		CasterKind:  caster.Kind(),
		TargetID:    targetID,
		TargetKind:  targetKind,
		SkillID:     skillID,
		CompletedAt: completedAt,
	})
	s.mu.Unlock()
}

// PendingCommandCount 返回当前等待处理的命令数量。
// 这个值可以帮助定位场景积压和热点问题。
func (s *Scene) PendingCommandCount() int {
	s.commandsMu.Lock()
	defer s.commandsMu.Unlock()
	return len(s.commands)
}

// DiscardPendingCommandsForActor 清理某个 Actor 当前仍滞留在场景队列中的命令。
// 这个入口主要给副本重置、切图修复和强制纠偏复用，避免旧 Tick 里已经入队但尚未消费的动作在新状态下继续执行。
func (s *Scene) DiscardPendingCommandsForActor(actorID string) {
	if s == nil || actorID == "" {
		return
	}

	s.commandsMu.Lock()
	defer s.commandsMu.Unlock()

	pending := len(s.commands)
	if pending == 0 {
		return
	}

	kept := make([]actorCommand, 0, pending)
	for i := 0; i < pending; i++ {
		cmd := <-s.commands
		if cmd.actorID == actorID {
			continue
		}
		kept = append(kept, cmd)
	}
	for _, cmd := range kept {
		s.commands <- cmd
	}
}

// Actor 返回指定 Actor。
func (s *Scene) Actor(actorID string) *SceneActor {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.actors[actorID]
}

// SyncActors 返回供同步收敛器消费的稳定 Actor 视图列表。
// 这里会在场景锁内一次性复制必要字段，避免运行时在多次读取之间看到互相不一致的中间状态。
// 需要同时取 Actor 与怪群视图时优先用 SyncView，避免两次进锁并各自复制一遍。
func (s *Scene) SyncActors() []SyncActorState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.syncActorsLocked()
}

func (s *Scene) syncActorsLocked() []SyncActorState {
	actors := make([]SyncActorState, 0, len(s.actors))
	for _, actor := range s.actors {
		if actor == nil {
			continue
		}
		x, y := actor.Position()
		actors = append(actors, SyncActorState{
			ActorID:   actor.ID(),
			Kind:      actor.Kind(),
			X:         x,
			Y:         y,
			Health:    actor.Health(),
			Barrier:   actor.Barrier(),
			Shield:    actor.Shield(),
			MaxHP:     actor.MaxHealth(),
			Alive:     actor.Alive(),
			Revisions: actor.SyncRevisions(),
		})
	}
	sort.Slice(actors, func(i, j int) bool {
		return actors[i].ActorID < actors[j].ActorID
	})
	return actors
}

// SyncSwarms 返回供同步收敛器消费的稳定怪群摘要视图列表。
// 这里不会复制单位明细，只保留观察者同步需要的锚点、行为态和摘要修订号。
func (s *Scene) SyncSwarms() []SyncSwarmState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.syncSwarmsLocked()
}

func (s *Scene) syncSwarmsLocked() []SyncSwarmState {
	swarms := make([]SyncSwarmState, 0, len(s.swarms))
	for groupID, group := range s.swarms {
		if group == nil {
			continue
		}
		summary := group.SyncSummary()
		swarms = append(swarms, SyncSwarmState{
			GroupID:       summary.GroupID,
			SpawnPoints:   summary.SpawnPoints,
			AliveCount:    summary.AliveCount,
			TotalCount:    summary.TotalCount,
			Behavior:      summary.Behavior,
			BehaviorState: summary.BehaviorState,
			Revisions:     s.swarmRevisions[groupID],
		})
	}
	sort.Slice(swarms, func(i, j int) bool {
		return swarms[i].GroupID < swarms[j].GroupID
	})
	return swarms
}

// SyncView 一次性返回当前场景的 Actor 与怪群同步视图。
// 调用方在一次同步轮次内复用同一份视图，避免按观察者重复复制和排序整个场景；
// 场景状态在轮次内可能继续被 Tick 改写，因此视图本身就是该时刻的一致性快照。
func (s *Scene) SyncView() SceneSyncView {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return SceneSyncView{
		Actors: s.syncActorsLocked(),
		Swarms: s.syncSwarmsLocked(),
	}
}

// FindNearestActor 返回满足类别和距离约束的最近 Actor。
// maxDistance 小于等于 0 表示不限制距离。
func (s *Scene) FindNearestActor(originID string, kind ActorKind, maxDistance int) *SceneActor {
	s.mu.RLock()
	defer s.mu.RUnlock()

	origin := s.actors[originID]
	if origin == nil {
		return nil
	}
	ox, oy := origin.Position()
	bestDistance := -1
	var nearest *SceneActor

	for id, actor := range s.actors {
		if id == originID || actor == nil || actor.Kind() != kind || !actor.Alive() {
			continue
		}
		ax, ay := actor.Position()
		dx := ox - ax
		dy := oy - ay
		distance := dx*dx + dy*dy
		if maxDistance > 0 && distance > maxDistance*maxDistance {
			continue
		}
		if bestDistance == -1 || distance < bestDistance {
			bestDistance = distance
			nearest = actor
		}
	}
	return nearest
}

// FindHighestThreatActor 返回指定持有者当前最应该追击的目标。
// 它优先按仇恨值选择，仇恨相同时再按距离和目标 ID 稳定打破并列，避免同分目标抖动。
func (s *Scene) FindHighestThreatActor(ownerID string, kind ActorKind, maxDistance int) *SceneActor {
	s.mu.RLock()
	defer s.mu.RUnlock()

	owner := s.actors[ownerID]
	if owner == nil {
		return nil
	}
	table := s.threatTables[ownerID]
	if len(table) == 0 {
		return nil
	}

	ox, oy := owner.Position()
	bestThreat := -1
	bestDistance := -1
	bestID := ""
	var target *SceneActor

	for targetID, threat := range table {
		if threat <= 0 {
			continue
		}
		actor := s.actors[targetID]
		if actor == nil || !actor.Alive() || actor.Kind() != kind {
			continue
		}
		ax, ay := actor.Position()
		dx := ox - ax
		dy := oy - ay
		distance := dx*dx + dy*dy
		if maxDistance > 0 && distance > maxDistance*maxDistance {
			continue
		}
		if threat > bestThreat ||
			(threat == bestThreat && (bestDistance == -1 || distance < bestDistance)) ||
			(threat == bestThreat && distance == bestDistance && (bestID == "" || targetID < bestID)) {
			bestThreat = threat
			bestDistance = distance
			bestID = targetID
			target = actor
		}
	}
	return target
}

// Events 返回场景事件流。
func (s *Scene) Events() <-chan SceneEvent {
	return s.events
}

// SyncVersion 返回场景当前的同步版本号。
func (s *Scene) SyncVersion() uint64 {
	return s.version.Load()
}

// RecentEventsAfter 返回某个版本之后仍然保留在窗口里的事件。
// 第二个返回值表示当前窗口是否足够覆盖这个缺口；为 false 时说明应回退到权威快照。
func (s *Scene) RecentEventsAfter(version uint64, limit int) ([]SceneEvent, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	current := s.version.Load()
	if version >= current {
		return []SceneEvent{}, true
	}
	if len(s.eventWindow) == 0 {
		return nil, false
	}

	oldest := s.eventWindow[0].Version
	if version+1 < oldest {
		return nil, false
	}

	events := make([]SceneEvent, 0, len(s.eventWindow))
	for _, event := range s.eventWindow {
		if event.Version <= version {
			continue
		}
		events = append(events, event)
		if limit > 0 && len(events) >= limit {
			break
		}
	}
	return events, true
}

// EventWindowStatus 返回当前事件回放窗口的诊断快照。
func (s *Scene) EventWindowStatus() EventWindowStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()

	status := EventWindowStatus{
		ConfiguredSize: s.eventWindowSize,
		StoredEvents:   len(s.eventWindow),
		DroppedEvents:  s.droppedEvents.Load(),
	}
	if len(s.eventWindow) == 0 {
		return status
	}
	status.OldestVersion = s.eventWindow[0].Version
	status.NewestVersion = s.eventWindow[len(s.eventWindow)-1].Version
	return status
}

// Snapshot 返回场景当前的完整快照。
// 这个入口用于切图初始同步、重连恢复和客户端纠偏。
func (s *Scene) Snapshot() SceneSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()

	actors := make([]ActorSnapshot, 0, len(s.actors))
	for _, actor := range s.actors {
		if actor == nil {
			continue
		}
		x, y := actor.Position()
		actors = append(actors, ActorSnapshot{
			ActorID: actor.ID(),
			Kind:    actor.Kind(),
			X:       x,
			Y:       y,
			Health:  actor.Health(),
			Barrier: actor.Barrier(),
			Shield:  actor.Shield(),
			MaxHP:   actor.MaxHealth(),
			Alive:   actor.Alive(),
		})
	}
	sort.Slice(actors, func(i, j int) bool {
		return actors[i].ActorID < actors[j].ActorID
	})

	swarms := make([]swarm.GroupSnapshot, 0, len(s.swarms))
	for _, group := range s.swarms {
		if group == nil {
			continue
		}
		swarms = append(swarms, cloneGroupSnapshot(group.Snapshot()))
	}
	sort.Slice(swarms, func(i, j int) bool {
		return swarms[i].GroupID < swarms[j].GroupID
	})

	return SceneSnapshot{
		SceneID: s.id,
		Version: s.version.Load(),
		Tick:    s.ticks.Load(),
		Actors:  actors,
		Swarms:  swarms,
	}
}

func cloneGroupSnapshot(snapshot swarm.GroupSnapshot) swarm.GroupSnapshot {
	cloned := snapshot
	if len(snapshot.SpawnPoints) > 0 {
		cloned.SpawnPoints = append([]swarm.Point(nil), snapshot.SpawnPoints...)
	}
	if len(snapshot.Units) > 0 {
		cloned.Units = append([]swarm.UnitSnapshot(nil), snapshot.Units...)
	}
	return cloned
}

func sameSwarmSnapshot(left, right swarm.GroupSnapshot) bool {
	if left.GroupID != right.GroupID ||
		left.UnitMaxHP != right.UnitMaxHP ||
		left.AttackDamage != right.AttackDamage ||
		left.TargetMode != right.TargetMode ||
		left.AliveCount != right.AliveCount ||
		left.TotalCount != right.TotalCount ||
		len(left.SpawnPoints) != len(right.SpawnPoints) ||
		len(left.Units) != len(right.Units) {
		return false
	}
	for i := range left.SpawnPoints {
		if left.SpawnPoints[i] != right.SpawnPoints[i] {
			return false
		}
	}
	for i := range left.Units {
		if left.Units[i] != right.Units[i] {
			return false
		}
	}
	return true
}

// CanObserveActor 返回观察者当前是否能看到目标 Actor。
// 这个入口给运行时收敛器复用场景 AOI 判定，避免在外层重复复制一套可见性规则。
func (s *Scene) CanObserveActor(observerID, actorID string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()

	observer := s.actors[observerID]
	if observer == nil {
		return false
	}

	target := s.actors[actorID]
	if target == nil {
		return false
	}
	if observerID == actorID {
		return true
	}

	radius := s.aoiRadius
	if radius <= 0 {
		return true
	}

	ox, oy := observer.Position()
	tx, ty := target.Position()
	dx := ox - tx
	dy := oy - ty
	return dx*dx+dy*dy <= radius*radius
}

// CanObserve 返回指定观察者是否能看到该事件。
func (s *Scene) CanObserve(observerID string, event Event) bool {
	s.mu.RLock()
	radius := s.aoiRadius
	observer := s.actors[observerID]
	s.mu.RUnlock()

	if observer == nil {
		return false
	}
	if radius <= 0 {
		return true
	}

	ox, oy := observer.Position()
	ex, ey, ok := s.eventPosition(event)
	if !ok {
		return true
	}
	dx := ox - ex
	dy := oy - ey
	return dx*dx+dy*dy <= radius*radius
}

// processCommands 在单个 Tick 内尽量清空当前积压命令。
func (s *Scene) processCommands() {
	s.commandsMu.Lock()
	defer s.commandsMu.Unlock()

	for {
		select {
		case cmd := <-s.commands:
			s.mu.Lock()
			actor := s.actors[cmd.actorID]
			// applied 记录这条命令是否真正产生了权威效果。
			// 观察者需要区分"行动成功"和"行动被拒绝"，否则回合制会一直等待一个不会到来的行动。
			applied := false
			kind := CommandKind("")
			switch {
			case actor != nil && cmd.move != nil:
				kind = CommandKindMove
				if actor.Alive() && s.canApplyMoveLocked(cmd.actorID, actor, *cmd.move) {
					actor.Move(cmd.move.DX, cmd.move.DY)
					x, y := actor.Position()
					s.emitEventLocked(ActorMovedEvent{
						ActorID: cmd.actorID,
						Kind:    actor.Kind(),
						X:       x,
						Y:       y,
					})
					applied = true
				}
			case actor != nil && cmd.attack != nil:
				kind = CommandKindAttack
				applied = s.applyAttackLocked(cmd.actorID, actor, *cmd.attack)
			case actor != nil && cmd.skill != nil:
				kind = CommandKindSkill
				applied = s.applySkillLocked(cmd.actorID, actor, *cmd.skill)
			case actor != nil && cmd.heal != nil:
				kind = CommandKindHeal
				applied = s.applyHealLocked(cmd.actorID, actor, *cmd.heal)
			case actor != nil && cmd.shield != nil:
				kind = CommandKindShield
				applied = s.applyShieldLocked(cmd.actorID, actor, *cmd.shield)
			case actor != nil && cmd.revive != nil:
				kind = CommandKindRevive
				if !actor.Alive() {
					actor.Revive()
					x, y := actor.Position()
					s.emitEventLocked(ActorRevivedEvent{
						ActorID: actor.ID(),
						Kind:    actor.Kind(),
						X:       x,
						Y:       y,
						Health:  actor.Health(),
					})
					applied = true
				}
			}
			observer := s.commandObserverLocked()
			s.mu.Unlock()
			if cmd.sequence > s.acknowledgedSequences[cmd.actorID] {
				s.acknowledgedSequences[cmd.actorID] = cmd.sequence
			}
			// 通知在释放场景锁之后进行，避免观察者回调反过来阻塞权威结算。
			// 观察者未设置时这里直接跳过，场景行为与扩展点引入前完全一致。
			if observer != nil && kind != "" {
				observer.OnCommandConsumed(cmd.actorID, kind, cmd.sequence, applied)
			}
		default:
			return
		}
	}
}

func (c AttackCommand) action(attackerID string, attacker, target *SceneActor) CombatAction {
	return CombatAction{
		Kind:       c.actionKind(),
		SkillID:    c.SkillID,
		AttackerID: attackerID,
		TargetID:   c.TargetID,
		BaseDamage: c.Damage,
		Attacker:   attacker,
		Target:     target,
	}
}

func (c AttackCommand) actionKind() CombatActionKind {
	if c.Kind == "" {
		return CombatActionBasic
	}
	return c.Kind
}

// runDrivers 按顺序执行场景驱动器。
func (s *Scene) runDrivers() {
	s.mu.RLock()
	drivers := append([]Driver(nil), s.drivers...)
	s.mu.RUnlock()

	for _, driver := range drivers {
		if driver == nil {
			continue
		}
		driver.Tick(s)
	}
}

// ApplyEffectDamage 直接在场景内落一次持续伤害。
// 这个入口给 Tick 驱动器使用，避免周期效果绕回外部命令队列再延后一拍。
func (s *Scene) ApplyEffectDamage(sourceID, targetID, effectID string, damage int) {
	s.mu.Lock()

	if !s.applyEffectDamageLocked(sourceID, targetID, effectID, damage) {
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
}

// ApplyEffectHealing 直接在场景内落一次持续治疗。
func (s *Scene) ApplyEffectHealing(sourceID, targetID, effectID string, amount int) {
	s.mu.Lock()

	target := s.actors[targetID]
	if target == nil || !target.Alive() || amount <= 0 {
		s.mu.Unlock()
		return
	}
	var source *SceneActor
	if sourceID != "" {
		source = s.actors[sourceID]
	}
	s.applyHealLocked(sourceID, source, HealCommand{
		TargetID: targetID,
		EffectID: effectID,
		Amount:   amount,
	})
	s.mu.Unlock()
}

func (s *Scene) enterActorLocked(actor *SceneActor) {
	s.actors[actor.ID()] = actor
	x, y := actor.Position()
	s.emitEventLocked(ActorEnteredEvent{
		ActorID: actor.ID(),
		Kind:    actor.Kind(),
		X:       x,
		Y:       y,
	})
}

func (s *Scene) canApplyMoveLocked(actorID string, actor *SceneActor, move MoveCommand) bool {
	if actor == nil {
		return false
	}
	if (move.DX == 0 && move.DY == 0) ||
		move.DX < -1 || move.DX > 1 ||
		move.DY < -1 || move.DY > 1 ||
		(move.DX != 0 && move.DY != 0) {
		return false
	}
	if s.navigationGrid == nil {
		return true
	}

	x, y := actor.Position()
	target := navigation.Coord{X: x + move.DX, Y: y + move.DY}
	if !s.navigationGrid.InBounds(target) || s.navigationGrid.Blocked(target) {
		return false
	}
	return !s.hasAliveActorAtLocked(target.X, target.Y, actorID)
}

func (s *Scene) hasAliveActorAtLocked(x, y int, excludedActorID string) bool {
	for actorID, actor := range s.actors {
		if actorID == excludedActorID || actor == nil || !actor.Alive() {
			continue
		}
		ax, ay := actor.Position()
		if ax == x && ay == y {
			return true
		}
	}
	return false
}

func (s *Scene) navigationGridWithOccupancyLocked(excludedActorIDs ...string) navigation.GridMap {
	if s.navigationGrid == nil {
		return navigation.GridMap{}
	}

	grid := s.navigationGrid.Clone()
	excluded := make(map[string]struct{}, len(excludedActorIDs))
	for _, actorID := range excludedActorIDs {
		if actorID == "" {
			continue
		}
		excluded[actorID] = struct{}{}
	}
	for actorID, actor := range s.actors {
		if actor == nil || !actor.Alive() {
			continue
		}
		if _, skip := excluded[actorID]; skip {
			continue
		}
		x, y := actor.Position()
		coord := navigation.Coord{X: x, Y: y}
		if !grid.InBounds(coord) {
			continue
		}
		grid.BlockedSet[coord] = struct{}{}
	}
	return grid
}

func (s *Scene) allocatePlayerEntryLocked(actor *SceneActor, useConfiguredSpawn bool) {
	if actor == nil {
		return
	}
	if s.navigationGrid == nil && (!useConfiguredSpawn || len(s.playerSpawnPoints) == 0) {
		return
	}
	currentX, currentY := actor.Position()
	x, y := currentX, currentY
	if useConfiguredSpawn {
		x, y = s.preferredPlayerSpawnCoordLocked(x, y, actor.ID())
	}
	resolvedX, resolvedY := s.resolveAvailableEntryCoordLocked(x, y, actor.ID())
	if resolvedX == currentX && resolvedY == currentY {
		return
	}
	actor.SetPosition(resolvedX, resolvedY)
	actor.SetSpawnPosition(resolvedX, resolvedY)
	actor.resetSyncRevisions()
}

func (s *Scene) preferredPlayerSpawnCoordLocked(fallbackX, fallbackY int, excludedActorID string) (int, int) {
	if len(s.playerSpawnPoints) == 0 {
		return fallbackX, fallbackY
	}
	for _, coord := range s.playerSpawnPoints {
		if !s.coordWalkableLocked(coord.X, coord.Y) || s.hasAliveActorAtLocked(coord.X, coord.Y, excludedActorID) {
			continue
		}
		return coord.X, coord.Y
	}
	return s.playerSpawnPoints[0].X, s.playerSpawnPoints[0].Y
}

func (s *Scene) resolveAvailableEntryCoordLocked(preferredX, preferredY int, excludedActorID string) (int, int) {
	if !s.hasAliveActorAtLocked(preferredX, preferredY, excludedActorID) && s.coordWalkableLocked(preferredX, preferredY) {
		return preferredX, preferredY
	}

	if s.navigationGrid != nil {
		return s.resolveAvailableGridCoordLocked(preferredX, preferredY, excludedActorID)
	}
	return preferredX, preferredY
}

func (s *Scene) resolveAvailableGridCoordLocked(preferredX, preferredY int, excludedActorID string) (int, int) {
	if s.navigationGrid == nil {
		return preferredX, preferredY
	}

	bestDistance := -1
	bestX, bestY := preferredX, preferredY
	for y := 0; y < s.navigationGrid.Height; y++ {
		for x := 0; x < s.navigationGrid.Width; x++ {
			if !s.coordWalkableLocked(x, y) || s.hasAliveActorAtLocked(x, y, excludedActorID) {
				continue
			}
			distance := abs(preferredX-x) + abs(preferredY-y)
			if bestDistance == -1 ||
				distance < bestDistance ||
				(distance == bestDistance && (x < bestX || (x == bestX && y < bestY))) {
				bestDistance = distance
				bestX, bestY = x, y
			}
		}
	}
	if bestDistance == -1 {
		return preferredX, preferredY
	}
	return bestX, bestY
}

func (s *Scene) coordWalkableLocked(x, y int) bool {
	if s.navigationGrid == nil {
		return true
	}
	coord := navigation.Coord{X: x, Y: y}
	return s.navigationGrid.InBounds(coord) && !s.navigationGrid.Blocked(coord)
}

func (s *Scene) newSwarmAttackerLocked(snapshot swarm.GroupSnapshot) *SceneActor {
	spawnX, spawnY := 0, 0
	for _, unit := range snapshot.Units {
		if !unit.Alive {
			continue
		}
		spawnX = unit.SpawnPoint.X
		spawnY = unit.SpawnPoint.Y
		break
	}
	return newSceneActor(sceneActorConfig{
		id:     snapshot.GroupID,
		kind:   ActorKindMonster,
		x:      spawnX,
		y:      spawnY,
		spawnX: spawnX,
		spawnY: spawnY,
		maxHP:  snapshot.UnitMaxHP,
		hp:     snapshot.UnitMaxHP,
		alive:  snapshot.AliveCount > 0,
	})
}

func (s *Scene) applyEffectDamageLocked(sourceID, targetID, effectID string, damage int) bool {
	target := s.actors[targetID]
	if target == nil || !target.Alive() || damage <= 0 {
		return false
	}
	var source *SceneActor
	if sourceID != "" {
		source = s.actors[sourceID]
	}
	if source == nil {
		source = target
	}
	return s.applyAttackLocked(sourceID, source, AttackCommand{
		TargetID: targetID,
		Kind:     CombatActionSkill,
		EffectID: effectID,
		Damage:   damage,
	})
}

func (s *Scene) applyAttackLocked(actorID string, actor *SceneActor, attack AttackCommand) bool {
	if actor == nil {
		return false
	}
	target := s.actors[attack.TargetID]
	if target == nil {
		return false
	}
	result, ok := s.combat.Resolve(s, attack.action(actorID, actor, target))
	if target == nil || !ok || !result.Applied {
		return false
	}
	if actor != nil && actor.Kind() == ActorKindPlayer && target.Kind() == ActorKindMonster && !result.Missed && !result.Immune {
		s.addThreatLocked(target.ID(), actor.ID(), max(1, result.Damage))
	}

	remaining, died, barrierAbsorbed, absorbed, remainingBarrier, remainingShield := 0, false, 0, 0, 0, 0
	if result.FatalProtected {
		var preventedDamage int
		remaining, died, barrierAbsorbed, absorbed, remainingBarrier, remainingShield, preventedDamage = target.ApplyDamageDetailedWithFloor(result.Damage, result.ShieldPenetrated, 1)
		if result.PreventedDamage == 0 {
			result.PreventedDamage = preventedDamage
		}
	} else {
		remaining, died, barrierAbsorbed, absorbed, remainingBarrier, remainingShield, _ = target.ApplyDamageDetailedWithFloor(result.Damage, result.ShieldPenetrated, 0)
	}
	attackerKind := ActorKind("")
	if actor != nil {
		attackerKind = actor.Kind()
	}
	s.emitEventLocked(ActorAttackedEvent{
		AttackerID:       actorID,
		AttackerKind:     attackerKind,
		TargetID:         attack.TargetID,
		TargetKind:       target.Kind(),
		Kind:             attack.actionKind(),
		SkillID:          attack.SkillID,
		EffectID:         attack.EffectID,
		Damage:           result.Damage,
		Mitigated:        result.Mitigated,
		BlockedDamage:    result.BlockedDamage,
		GlancingDamage:   result.GlancingDamage,
		PreventedDamage:  result.PreventedDamage,
		BarrierAbsorbed:  barrierAbsorbed,
		Absorbed:         absorbed,
		ShieldPenetrated: result.ShieldPenetrated,
		RemainingBarrier: remainingBarrier,
		RemainingShield:  remainingShield,
		RemainingHealth:  remaining,
		Missed:           result.Missed,
		Immune:           result.Immune,
		Blocked:          result.Blocked,
		PerfectBlocked:   result.PerfectBlocked,
		Glancing:         result.Glancing,
		Executed:         result.Executed,
		FatalProtected:   result.FatalProtected,
		BarrierBroken:    result.BarrierBroken,
		ShieldBroken:     result.ShieldBroken,
		Tags:             result.Tags(),
		Critical:         result.Critical,
		Formula:          result.Formula,
	})
	if died {
		s.clearThreatLocked(target.ID())
		x, y := target.Position()
		s.emitEventLocked(ActorDiedEvent{
			ActorID:    attack.TargetID,
			TemplateID: target.TemplateID(),
			Kind:       target.Kind(),
			X:          x,
			Y:          y,
		})
	}
	return true
}

// applyHealLocked 执行一次治疗结算，并返回是否真正产生了权威效果。
// 目标不存在、已死亡或治疗量非正时返回 false，供命令观察者区分"行动被拒绝"。
func (s *Scene) applyHealLocked(actorID string, actor *SceneActor, heal HealCommand) bool {
	target := s.actors[heal.TargetID]
	if target == nil || !target.Alive() || heal.Amount <= 0 {
		return false
	}
	remaining := target.ApplyHealing(heal.Amount)
	casterKind := ActorKind("")
	if actor != nil {
		casterKind = actor.Kind()
	}
	s.emitEventLocked(ActorHealedEvent{
		CasterID:        actorID,
		CasterKind:      casterKind,
		TargetID:        heal.TargetID,
		TargetKind:      target.Kind(),
		EffectID:        heal.EffectID,
		Amount:          heal.Amount,
		RemainingHealth: remaining,
		Formula:         heal.Formula,
	})
	return true
}

// applyShieldLocked 执行一次护盾结算，并返回是否真正产生了权威效果。
// 目标不存在、已死亡或护盾量非正时返回 false，供命令观察者区分"行动被拒绝"。
func (s *Scene) applyShieldLocked(actorID string, actor *SceneActor, shield ShieldCommand) bool {
	target := s.actors[shield.TargetID]
	if target == nil || !target.Alive() || shield.Amount <= 0 {
		return false
	}
	layer := shield.Layer
	if layer == "" {
		layer = ShieldLayerNormal
	}
	remainingShield := 0
	remainingBarrier := 0
	switch layer {
	case ShieldLayerBarrier:
		remainingBarrier = target.ApplyBarrier(shield.Amount)
		remainingShield = target.Shield()
	default:
		remainingShield = target.ApplyShield(shield.Amount)
		remainingBarrier = target.Barrier()
	}
	casterKind := ActorKind("")
	if actor != nil {
		casterKind = actor.Kind()
	}
	s.emitEventLocked(ActorShieldedEvent{
		CasterID:         actorID,
		CasterKind:       casterKind,
		TargetID:         shield.TargetID,
		TargetKind:       target.Kind(),
		Layer:            layer,
		EffectID:         shield.EffectID,
		Amount:           shield.Amount,
		RemainingBarrier: remainingBarrier,
		RemainingShield:  remainingShield,
	})
	return true
}

func (s *Scene) addThreatLocked(ownerID, targetID string, amount int) {
	if ownerID == "" || targetID == "" || amount <= 0 {
		return
	}
	if s.actors[ownerID] == nil || s.actors[targetID] == nil {
		return
	}

	table := s.threatTables[ownerID]
	if table == nil {
		table = make(map[string]int)
		s.threatTables[ownerID] = table
	}
	table[targetID] += amount
}

func (s *Scene) clearThreatLocked(actorID string) {
	delete(s.threatTables, actorID)
	for ownerID, table := range s.threatTables {
		delete(table, actorID)
		if len(table) == 0 {
			delete(s.threatTables, ownerID)
		}
	}
}

func (s *Scene) emitEventLocked(event Event) {
	if s.closed {
		return
	}
	update := SceneEvent{
		Version: s.version.Add(1),
		Event:   event,
	}
	s.recordEventWindowLocked(update)
	select {
	case s.events <- update:
	default:
		s.droppedEvents.Add(1)
	}
}

func (s *Scene) recordEventWindowLocked(event SceneEvent) {
	if s.eventWindowSize <= 0 {
		s.eventWindow = nil
		return
	}
	s.eventWindow = append(s.eventWindow, event)
	s.trimEventWindowLocked()
}

func (s *Scene) trimEventWindowLocked() {
	if s.eventWindowSize <= 0 {
		s.eventWindow = nil
		return
	}
	if len(s.eventWindow) <= s.eventWindowSize {
		return
	}
	start := len(s.eventWindow) - s.eventWindowSize
	s.eventWindow = append([]SceneEvent(nil), s.eventWindow[start:]...)
}

func (s *Scene) eventPosition(event Event) (int, int, bool) {
	switch v := event.(type) {
	case SwarmRegisteredEvent:
		if v.Anchor != nil {
			return v.Anchor.X, v.Anchor.Y, true
		}
		return s.swarmEventAnchor(v.GroupID)
	case SwarmRemovedEvent:
		if v.Anchor != nil {
			return v.Anchor.X, v.Anchor.Y, true
		}
		return s.swarmEventAnchor(v.GroupID)
	case SwarmBehaviorUpdatedEvent:
		return s.swarmEventAnchor(v.GroupID)
	case SwarmDamagedEvent:
		return swarmAnchor(v.State)
	case ActorEnteredEvent:
		return v.X, v.Y, true
	case ActorLeftEvent:
		return v.X, v.Y, true
	case ActorMovedEvent:
		return v.X, v.Y, true
	case ActorCastStartedEvent:
		if caster := s.Actor(v.CasterID); caster != nil {
			x, y := caster.Position()
			return x, y, true
		}
	case ActorCastInterruptedEvent:
		if caster := s.Actor(v.CasterID); caster != nil {
			x, y := caster.Position()
			return x, y, true
		}
	case ActorCastCompletedEvent:
		if caster := s.Actor(v.CasterID); caster != nil {
			x, y := caster.Position()
			return x, y, true
		}
	case ActorAttackedEvent:
		if target := s.Actor(v.TargetID); target != nil {
			x, y := target.Position()
			return x, y, true
		}
		if attacker := s.Actor(v.AttackerID); attacker != nil {
			x, y := attacker.Position()
			return x, y, true
		}
	case ActorDiedEvent:
		return v.X, v.Y, true
	case ActorHealedEvent:
		if target := s.Actor(v.TargetID); target != nil {
			x, y := target.Position()
			return x, y, true
		}
	case ActorShieldedEvent:
		if target := s.Actor(v.TargetID); target != nil {
			x, y := target.Position()
			return x, y, true
		}
	case ActorRevivedEvent:
		return v.X, v.Y, true
	}
	return 0, 0, false
}

// swarmEventAnchor 统一从场景当前怪群状态推导事件锚点。
// AOI 过滤只需要一个稳定整点，因此这里收敛到“首个存活单位，否则首个出生点”的最小口径。
func (s *Scene) swarmEventAnchor(groupID string) (int, int, bool) {
	s.mu.RLock()
	group := s.swarms[groupID]
	if group == nil {
		s.mu.RUnlock()
		return 0, 0, false
	}
	snapshot := group.Snapshot()
	s.mu.RUnlock()
	return swarmAnchor(snapshot)
}

func swarmAnchor(snapshot swarm.GroupSnapshot) (int, int, bool) {
	for _, unit := range snapshot.Units {
		if !unit.Alive {
			continue
		}
		return unit.SpawnPoint.X, unit.SpawnPoint.Y, true
	}
	if len(snapshot.SpawnPoints) > 0 {
		return snapshot.SpawnPoints[0].X, snapshot.SpawnPoints[0].Y, true
	}
	return 0, 0, false
}

func swarmAnchorPoint(snapshot swarm.GroupSnapshot) *swarm.Point {
	x, y, ok := swarmAnchor(snapshot)
	if !ok {
		return nil
	}
	point := swarm.Point{X: x, Y: y}
	return &point
}
