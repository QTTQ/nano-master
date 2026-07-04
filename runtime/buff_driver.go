package runtime

import (
	"sync"
	"time"

	"github.com/QTTQ/nano-masterai/world"
)

type runtimeBuffDriver struct {
	runtime *Runtime
	mu      sync.Mutex
	lastRun map[string]time.Time
}

// Tick 在场景 Tick 中驱动周期 Buff 的伤害、治疗和过期清理。
// 它把 DOT/HOT 这类周期效果收口到统一驱动里，避免外部玩法层自己维护重复定时器。
func (d *runtimeBuffDriver) Tick(scene *world.Scene) {
	if d == nil || d.runtime == nil || scene == nil {
		return
	}

	now := time.Now()
	activeKeys := map[string]struct{}{}
	snapshot := scene.Snapshot()
	for _, actor := range snapshot.Actors {
		playerID := actor.ActorID
		entries := d.runtime.buffs.Snapshot(playerID)
		for _, entry := range entries {
			if !entry.ExpiresAt.IsZero() && now.After(entry.ExpiresAt) {
				_ = d.runtime.buffs.Remove(playerID, entry.BuffID)
				d.deleteLastRun(d.key(playerID, entry.BuffID))
				continue
			}
			if entry.PeriodicDamage <= 0 && entry.PeriodicHeal <= 0 {
				continue
			}

			key := d.key(playerID, entry.BuffID)
			activeKeys[key] = struct{}{}
			interval := entry.TickInterval
			if interval <= 0 {
				interval = scene.TickInterval()
			}
			if interval <= 0 {
				interval = time.Millisecond
			}
			if last, ok := d.lastRunAt(key); ok && now.Sub(last) < interval {
				continue
			}

			if entry.PeriodicDamage > 0 {
				scene.ApplyEffectDamage(entry.SourceID, playerID, entry.BuffID, entry.PeriodicDamage)
			}
			if entry.PeriodicHeal > 0 {
				scene.ApplyEffectHealing(entry.SourceID, playerID, entry.BuffID, entry.PeriodicHeal)
			}
			d.storeLastRun(key, now)
		}
	}
	d.cleanup(activeKeys)
}

func (r *Runtime) ensureSceneBuffDriver(scene *world.Scene) {
	if scene == nil {
		return
	}
	if _, loaded := r.sceneBuffDrivers.LoadOrStore(scene, struct{}{}); loaded {
		return
	}
	scene.AddDriver(&runtimeBuffDriver{
		runtime: r,
		lastRun: map[string]time.Time{},
	})
}

func (d *runtimeBuffDriver) key(playerID, buffID string) string {
	return playerID + "/" + buffID
}

func (d *runtimeBuffDriver) lastRunAt(key string) (time.Time, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()

	value, ok := d.lastRun[key]
	return value, ok
}

func (d *runtimeBuffDriver) storeLastRun(key string, value time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.lastRun[key] = value
}

func (d *runtimeBuffDriver) deleteLastRun(key string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.lastRun, key)
}

func (d *runtimeBuffDriver) cleanup(activeKeys map[string]struct{}) {
	d.mu.Lock()
	defer d.mu.Unlock()

	for key := range d.lastRun {
		if _, ok := activeKeys[key]; !ok {
			delete(d.lastRun, key)
		}
	}
}
