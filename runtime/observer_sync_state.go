package runtime

const defaultObserverSyncFrameWindowSize = 32

type observerObjectState struct {
	layer     InterestLayer
	revisions ObserverObjectRevisions
}

// observerSyncState 缓存单个观察者已经下发过的兴趣层、对象修订号和帧窗口。
// 这层状态既要支撑按字段增量判断，也要在断线恢复时判断哪些缓存帧仍然可靠可回放。
type observerSyncState struct {
	playerID         string
	interestRevision uint64
	objects          map[string]observerObjectState
	frameWindow      []ObserverSyncFrame
	frameWindowSize  int
	frameWindowValid bool
}

func newObserverSyncState(playerID string) *observerSyncState {
	return &observerSyncState{
		playerID:         playerID,
		objects:          map[string]observerObjectState{},
		frameWindowSize:  defaultObserverSyncFrameWindowSize,
		frameWindowValid: true,
	}
}

// InterestRevision 返回当前观察者兴趣集合对应的修订号。
// 只要对象进出视野或兴趣层发生变化，调用方就可以用它判断旧游标是否仍然可复用。
func (s *observerSyncState) InterestRevision() uint64 {
	if s == nil {
		return 0
	}
	return s.interestRevision
}

// MarkSent 记录某个对象最近一次已经下发给观察者的兴趣层和字段修订号。
// 当同一对象切换到新的兴趣层时，需要推进兴趣修订号，避免旧游标误判为仍然有效。
func (s *observerSyncState) MarkSent(objectID string, layer InterestLayer, revisions ObserverObjectRevisions) {
	if s == nil || objectID == "" {
		return
	}

	current, ok := s.objects[objectID]
	if ok && current.layer != layer {
		s.interestRevision++
	}

	s.objects[objectID] = observerObjectState{
		layer:     layer,
		revisions: revisions,
	}
}

// RemoveObject 显式清理观察者对某个对象的缓存状态。
// 目标离开后重进、同 ID 复用或修订号回退时，调用方可以先清理缓存，保证后续重新按完整增量下发。
func (s *observerSyncState) RemoveObject(objectID string) {
	if s == nil || objectID == "" {
		return
	}

	if _, ok := s.objects[objectID]; !ok {
		return
	}
	delete(s.objects, objectID)
	s.interestRevision++
}

// PendingRevisions 比较最新对象修订号与已发送缓存，只返回仍需下发的字段修订。
// 对象缓存不存在时会把所有非零修订视为待发送，确保对象重进或缓存重置后不会吞掉更新。
func (s *observerSyncState) PendingRevisions(objectID string, latest ObserverObjectRevisions) ObserverObjectRevisions {
	if s == nil || objectID == "" {
		return ObserverObjectRevisions{}
	}

	current := s.objects[objectID].revisions
	delta := ObserverObjectRevisions{}
	if latest.Transform > current.Transform {
		delta.Transform = latest.Transform
	}
	if latest.Vital > current.Vital {
		delta.Vital = latest.Vital
	}
	if latest.Combat > current.Combat {
		delta.Combat = latest.Combat
	}
	if latest.Presence > current.Presence {
		delta.Presence = latest.Presence
	}
	if latest.Swarm > current.Swarm {
		delta.Swarm = latest.Swarm
	}
	if latest.Private > current.Private {
		delta.Private = latest.Private
	}
	return delta
}

// AppendFrame 追加一帧新的观察者同步缓存。
// 帧版本必须严格单调递增；一旦发现乱序或重复，整个窗口会被标记为不可靠，后续拒绝回放。
func (s *observerSyncState) AppendFrame(frame ObserverSyncFrame) {
	if s == nil {
		return
	}

	if len(s.frameWindow) > 0 {
		last := s.frameWindow[len(s.frameWindow)-1]
		if frame.FrameVersion <= last.FrameVersion {
			s.frameWindowValid = false
		}
	}

	s.frameWindow = append(s.frameWindow, frame)
	if len(s.frameWindow) <= s.frameWindowSize {
		return
	}

	start := len(s.frameWindow) - s.frameWindowSize
	trimmed := make([]ObserverSyncFrame, s.frameWindowSize)
	copy(trimmed, s.frameWindow[start:])
	s.frameWindow = trimmed
}

// FramesAfter 返回某个帧版本之后仍然可靠的回放窗口。
// 只要窗口曾出现乱序、重复或请求版本已经掉出窗口，就返回 ok=false，避免对外暴露不可信的回放结果。
func (s *observerSyncState) FramesAfter(frameVersion uint64) ([]ObserverSyncFrame, bool) {
	if s == nil || len(s.frameWindow) == 0 {
		return nil, false
	}
	if !s.frameWindowValid {
		return nil, false
	}

	oldest := s.frameWindow[0].FrameVersion
	if oldest > 0 && frameVersion+1 < oldest {
		return nil, false
	}

	frames := make([]ObserverSyncFrame, 0, len(s.frameWindow))
	for _, frame := range s.frameWindow {
		if frame.FrameVersion > frameVersion {
			frames = append(frames, frame)
		}
	}
	return frames, true
}
