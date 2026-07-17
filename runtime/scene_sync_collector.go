package runtime

import (
	"sync"

	"github.com/QTTQ/nano-master/world"
	"github.com/QTTQ/nano-master/world/swarm"
)

const defaultSceneSyncEventLimit = 32
const defaultSceneSyncCoreRadius = 8
const defaultSceneSyncNearRadius = 16
const swarmObjectIDPrefix = "swarm:"

// SceneSyncConfig 描述场景同步收敛器的最小运行参数。
// 它把协议版本、兴趣层半径和压力阈值统一收口，避免 runtime 在多个入口重复维护默认值。
type SceneSyncConfig struct {
	ProtocolVersion int
	EventLimit      int
	CoreRadius      int
	NearRadius      int
	FarRadius       int
	Pressure        SceneSyncPressureConfig
}

// sceneSyncCollector 负责把场景权威状态收敛成单观察者可消费的增量帧。
// 它只做可见集比较、字段修订号比较和事件过滤，不负责网络发送与会话管理。
type sceneSyncCollector struct {
	mu                       sync.Mutex
	zoneID                   string
	observerID               string
	config                   SceneSyncConfig
	state                    *observerSyncState
	frameVersion             uint64
	lastSceneVersion         uint64
	bootstrapped             bool
	needsSnapshotCorrection  bool
	snapshotCorrectionReason string
	forcedPressure           SceneSyncPressure
}

func newSceneSyncCollector(observerID string, config SceneSyncConfig) *sceneSyncCollector {
	config = normalizeSceneSyncConfig(config)
	return &sceneSyncCollector{
		observerID: observerID,
		config:     config,
		state:      newObserverSyncState(observerID),
	}
}

