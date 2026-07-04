package runtime

import (
	"errors"

	"github.com/QTTQ/nano-masterai/world/swarm"
)

// RegisterSceneSwarm 向指定场景注册一个 scene-owned 轻量怪群。
// 这里只负责挂载权威状态，不会顺带开启 swarm 战斗驱动；自动索敌与攻击需要显式调用 InstallSceneSwarmCombatDriver。
func (r *Runtime) RegisterSceneSwarm(zoneID, sceneID string, group *swarm.Group) error {
	scene := r.world.Scene(zoneID, sceneID)
	if scene == nil {
		return errors.New("scene not found")
	}
	return scene.RegisterSwarm(group)
}

// DamageSceneSwarm 对指定场景中的怪群施加伤害。
// 这里必须委托 Scene 的安全驱动面，避免运行时直接拿内部 Group 指针绕过场景边界。
func (r *Runtime) DamageSceneSwarm(zoneID, sceneID, groupID string, amount int) (swarm.DamageResult, error) {
	scene := r.world.Scene(zoneID, sceneID)
	if scene == nil {
		return swarm.DamageResult{}, errors.New("scene not found")
	}
	return scene.ApplySwarmDamage(groupID, amount)
}

// SceneSwarmSnapshot 返回指定场景中某个怪群的当前稳定快照。
// 缺失场景或怪群时返回显式错误，方便上层脚本区分定位失败和空状态。
func (r *Runtime) SceneSwarmSnapshot(zoneID, sceneID, groupID string) (swarm.GroupSnapshot, error) {
	scene := r.world.Scene(zoneID, sceneID)
	if scene == nil {
		return swarm.GroupSnapshot{}, errors.New("scene not found")
	}
	snapshot, ok := scene.SwarmSnapshot(groupID)
	if !ok {
		return swarm.GroupSnapshot{}, errors.New("swarm group not found")
	}
	return snapshot, nil
}
