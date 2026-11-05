package runtime

import "github.com/QTTQ/nano-master/world"

type sceneReplayWindow map[uint64]sceneReplayRecord

type sceneReplayRecord struct {
	delivered map[string]struct{}
}

type playerSceneSyncCollector struct {
	zoneID       string
	sceneID      string
	connectionID string
	collector    *sceneSyncCollector
}

func sceneReplayKey(zoneID, sceneID string) string {
	return zoneID + ":" + sceneID
}

func (r *Runtime) ensureSceneSyncCollector(zoneID, sceneID, playerID string) *sceneSyncCollector {
	if r == nil || playerID == "" {
		return nil
	}
	if value, ok := r.sceneSyncCollectors.Load(playerID); ok {
		entry, ok := value.(*playerSceneSyncCollector)
		if ok && entry != nil && entry.zoneID == zoneID && entry.sceneID == sceneID && entry.collector != nil {
			entry.collector.setZoneID(zoneID)
			return entry.collector
		}
	}

	collector := newSceneSyncCollector(playerID, r.SceneSyncConfig())
	collector.setZoneID(zoneID)
	r.sceneSyncCollectors.Store(playerID, &playerSceneSyncCollector{
		zoneID:       zoneID,
		sceneID:      sceneID,
		connectionID: r.playerConnectionID(playerID),
		collector:    collector,
	})
	return collector
}

// playerConnectionID 返回玩家当前绑定连接的 ID，用于给收敛器标记会话归属。
// 玩家已不在网关上时返回空串，这种收敛器只会由显式会话清理回收。
func (r *Runtime) playerConnectionID(playerID string) string {
	if r == nil || r.gateway == nil || playerID == "" {
		return ""
	}
	if playerCtx := r.gateway.Player(playerID); playerCtx != nil {
		return playerCtx.ConnectionID()
	}
	return ""
}

// deleteSceneSyncCollector 释放指定玩家的观察者收敛器。
// 收敛器以玩家为键且持有单场景可见集与回放窗口，玩家断线或换场景后必须显式删除，
// 否则历史会话状态会一直留在运行时里，重连时还可能被错误复用。
func (r *Runtime) deleteSceneSyncCollector(playerID string) {
	if r == nil || playerID == "" {
		return
	}
	r.sceneSyncCollectors.Delete(playerID)
}

// deleteSceneSyncCollectorIfCurrent 只删除本次派发实际持有的那一个观察者收敛器。
// 断线清理与重连可能并发，按玩家 ID 直接删除会误删刚建立的新会话收敛器，
// 因此这里用 CompareAndDelete 只回收指针仍然一致的条目。
func (r *Runtime) deleteSceneSyncCollectorIfCurrent(playerID string, collector *sceneSyncCollector) {
	if r == nil || playerID == "" || collector == nil {
		return
	}
	if value, ok := r.sceneSyncCollectors.Load(playerID); ok {
		if entry, ok := value.(*playerSceneSyncCollector); ok && entry != nil && entry.collector == collector {
			r.sceneSyncCollectors.CompareAndDelete(playerID, entry)
		}
	}
}

// deleteSceneSyncCollectorForConnection 只回收属于指定连接会话的观察者收敛器。
// 断线清理与重连可能并发，新连接重建的收敛器带有新的连接 ID，
// 旧会话清理按连接 ID 精确匹配，不会误删刚重连建立的新实例。
func (r *Runtime) deleteSceneSyncCollectorForConnection(playerID, connectionID string) {
	if r == nil || playerID == "" {
		return
	}
	value, ok := r.sceneSyncCollectors.Load(playerID)
	if !ok {
		return
	}
	entry, ok := value.(*playerSceneSyncCollector)
	if !ok || entry == nil || entry.connectionID != connectionID {
		return
	}
	r.sceneSyncCollectors.CompareAndDelete(playerID, entry)
}