// BuildFrame 基于当前场景状态构建一帧观察者增量同步结果。
// 首帧会把当前可见对象放进 Enter；之后只有对象进出、字段修订号变化或可见事件出现时才产出新帧。
func (c *sceneSyncCollector) BuildFrame(scene *world.Scene) (ObserverSyncFrame, bool) {
	if c == nil || scene == nil {
		return ObserverSyncFrame{}, false
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	events := make([]ObserverEventView, 0)
	eventWindowHit := true
	if c.bootstrapped {
		if recent, ok := scene.RecentEventsAfter(c.lastSceneVersion, c.config.EventLimit); ok {
			for _, event := range recent {
				if sceneSyncEventDuplicatedByStructuredPayload(event.Event) {
					continue
				}
				if !scene.CanObserve(c.observerID, event.Event) {
					continue
				}
				events = append(events, ObserverEventView{
					Version: event.Version,
					Type:    event.Event.EventType(),
					Event:   event.Event,
				})
			}
			c.needsSnapshotCorrection = false
			c.snapshotCorrectionReason = ""
		} else {
			c.needsSnapshotCorrection = true
			c.snapshotCorrectionReason = "event_window_miss"
			c.bootstrapped = true
			return ObserverSyncFrame{}, false
		}
	}

	enter := make([]ObserverObjectView, 0)
	updates := make([]ObserverObjectView, 0)
	visible := make(map[string]struct{})
	observerX, observerY, observerVisible := sceneSyncObserverPosition(scene, c.observerID)

	for _, actor := range scene.SyncActors() {
		if actor.ActorID == "" || actor.ActorID == c.observerID {
			continue
		}
		if !scene.CanObserveActor(c.observerID, actor.ActorID) || !observerVisible {
			continue
		}

		layer := c.classifyLayer(scene, observerX, observerY, actor.X, actor.Y)
		visible[actor.ActorID] = struct{}{}
		latest := worldActorRevisions(actor.Revisions)
		previous, seen := c.state.objects[actor.ActorID]
		switch {
		case !seen:
			enter = append(enter, observerObjectViewFromActor(actor, layer, latest))
			c.state.MarkSent(actor.ActorID, layer, latest)
		case hasPendingObserverRevisions(c.state.PendingRevisions(actor.ActorID, latest)):
			view := observerObjectViewFromActor(actor, layer, latest)
			view.Revisions = c.state.PendingRevisions(actor.ActorID, latest)
			updates = append(updates, view)
			c.state.MarkSent(actor.ActorID, layer, latest)
		case previous.layer != layer:
			updates = append(updates, observerObjectViewFromActor(actor, layer, latest))
			c.state.MarkSent(actor.ActorID, layer, latest)
		default:
			c.state.MarkSent(actor.ActorID, layer, latest)
		}
	}

	for _, swarmState := range scene.SyncSwarms() {
		objectID := swarmObjectID(swarmState.GroupID)
		layer, ok := c.classifySwarmLayer(scene, observerVisible, observerX, observerY, swarmState)
		if !ok {
			continue
		}
		anchor := observedSwarmAnchor(observerX, observerY, swarmState)

		visible[objectID] = struct{}{}
		latest := ObserverObjectRevisions{
			Swarm: swarmState.Revisions.Summary,
		}
		previous, seen := c.state.objects[objectID]
		switch {
		case !seen:
			enter = append(enter, observerObjectViewFromSwarm(objectID, layer, swarmState, latest, anchor))
			c.state.MarkSent(objectID, layer, latest)
		case hasPendingObserverRevisions(c.state.PendingRevisions(objectID, latest)):
			view := observerObjectViewFromSwarm(objectID, layer, swarmState, latest, anchor)
			view.Revisions = c.state.PendingRevisions(objectID, latest)
			updates = append(updates, view)
			c.state.MarkSent(objectID, layer, latest)
		case previous.layer != layer:
			updates = append(updates, observerObjectViewFromSwarm(objectID, layer, swarmState, latest, anchor))
			c.state.MarkSent(objectID, layer, latest)
		default:
			c.state.MarkSent(objectID, layer, latest)
		}
	}

	leave := make([]ObserverObjectLeave, 0)
	for objectID := range c.state.objects {
		if _, ok := visible[objectID]; ok {
			continue
		}
		leave = append(leave, ObserverObjectLeave{ObjectID: objectID})
		c.state.RemoveObject(objectID)
	}

	currentSceneVersion := scene.SyncVersion()
	pressure := c.currentPressure(len(enter) + len(updates) + len(leave))
	if len(enter) == 0 && len(leave) == 0 && len(updates) == 0 && len(events) == 0 {
		if eventWindowHit {
			c.lastSceneVersion = currentSceneVersion
		}
		c.bootstrapped = true
		return ObserverSyncFrame{}, false
	}

	nextFrameVersion := c.frameVersion + 1
	frame := ObserverSyncFrame{
		ProtocolVersion:  c.config.ProtocolVersion,
		SyncMode:         ObserverSyncModeDeltaFrame,
		ZoneID:           c.zoneID,
		SceneID:          scene.ID(),
		ServerTick:       scene.TickCount(),
		Hints:            observerSyncHintsForPressure(pressure),
		SceneVersion:     currentSceneVersion,
		FrameVersion:     nextFrameVersion,
		BaseVersion:      c.frameVersion,
		InterestRevision: c.state.InterestRevision(),
		Enter:            enter,
		Leave:            leave,
		Updates:          updates,
		Events:           events,
	}

	c.frameVersion = nextFrameVersion
	c.lastSceneVersion = currentSceneVersion
	c.bootstrapped = true
	c.state.AppendFrame(frame)
	return frame, true
}

// NeedsSnapshotCorrection 返回当前观察者事件游标是否已经失去回放窗口覆盖。
// Task 4 可以用这个信号切到权威快照纠偏，而不是继续把缺口误判成“没有事件”。
func (c *sceneSyncCollector) NeedsSnapshotCorrection() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.needsSnapshotCorrection
}

// SnapshotCorrectionReason 返回当前纠偏信号的最小原因码。
// 这里先只暴露事件窗口 miss，后续如果加入更多回退原因，可以继续在这个入口扩展。
func (c *sceneSyncCollector) SnapshotCorrectionReason() string {
	if c == nil {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snapshotCorrectionReason
}

func (c *sceneSyncCollector) setZoneID(zoneID string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.zoneID = zoneID
}

func (c *sceneSyncCollector) hasReplayFrames() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.state.frameWindow) > 0
}

func (c *sceneSyncCollector) interestRevision() uint64 {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state.InterestRevision()
}

func (c *sceneSyncCollector) framesAfter(frameVersion uint64) ([]ObserverSyncFrame, bool) {
	if c == nil {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state.FramesAfter(frameVersion)
}

func (c *sceneSyncCollector) currentFrameVersion() uint64 {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.frameVersion
}

func (c *sceneSyncCollector) setFrameVersion(frameVersion uint64) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.frameVersion = frameVersion
}

func (c *sceneSyncCollector) forcePressure(pressure SceneSyncPressure) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.forcedPressure = pressure
}

