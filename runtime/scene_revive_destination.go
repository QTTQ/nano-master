package runtime

import "strings"

// SetSceneReviveDestination 设置某个场景的默认复活落点。
// 当玩家没有单独配置复活点时，运行时会优先回退到这里定义的墓地或安全区落点。
func (r *Runtime) SetSceneReviveDestination(zoneID, sceneID string, destination ReviveDestination) {
	key := sceneReviveDestinationKey(zoneID, sceneID)
	if key == "" {
		return
	}
	r.reviveDestinationMu.Lock()
	defer r.reviveDestinationMu.Unlock()
	r.sceneReviveDestinationSetLocked(key, zoneID, sceneID, destination)
}

// ClearSceneReviveDestination 清理某个场景的默认复活落点。
func (r *Runtime) ClearSceneReviveDestination(zoneID, sceneID string) {
	key := sceneReviveDestinationKey(zoneID, sceneID)
	if key == "" {
		return
	}
	r.reviveDestinationMu.Lock()
	defer r.reviveDestinationMu.Unlock()
	delete(r.sceneReviveDestinations, key)
}

// SceneReviveDestination 返回某个场景当前配置的默认复活落点。
func (r *Runtime) SceneReviveDestination(zoneID, sceneID string) (ReviveDestination, bool) {
	key := sceneReviveDestinationKey(zoneID, sceneID)
	if key == "" {
		return ReviveDestination{}, false
	}
	r.reviveDestinationMu.RLock()
	defer r.reviveDestinationMu.RUnlock()
	destination, ok := r.sceneReviveDestinations[key]
	return destination, ok
}

func (r *Runtime) resolveReviveDestination(playerID, zoneID, sceneID string) (ReviveDestination, bool) {
	if destination, ok := r.PlayerReviveDestination(playerID); ok {
		return destination, true
	}
	return r.SceneReviveDestination(zoneID, sceneID)
}

// inheritSceneReviveDestination 把模板场景的默认复活落点复制到新场景。
// 这个入口主要用于副本实例化，让模板场景声明过的复活语义能自动落到实例场景，
// 从而避免每次创建副本都手工重新配置一次。
func (r *Runtime) inheritSceneReviveDestination(zoneID, fromSceneID, toSceneID string) {
	fromKey := sceneReviveDestinationKey(zoneID, fromSceneID)
	toKey := sceneReviveDestinationKey(zoneID, toSceneID)
	if fromKey == "" || toKey == "" || fromKey == toKey {
		return
	}

	r.reviveDestinationMu.Lock()
	defer r.reviveDestinationMu.Unlock()

	if _, ok := r.sceneReviveDestinations[toKey]; ok {
		return
	}
	destination, ok := r.sceneReviveDestinations[fromKey]
	if !ok {
		return
	}
	r.sceneReviveDestinationSetLocked(toKey, zoneID, toSceneID, destination)
}

func (r *Runtime) sceneReviveDestinationSetLocked(key, zoneID, sceneID string, destination ReviveDestination) {
	if destination.ZoneID == "" {
		destination.ZoneID = zoneID
	}
	if destination.SceneID == "" {
		destination.SceneID = sceneID
	}
	r.sceneReviveDestinations[key] = destination
}

func sceneReviveDestinationKey(zoneID, sceneID string) string {
	zoneID = strings.TrimSpace(zoneID)
	sceneID = strings.TrimSpace(sceneID)
	if zoneID == "" || sceneID == "" {
		return ""
	}
	return zoneID + ":" + sceneID
}