// deleteSceneSyncCollectorsForScene 释放指定场景下所有玩家的观察者收敛器。
// 场景销毁后这些收敛器的场景引用与回放窗口都不再有意义，继续保留只会泄漏内存。
// 使用 CompareAndDelete 只删除本次遍历看到的条目，避免误删场景销毁过程中刚重连生成的新收敛器。
func (r *Runtime) deleteSceneSyncCollectorsForScene(zoneID, sceneID string) {
	if r == nil || zoneID == "" || sceneID == "" {
		return
	}

	type staleCollector struct {
		playerID string
		entry    *playerSceneSyncCollector
	}
	stale := make([]staleCollector, 0)
	r.sceneSyncCollectors.Range(func(key, value any) bool {
		playerID, ok := key.(string)
		if !ok || playerID == "" {
			return true
		}
		entry, ok := value.(*playerSceneSyncCollector)
		if !ok || entry == nil || entry.zoneID != zoneID || entry.sceneID != sceneID {
			return true
		}
		stale = append(stale, staleCollector{playerID: playerID, entry: entry})
		return true
	})
	for _, item := range stale {
		r.sceneSyncCollectors.CompareAndDelete(item.playerID, item.entry)
	}
}

func (r *Runtime) resetSceneSyncCollector(zoneID, sceneID, playerID string, scene *world.Scene) *sceneSyncCollector {
	if r == nil || playerID == "" || scene == nil {
		return nil
	}

	var frameVersion uint64
	if value, ok := r.sceneSyncCollectors.Load(playerID); ok {
		if entry, ok := value.(*playerSceneSyncCollector); ok && entry != nil && entry.collector != nil {
			frameVersion = entry.collector.currentFrameVersion()
		}
	}

	collector := newSceneSyncCollector(playerID, r.SceneSyncConfig())
	collector.setZoneID(zoneID)
	collector.setFrameVersion(frameVersion)
	collector.resetToScene(scene)
	r.sceneSyncCollectors.Store(playerID, &playerSceneSyncCollector{
		zoneID:       zoneID,
		sceneID:      sceneID,
		connectionID: r.playerConnectionID(playerID),
		collector:    collector,
	})
	return collector
}

