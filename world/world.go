package world

import "sync"

// World 是世界状态根节点。
// 它负责维护所有 Zone，并提供跨 Zone 的查询入口。
type World struct {
	mu    sync.RWMutex
	zones map[string]*Zone
}

// NewWorld 创建世界实例。
func NewWorld() *World {
	return &World{zones: map[string]*Zone{}}
}

// AddZone 注册一个 Zone。
func (w *World) AddZone(zone *Zone) {
	if zone == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.zones[zone.id] = zone
}

// Zone 返回指定 ID 的 Zone。
func (w *World) Zone(id string) *Zone {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.zones[id]
}

// Scene 按 Zone 和 Scene ID 查询场景。
func (w *World) Scene(zoneID, sceneID string) *Scene {
	w.mu.RLock()
	zone := w.zones[zoneID]
	w.mu.RUnlock()
	if zone == nil {
		return nil
	}
	return zone.Scene(sceneID)
}

// Zones 返回当前世界中的所有区域快照。
func (w *World) Zones() []*Zone {
	w.mu.RLock()
	defer w.mu.RUnlock()

	zones := make([]*Zone, 0, len(w.zones))
	for _, zone := range w.zones {
		zones = append(zones, zone)
	}
	return zones
}
