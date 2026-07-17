package world

import "sync"

// Zone 表示世界中的一个区域或分片。
type Zone struct {
	mu     sync.RWMutex
	id     string
	scenes map[string]*Scene
}

// NewZone 创建区域实例。
func NewZone(id string) *Zone {
	return &Zone{
		id:     id,
		scenes: map[string]*Scene{},
	}
}

// ID 返回区域 ID。
func (z *Zone) ID() string {
	return z.id
}

// AddScene 向区域注册场景。
func (z *Zone) AddScene(scene *Scene) {
	if scene == nil {
		return
	}
	z.mu.Lock()
	defer z.mu.Unlock()
	z.scenes[scene.id] = scene
}

// RemoveScene 从区域中移除一个场景。
// 这个入口用于副本房间关闭后的回收，避免世界查询继续命中已结束实例。
func (z *Zone) RemoveScene(id string) {
	z.mu.Lock()
	defer z.mu.Unlock()
	delete(z.scenes, id)
}

// Scene 返回指定 ID 的场景。
func (z *Zone) Scene(id string) *Scene {
	z.mu.RLock()
	defer z.mu.RUnlock()
	return z.scenes[id]
}

// Scenes 返回当前区域中的所有场景快照。
func (z *Zone) Scenes() []*Scene {
	z.mu.RLock()
	defer z.mu.RUnlock()

	scenes := make([]*Scene, 0, len(z.scenes))
	for _, scene := range z.scenes {
		scenes = append(scenes, scene)
	}
	return scenes
}
