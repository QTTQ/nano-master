package loot

import (
	"time"

	"github.com/QTTQ/nano-masterai/economy"
)

// SceneDropStatus 表示一个场景掉落当前所处的生命周期阶段。
type SceneDropStatus string

const (
	// SceneDropStatusAvailable 表示掉落仍在场景中，等待玩家拾取。
	SceneDropStatusAvailable SceneDropStatus = "available"
	// SceneDropStatusPicked 表示掉落已经被某个玩家成功拾取。
	SceneDropStatusPicked SceneDropStatus = "picked"
	// SceneDropStatusExpired 表示掉落已超时回收，不再允许拾取。
	SceneDropStatusExpired SceneDropStatus = "expired"
)

// SceneDrop 表示一个已经落在场景中的奖励实体。
// 它把归属、拾取规则、奖励内容和生命周期状态收敛到同一模型，方便运行时、广播和补发系统共用。
type SceneDrop struct {
	DropID            string          `json:"dropId"`
	ZoneID            string          `json:"zoneId"`
	SceneID           string          `json:"sceneId"`
	OwnerPlayerID     string          `json:"ownerPlayerId,omitempty"`
	EligiblePlayerIDs []string        `json:"eligiblePlayerIds,omitempty"`
	Reward            economy.Reward  `json:"reward"`
	Mode              AllocationMode  `json:"mode,omitempty"`
	PickupRule        PickupRule      `json:"pickupRule,omitempty"`
	Status            SceneDropStatus `json:"status"`
	SpawnedAt         time.Time       `json:"spawnedAt"`
	ExpiresAt         time.Time       `json:"expiresAt,omitempty"`
	PickedByPlayerID  string          `json:"pickedByPlayerId,omitempty"`
	PickedAt          time.Time       `json:"pickedAt,omitempty"`
	ExpiredAt         time.Time       `json:"expiredAt,omitempty"`
}

// CanPickup 判断指定玩家当前是否满足拾取资格。
// 这里只做掉落本身的规则判断，场景位置和在线状态由运行时在外层补充校验。
func (d SceneDrop) CanPickup(playerID string) bool {
	if d.Status != SceneDropStatusAvailable || playerID == "" {
		return false
	}

	switch d.PickupRule {
	case PickupRuleFree:
		return true
	case PickupRuleEligibleOnly:
		if len(d.EligiblePlayerIDs) == 0 {
			return d.OwnerPlayerID != "" && d.OwnerPlayerID == playerID
		}
		return containsSceneDropPlayer(d.EligiblePlayerIDs, playerID)
	case PickupRuleOwnerOnly, PickupRuleBound:
		if d.OwnerPlayerID != "" {
			return d.OwnerPlayerID == playerID
		}
		return containsSceneDropPlayer(d.EligiblePlayerIDs, playerID)
	default:
		if d.OwnerPlayerID != "" {
			return d.OwnerPlayerID == playerID
		}
		return containsSceneDropPlayer(d.EligiblePlayerIDs, playerID)
	}
}

func containsSceneDropPlayer(players []string, playerID string) bool {
	for _, candidate := range players {
		if candidate == playerID {
			return true
		}
	}
	return false
}
