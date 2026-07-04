package runtime

import (
	"strings"

	"github.com/QTTQ/nano-masterai/matchmaking"
	"github.com/QTTQ/nano-masterai/world"
)

// InstanceResetPlayerPlacementMode 表示副本重置后玩家回位时采用的策略。
// 这里先只保留保位、回出生点和固定回位点三种模式，避免过早扩成通用脚本系统。
type InstanceResetPlayerPlacementMode string

const (
	// InstanceResetPlayerPlacementKeep 表示副本重置时保留玩家当前位置。
	InstanceResetPlayerPlacementKeep InstanceResetPlayerPlacementMode = "keep"
	// InstanceResetPlayerPlacementSpawn 表示副本重置时按场景出生点序列重新分配玩家位置。
	InstanceResetPlayerPlacementSpawn InstanceResetPlayerPlacementMode = "spawn"
	// InstanceResetPlayerPlacementFixed 表示副本重置时把玩家送到指定坐标附近的可用格子。
	InstanceResetPlayerPlacementFixed InstanceResetPlayerPlacementMode = "fixed"
)

// InstanceResetPlayerPlacementPolicy 描述一个场景在副本重置时对玩家采用的回位策略。
// X/Y 仅在 fixed 模式下生效；spawn 和 keep 会忽略这两个字段。
type InstanceResetPlayerPlacementPolicy struct {
	Mode InstanceResetPlayerPlacementMode `json:"mode,omitempty"`
	X    int                              `json:"x,omitempty"`
	Y    int                              `json:"y,omitempty"`
}

// SetSceneInstanceResetPlayerPlacement 设置某个场景的副本重置玩家回位策略。
// 模板场景上的策略会在实例创建时继承到实例场景，便于业务只配置一次。
func (r *Runtime) SetSceneInstanceResetPlayerPlacement(zoneID, sceneID string, policy InstanceResetPlayerPlacementPolicy) {
	key := sceneInstanceResetPlacementKey(zoneID, sceneID)
	if key == "" {
		return
	}
	if policy.Mode == "" {
		policy.Mode = InstanceResetPlayerPlacementSpawn
	}
	r.instanceResetPlacementMu.Lock()
	defer r.instanceResetPlacementMu.Unlock()
	r.sceneInstanceResetPlacements[key] = policy
}

// ClearSceneInstanceResetPlayerPlacement 清理某个场景的副本重置玩家回位策略。
// 清理后，该场景会退回默认策略：优先按出生点回位，否则保留当前位置。
func (r *Runtime) ClearSceneInstanceResetPlayerPlacement(zoneID, sceneID string) {
	key := sceneInstanceResetPlacementKey(zoneID, sceneID)
	if key == "" {
		return
	}
	r.instanceResetPlacementMu.Lock()
	defer r.instanceResetPlacementMu.Unlock()
	delete(r.sceneInstanceResetPlacements, key)
}

// SceneInstanceResetPlayerPlacement 返回某个场景当前使用的副本重置玩家回位策略。
func (r *Runtime) SceneInstanceResetPlayerPlacement(zoneID, sceneID string) (InstanceResetPlayerPlacementPolicy, bool) {
	key := sceneInstanceResetPlacementKey(zoneID, sceneID)
	if key == "" {
		return InstanceResetPlayerPlacementPolicy{}, false
	}
	r.instanceResetPlacementMu.RLock()
	defer r.instanceResetPlacementMu.RUnlock()
	policy, ok := r.sceneInstanceResetPlacements[key]
	return policy, ok
}

func (r *Runtime) resolveSceneInstanceResetPlayerPlacement(zoneID, sceneID string) (InstanceResetPlayerPlacementPolicy, bool) {
	return r.SceneInstanceResetPlayerPlacement(zoneID, sceneID)
}

// inheritSceneInstanceResetPlayerPlacement 把模板场景的回位策略复制到新实例场景。
// 这样业务可以只在模板场景定义“重置回营地/出生点”的语义，不需要每次实例化后重复设置。
func (r *Runtime) inheritSceneInstanceResetPlayerPlacement(zoneID, fromSceneID, toSceneID string) {
	fromKey := sceneInstanceResetPlacementKey(zoneID, fromSceneID)
	toKey := sceneInstanceResetPlacementKey(zoneID, toSceneID)
	if fromKey == "" || toKey == "" || fromKey == toKey {
		return
	}

	r.instanceResetPlacementMu.Lock()
	defer r.instanceResetPlacementMu.Unlock()

	if _, ok := r.sceneInstanceResetPlacements[toKey]; ok {
		return
	}
	policy, ok := r.sceneInstanceResetPlacements[fromKey]
	if !ok {
		return
	}
	r.sceneInstanceResetPlacements[toKey] = policy
}

func sceneInstanceResetPlacementKey(zoneID, sceneID string) string {
	zoneID = strings.TrimSpace(zoneID)
	sceneID = strings.TrimSpace(sceneID)
	if zoneID == "" || sceneID == "" {
		return ""
	}
	return zoneID + ":" + sceneID
}

func (r *Runtime) resetInstancePlayersAfterEncounterReset(instance matchmaking.Instance, scene *world.Scene) {
	if r == nil || scene == nil {
		return
	}

	policy, ok := r.resolveSceneInstanceResetPlayerPlacement(instance.ZoneID, instance.SceneID)
	if !ok {
		if len(scene.PlayerSpawnPoints()) > 0 {
			policy = InstanceResetPlayerPlacementPolicy{Mode: InstanceResetPlayerPlacementSpawn}
		} else {
			policy = InstanceResetPlayerPlacementPolicy{Mode: InstanceResetPlayerPlacementKeep}
		}
	}

	for _, playerID := range instance.PlayerIDs {
		r.preparePlayerForInstanceEncounterReset(scene, playerID, policy)
	}
}

// preparePlayerForInstanceEncounterReset 统一收敛副本重置后单个玩家的恢复动作。
// 这里把旧 MoveTo、未完成施法、回位和一次强制状态校正放到同一条权威路径，避免重开逻辑散落到多个入口后逐步失配。
func (r *Runtime) preparePlayerForInstanceEncounterReset(scene *world.Scene, playerID string, policy InstanceResetPlayerPlacementPolicy) {
	if r == nil || scene == nil || strings.TrimSpace(playerID) == "" {
		return
	}

	r.clearMoveTask(playerID)
	scene.DiscardPendingCommandsForActor(playerID)
	r.InterruptSkillCast(playerID, "instance_reset")

	switch policy.Mode {
	case InstanceResetPlayerPlacementFixed:
		scene.RepositionPlayer(playerID, policy.X, policy.Y, true)
	case InstanceResetPlayerPlacementSpawn:
		scene.RepositionPlayerToSpawn(playerID)
	case InstanceResetPlayerPlacementKeep:
	default:
	}

	if r.Player(playerID) == nil {
		return
	}
	_, _ = r.ForceStateSyncCorrectionDetailed(playerID)
}
