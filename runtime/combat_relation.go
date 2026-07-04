package runtime

import (
	"errors"

	"github.com/QTTQ/nano-masterai/guild"
	"github.com/QTTQ/nano-masterai/social"
	"github.com/QTTQ/nano-masterai/world"
)

// CombatRelationReason 表示一次战斗关系裁定的结果原因。
// 这层原因用于把 MMO 常见的安全区、同队保护和敌对关系判断统一收敛成稳定语义。
type CombatRelationReason string

const (
	// CombatRelationReasonUnknownTarget 表示当前目标尚未解析到场景 Actor，运行时暂时不在关系层拒绝。
	CombatRelationReasonUnknownTarget CombatRelationReason = "unknown_target"
	// CombatRelationReasonScenePlayerCombatDisabled 表示当前场景禁用玩家互殴。
	CombatRelationReasonScenePlayerCombatDisabled CombatRelationReason = "scene_player_combat_disabled"
	// CombatRelationReasonSamePartyProtected 表示双方属于同一队伍，命中队伍保护。
	CombatRelationReasonSamePartyProtected CombatRelationReason = "same_party_protected"
	// CombatRelationReasonSameGuildProtected 表示双方属于同一公会，命中公会保护。
	CombatRelationReasonSameGuildProtected CombatRelationReason = "same_guild_protected"
	// CombatRelationReasonNonHostilePlayer 表示双方不是敌对玩家关系，当前不允许直接互殴。
	CombatRelationReasonNonHostilePlayer CombatRelationReason = "non_hostile_player"
	// CombatRelationReasonHostilePlayer 表示双方已建立敌对玩家关系，允许互殴。
	CombatRelationReasonHostilePlayer CombatRelationReason = "hostile_player"
	// CombatRelationReasonPlayerVsMonster 表示玩家攻击怪物，默认允许。
	CombatRelationReasonPlayerVsMonster CombatRelationReason = "player_vs_monster"
	// CombatRelationReasonMonsterVsPlayer 表示怪物攻击玩家，默认允许。
	CombatRelationReasonMonsterVsPlayer CombatRelationReason = "monster_vs_player"
	// CombatRelationReasonDefaultAllowed 表示当前未命中特殊限制，保持默认允许。
	CombatRelationReasonDefaultAllowed CombatRelationReason = "default_allowed"
)

// CombatRelationDecision 表示一次战斗关系裁定结果。
// 这个结构适合给攻击、技能目标校验和 GM/排障层统一消费。
type CombatRelationDecision struct {
	Allowed      bool                 `json:"allowed"`
	Reason       CombatRelationReason `json:"reason,omitempty"`
	AttackerID   string               `json:"attackerId,omitempty"`
	TargetID     string               `json:"targetId,omitempty"`
	AttackerKind world.ActorKind      `json:"attackerKind,omitempty"`
	TargetKind   world.ActorKind      `json:"targetKind,omitempty"`
}

// CombatRelation 返回当前运行时里攻击者与目标之间的战斗关系裁定结果。
// 它用于把攻击许可规则从具体攻击实现里抽离出来，方便后续扩展阵营、队伍友伤和场景战斗策略。
func (r *Runtime) CombatRelation(attackerID, targetID string) (CombatRelationDecision, error) {
	playerCtx := r.gateway.Player(attackerID)
	if playerCtx == nil {
		return CombatRelationDecision{}, errors.New("player not found")
	}
	zoneID, sceneID := playerCtx.Location()
	scene := r.world.Scene(zoneID, sceneID)
	if scene == nil {
		return CombatRelationDecision{}, errors.New("scene not found")
	}
	return r.combatRelationInScene(scene, attackerID, targetID), nil
}

func (r *Runtime) combatRelationInScene(scene *world.Scene, attackerID, targetID string) CombatRelationDecision {
	decision := CombatRelationDecision{
		Allowed:    false,
		Reason:     CombatRelationReasonUnknownTarget,
		AttackerID: attackerID,
		TargetID:   targetID,
	}
	if scene == nil {
		return decision
	}

	attacker := scene.Actor(attackerID)
	target := scene.Actor(targetID)
	if attacker == nil || target == nil {
		decision.Allowed = true
		return decision
	}

	decision.AttackerKind = attacker.Kind()
	decision.TargetKind = target.Kind()

	switch {
	case attacker.Kind() == world.ActorKindPlayer && target.Kind() == world.ActorKindPlayer:
		if !scene.PlayerCombatEnabled() {
			decision.Reason = CombatRelationReasonScenePlayerCombatDisabled
			return decision
		}
		if party, ok := r.social.PartyOfPlayer(attackerID); ok && stringSliceContains(party.Members, targetID) {
			decision.Reason = CombatRelationReasonSamePartyProtected
			return decision
		}
		if guildInfo, ok := r.guild.GuildOfPlayer(attackerID); ok && guildContainsPlayer(guildInfo, targetID) {
			decision.Reason = CombatRelationReasonSameGuildProtected
			return decision
		}
		if r.social.Relation(attackerID, targetID) != social.RelationHostile {
			decision.Reason = CombatRelationReasonNonHostilePlayer
			return decision
		}
		decision.Allowed = true
		decision.Reason = CombatRelationReasonHostilePlayer
		return decision
	case attacker.Kind() == world.ActorKindPlayer && target.Kind() == world.ActorKindMonster:
		decision.Allowed = true
		decision.Reason = CombatRelationReasonPlayerVsMonster
		return decision
	case attacker.Kind() == world.ActorKindMonster && target.Kind() == world.ActorKindPlayer:
		decision.Allowed = true
		decision.Reason = CombatRelationReasonMonsterVsPlayer
		return decision
	default:
		decision.Allowed = true
		decision.Reason = CombatRelationReasonDefaultAllowed
		return decision
	}
}

func guildContainsPlayer(guildInfo guild.Guild, targetID string) bool {
	for _, member := range guildInfo.Members {
		if member.PlayerID == targetID {
			return true
		}
	}
	return false
}

func stringSliceContains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