func normalizeSceneSyncConfig(config SceneSyncConfig) SceneSyncConfig {
	if config.ProtocolVersion <= 0 {
		config.ProtocolVersion = 1
	}
	if config.EventLimit <= 0 {
		config.EventLimit = defaultSceneSyncEventLimit
	}
	if config.CoreRadius <= 0 {
		config.CoreRadius = defaultSceneSyncCoreRadius
	}
	if config.NearRadius <= 0 {
		config.NearRadius = defaultSceneSyncNearRadius
	}
	if config.NearRadius < config.CoreRadius {
		config.NearRadius = config.CoreRadius
	}
	if config.Pressure.BusyDirtyObjectThreshold <= 0 {
		if config.Pressure.HotDirtyObjectThreshold > 0 {
			config.Pressure.BusyDirtyObjectThreshold = maxInt(1, config.Pressure.HotDirtyObjectThreshold/2)
		} else {
			config.Pressure.BusyDirtyObjectThreshold = 24
		}
	}
	if config.Pressure.HotDirtyObjectThreshold <= 0 {
		config.Pressure.HotDirtyObjectThreshold = maxInt(config.Pressure.BusyDirtyObjectThreshold, 64)
	}
	if config.Pressure.HotDirtyObjectThreshold < config.Pressure.BusyDirtyObjectThreshold {
		config.Pressure.BusyDirtyObjectThreshold = config.Pressure.HotDirtyObjectThreshold
	}
	return config
}

func worldActorRevisions(revisions world.ActorSyncRevisions) ObserverObjectRevisions {
	return ObserverObjectRevisions{
		Transform: revisions.Position,
		Vital:     maxUint64(revisions.Health, revisions.Protection, revisions.Lifecycle),
		Presence:  revisions.Spawn,
	}
}

func observerObjectViewFromActor(actor world.SyncActorState, layer InterestLayer, revisions ObserverObjectRevisions) ObserverObjectView {
	return ObserverObjectView{
		ObjectID:  actor.ActorID,
		Kind:      actor.Kind,
		Layer:     layer,
		X:         actor.X,
		Y:         actor.Y,
		Health:    actor.Health,
		Barrier:   actor.Barrier,
		Shield:    actor.Shield,
		MaxHP:     actor.MaxHP,
		Alive:     actor.Alive,
		Revisions: revisions,
	}
}

func observerObjectViewFromSwarm(objectID string, layer InterestLayer, swarmState world.SyncSwarmState, revisions ObserverObjectRevisions, anchor ObservedSwarmAnchor) ObserverObjectView {
	return ObserverObjectView{
		ObjectID: objectID,
		Layer:    layer,
		Alive:    swarmState.AliveCount > 0,
		Swarm: &ObservedSwarmState{
			GroupID:         swarmState.GroupID,
			Anchor:          anchor,
			AliveCount:      swarmState.AliveCount,
			TotalCount:      swarmState.TotalCount,
			CurrentTargetID: swarmState.BehaviorState.CurrentTargetID,
			InCombat:        swarmState.BehaviorState.InCombat,
			AttackReady:     swarmState.BehaviorState.AttackReady,
			NextAttackTick:  swarmState.BehaviorState.NextAttackTick,
			Behavior:        swarmState.Behavior,
		},
		Revisions: revisions,
	}
}

func hasPendingObserverRevisions(revisions ObserverObjectRevisions) bool {
	return revisions.Transform > 0 ||
		revisions.Vital > 0 ||
		revisions.Combat > 0 ||
		revisions.Presence > 0 ||
		revisions.Swarm > 0 ||
		revisions.Private > 0
}

func maxUint64(values ...uint64) uint64 {
	var best uint64
	for _, value := range values {
		if value > best {
			best = value
		}
	}
	return best
}

func sceneSyncEventDuplicatedByStructuredPayload(event world.Event) bool {
	switch event.(type) {
	case world.ActorEnteredEvent, world.ActorLeftEvent, world.ActorMovedEvent:
		return true
	default:
		return false
	}
}

func (c *sceneSyncCollector) classifyLayer(scene *world.Scene, observerX, observerY, targetX, targetY int) InterestLayer {
	if c == nil {
		return InterestLayerCore
	}
	distance := squaredDistance(observerX, observerY, targetX, targetY)
	if distance <= c.config.CoreRadius*c.config.CoreRadius {
		return InterestLayerCore
	}
	if distance <= c.config.NearRadius*c.config.NearRadius {
		return InterestLayerNear
	}
	farRadius := c.config.FarRadius
	if farRadius <= 0 && scene != nil {
		farRadius = scene.AOIRadius()
	}
	if farRadius > 0 && distance <= farRadius*farRadius {
		return InterestLayerFar
	}
	return InterestLayerFar
}

