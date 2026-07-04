package runtime

import (
	"errors"

	"github.com/QTTQ/nano-masterai/world"
)

// InstallSceneSwarmCombatDriver 为指定场景显式安装轻量怪群战斗驱动。
// 这里刻意不接入默认启动链路，避免旧场景在未确认配置前被统一开启 swarm 自动攻击。
// 当前只保证“重复调用 runtime 安装入口”是幂等的；如果业务已经手工 scene.AddDriver(world.NewSwarmCombatDriver())，
// runtime 侧无法探测到这个外部 driver，因此仍可能出现重复驱动。
func (r *Runtime) InstallSceneSwarmCombatDriver(zoneID, sceneID string) error {
	scene := r.world.Scene(zoneID, sceneID)
	if scene == nil {
		return errors.New("scene not found")
	}
	r.ensureSceneSwarmCombatDriver(scene)
	return nil
}

// ensureSceneSwarmCombatDriver 确保 runtime 安装链路对同一个场景只注入一个 swarm 战斗驱动。
// 幂等保护只覆盖 runtime 自己记录过的安装动作，不覆盖场景外部手工追加的同类 driver。
func (r *Runtime) ensureSceneSwarmCombatDriver(scene *world.Scene) {
	if scene == nil {
		return
	}
	if _, loaded := r.sceneSwarmCombatDrivers.LoadOrStore(scene, struct{}{}); loaded {
		return
	}
	scene.AddDriver(world.NewSwarmCombatDriver())
}