// resetToScene 把观察者收敛器重置到当前权威场景视图。
// 它用于重连快照纠偏或 live delta 失真后的复位，确保后续增量以新的权威基线继续累计。
func (c *sceneSyncCollector) resetToScene(scene *world.Scene) {
	if c == nil || scene == nil {
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	c.state = newObserverSyncState(c.observerID)
	observerX, observerY, observerVisible := sceneSyncObserverPosition(scene, c.observerID)
	view := scene.SyncView()
	for _, actor := range view.Actors {
		if actor.ActorID == "" || actor.ActorID == c.observerID {
			continue
		}
		if !scene.CanObserveActor(c.observerID, actor.ActorID) {
			continue
		}
		if !observerVisible {
			continue
		}
		c.state.MarkSent(actor.ActorID, c.classifyLayer(scene, observerX, observerY, actor.X, actor.Y), worldActorRevisions(actor.Revisions))
	}
	for _, swarmState := range view.Swarms {
		layer, ok := c.classifySwarmLayer(scene, observerVisible, observerX, observerY, swarmState)
		if !ok {
			continue
		}
		c.state.MarkSent(swarmObjectID(swarmState.GroupID), layer, ObserverObjectRevisions{
			Swarm: swarmState.Revisions.Summary,
		})
	}
	c.lastSceneVersion = scene.SyncVersion()
	c.bootstrapped = true
	c.needsSnapshotCorrection = false
	c.snapshotCorrectionReason = ""
}

// hasObserverFrameWindow 返回当前玩家在指定场景里是否已经积累过可回放的观察者差量帧。
// 只有命中过 live delta 主路径的玩家，确认链路才需要继续坚持新协议并走 snapshot_correction。
func (r *Runtime) hasObserverFrameWindow(zoneID, sceneID, playerID string) bool {
	collector := r.ensureSceneSyncCollector(zoneID, sceneID, playerID)
	if collector == nil {
		return false
	}
	return collector.hasReplayFrames()
}

// buildObserverSnapshotCorrection 把现有权威快照包装成观察者同步协议里的纠偏帧。
// 这样客户端在 observer delta 主路径下发生窗口 miss 时，不需要再切回旧 event/snapshot 壳。
func (r *Runtime) buildObserverSnapshotCorrection(zoneID, sceneID, playerID string, scene *world.Scene) (ObserverSyncFrame, error) {
	authoritative, err := r.buildAuthoritativeStateSync(playerID)
	if err != nil {
		return ObserverSyncFrame{}, err
	}

	frame := ObserverSyncFrame{
		ProtocolVersion: r.SceneSyncConfig().ProtocolVersion,
		SyncMode:        ObserverSyncModeSnapshotCorrection,
		ZoneID:          zoneID,
		SceneID:         sceneID,
	}
	if scene != nil {
		frame.ServerTick = scene.TickCount()
	}
	if collector := r.ensureSceneSyncCollector(zoneID, sceneID, playerID); collector != nil {
		frame.FrameVersion = collector.currentFrameVersion() + 1
		frame.BaseVersion = collector.currentFrameVersion()
		frame.InterestRevision = collector.interestRevision()
	}
	if authoritative.Snapshot != nil {
		snapshot := *authoritative.Snapshot
		frame.Snapshot = &snapshot
		frame.SceneVersion = snapshot.Version
	}
	if authoritative.PlayerState != nil {
		frame.PlayerState = authoritative.PlayerState
	}
	return frame, nil
}

// observerDecisionEnvelopeFromFrame 为兼容旧诊断接口，把观察者帧里的最后一条事件投影回统一同步壳。
// 运行时真实下发的仍然是 ObserverSyncFrame，这里只给决策摘要和旧测试继续读取核心事件信息。
func observerDecisionEnvelopeFromFrame(frame ObserverSyncFrame) world.SyncEnvelope {
	if len(frame.Events) == 0 {
		return world.SyncEnvelope{}
	}

	last := frame.Events[len(frame.Events)-1]
	return world.SyncEnvelope{
		Kind:        world.SyncKindEvent,
		ZoneID:      frame.ZoneID,
		SceneID:     frame.SceneID,
		Version:     last.Version,
		Tick:        frame.ServerTick,
		EventType:   last.Type,
		Event:       last.Event,
		PlayerState: frame.PlayerState,
	}
}

func (r *Runtime) recordSceneReplayDelivery(zoneID, sceneID string, scene *world.Scene, version uint64, delivered []string) {
	if scene == nil || version == 0 {
		return
	}

	status := scene.EventWindowStatus()
	key := sceneReplayKey(zoneID, sceneID)

	r.sceneReplayMu.Lock()
	defer r.sceneReplayMu.Unlock()

	window := r.sceneReplayWindows[key]
	if window == nil {
		window = sceneReplayWindow{}
	}
	record := sceneReplayRecord{delivered: make(map[string]struct{}, len(delivered))}
	for _, playerID := range delivered {
		if playerID == "" {
			continue
		}
		record.delivered[playerID] = struct{}{}
	}
	window[version] = record
	trimSceneReplayWindow(window, status)
	if len(window) == 0 {
		delete(r.sceneReplayWindows, key)
		return
	}
	r.sceneReplayWindows[key] = window
}

// recordSceneReplayDeliveryForPlayer 在单个玩家成功收到 legacy event 后立即记账。
// 这样确认链路即使紧跟在 live push 后面，也能看到这条事件确实投递给了该观察者。
func (r *Runtime) recordSceneReplayDeliveryForPlayer(zoneID, sceneID string, scene *world.Scene, version uint64, playerID string) {
	if playerID == "" {
		return
	}
	r.recordSceneReplayDelivery(zoneID, sceneID, scene, version, []string{playerID})
}

func (r *Runtime) wasSceneReplayDeliveredToPlayer(zoneID, sceneID string, version uint64, playerID string) bool {
	if zoneID == "" || sceneID == "" || version == 0 || playerID == "" {
		return false
	}

	r.sceneReplayMu.Lock()
	defer r.sceneReplayMu.Unlock()

	window := r.sceneReplayWindows[sceneReplayKey(zoneID, sceneID)]
	record, ok := window[version]
	if !ok {
		return false
	}
	_, delivered := record.delivered[playerID]
	return delivered
}

func trimSceneReplayWindow(window sceneReplayWindow, status world.EventWindowStatus) {
	if len(window) == 0 {
		return
	}
	if status.StoredEvents == 0 || status.ConfiguredSize <= 0 {
		clear(window)
		return
	}
	for version := range window {
		if version < status.OldestVersion || version > status.NewestVersion {
			delete(window, version)
		}
	}
}