func (c *sceneSyncCollector) classifySwarmLayer(scene *world.Scene, observerVisible bool, observerX, observerY int, swarmState world.SyncSwarmState) (InterestLayer, bool) {
	if c == nil || scene == nil || !observerVisible {
		return InterestLayerCore, false
	}
	anchorPoint, ok := nearestSwarmAnchorPoint(observerX, observerY, swarmState)
	if !ok {
		return InterestLayerCore, scene.AOIRadius() <= 0
	}
	if radius := scene.AOIRadius(); radius > 0 {
		if squaredDistance(observerX, observerY, anchorPoint.X, anchorPoint.Y) > radius*radius {
			return InterestLayerCore, false
		}
	}
	return c.classifyLayer(scene, observerX, observerY, anchorPoint.X, anchorPoint.Y), true
}

func (c *sceneSyncCollector) currentPressure(dirtyObjects int) SceneSyncPressure {
	if c == nil {
		return SceneSyncPressureNormal
	}
	if c.forcedPressure != "" {
		return c.forcedPressure
	}
	switch {
	case c.config.Pressure.HotDirtyObjectThreshold > 0 && dirtyObjects >= c.config.Pressure.HotDirtyObjectThreshold*2:
		return SceneSyncPressureCritical
	case dirtyObjects >= c.config.Pressure.HotDirtyObjectThreshold:
		return SceneSyncPressureHot
	case dirtyObjects >= c.config.Pressure.BusyDirtyObjectThreshold:
		return SceneSyncPressureBusy
	default:
		return SceneSyncPressureNormal
	}
}

func observedSwarmAnchor(observerX, observerY int, swarmState world.SyncSwarmState) ObservedSwarmAnchor {
	anchorPoint, ok := nearestSwarmAnchorPoint(observerX, observerY, swarmState)
	if !ok {
		return ObservedSwarmAnchor{}
	}
	return ObservedSwarmAnchor{X: anchorPoint.X, Y: anchorPoint.Y}
}

func nearestSwarmAnchorPoint(observerX, observerY int, swarmState world.SyncSwarmState) (swarm.Point, bool) {
	if len(swarmState.SpawnPoints) == 0 {
		return swarm.Point{}, false
	}

	best := swarmState.SpawnPoints[0]
	bestDistance := squaredDistance(observerX, observerY, best.X, best.Y)
	for i := 1; i < len(swarmState.SpawnPoints); i++ {
		candidate := swarmState.SpawnPoints[i]
		distance := squaredDistance(observerX, observerY, candidate.X, candidate.Y)
		if distance < bestDistance ||
			(distance == bestDistance && (candidate.X < best.X || (candidate.X == best.X && candidate.Y < best.Y))) {
			best = candidate
			bestDistance = distance
		}
	}
	return best, true
}

func observerSyncHintsForPressure(pressure SceneSyncPressure) ObserverSyncHints {
	hints := ObserverSyncHints{Pressure: pressure}
	switch pressure {
	case SceneSyncPressureBusy:
		hints.CoreIntervalMS = 50
		hints.NearIntervalMS = 100
		hints.FarIntervalMS = 200
	case SceneSyncPressureHot:
		hints.CoreIntervalMS = 50
		hints.NearIntervalMS = 120
		hints.FarIntervalMS = 260
	case SceneSyncPressureCritical:
		hints.CoreIntervalMS = 66
		hints.NearIntervalMS = 150
		hints.FarIntervalMS = 320
	default:
		hints.CoreIntervalMS = 50
		hints.NearIntervalMS = 80
		hints.FarIntervalMS = 140
	}
	return hints
}

func sceneSyncObserverPosition(scene *world.Scene, observerID string) (int, int, bool) {
	if scene == nil || observerID == "" {
		return 0, 0, false
	}
	observer := scene.Actor(observerID)
	if observer == nil {
		return 0, 0, false
	}
	x, y := observer.Position()
	return x, y, true
}

func squaredDistance(ax, ay, bx, by int) int {
	dx := ax - bx
	dy := ay - by
	return dx*dx + dy*dy
}

func swarmObjectID(groupID string) string {
	return swarmObjectIDPrefix + groupID
}

func maxInt(left, right int) int {
	if left > right {
		return left
	}
	return right
}
