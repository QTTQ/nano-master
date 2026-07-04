package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/QTTQ/nano-masterai/buffs"
	"github.com/QTTQ/nano-masterai/world"
)

// CombatStage 表示玩家当前所处的统一战斗阶段。
// 它把施法、引导、控制和死亡这类高频瞬时态收敛成一个稳定枚举，方便快照、重连和排障统一消费。
type CombatStage string

const (
	// CombatStageIdle 表示当前没有施法、控制或死亡阻断，处于可行动空闲阶段。
	CombatStageIdle CombatStage = "idle"
	// CombatStageCasting 表示当前正处于技能前摇或读条阶段。
	CombatStageCasting CombatStage = "casting"
	// CombatStageChanneling 表示当前正处于引导型技能的持续结算阶段。
	CombatStageChanneling CombatStage = "channeling"
	// CombatStageControlled 表示当前动作被控制效果阻断。
	CombatStageControlled CombatStage = "controlled"
	// CombatStageDead 表示当前角色已经死亡。
	CombatStageDead CombatStage = "dead"
)

// CombatRecoveryReason 表示一次恢复类战斗观测的统一原因枚举。
// 它专门用于复活保护期等“阶段未变但恢复语义变化”的场景，避免外层继续解析裸字符串 reason。
type CombatRecoveryReason string

const (
	// CombatRecoveryReasonBroken 表示恢复是因为玩家主动出手而破除了保护期。
	CombatRecoveryReasonBroken CombatRecoveryReason = "broken"
	// CombatRecoveryReasonExpired 表示恢复是因为保护期自然到时结束。
	CombatRecoveryReasonExpired CombatRecoveryReason = "expired"
)

// CombatTransitionReasonType 表示结构化战斗迁移的统一原因类型。
// 它用于把死亡、复活、施法、引导、控制、移动和恢复这类高频原因收敛成稳定枚举，避免外层长期解析 reason 裸字符串。
type CombatTransitionReasonType string

const (
	// CombatTransitionReasonTypeDeath 表示死亡导致的阶段迁移。
	CombatTransitionReasonTypeDeath CombatTransitionReasonType = "death"
	// CombatTransitionReasonTypeNearDeath 表示濒死保护、保命等“本应死亡但被保住”的关键迁移语义。
	CombatTransitionReasonTypeNearDeath CombatTransitionReasonType = "near_death"
	// CombatTransitionReasonTypeImmunity 表示伤害免疫、免伤等“攻击命中但被完全免除”的关键迁移语义。
	CombatTransitionReasonTypeImmunity CombatTransitionReasonType = "immunity"
	// CombatTransitionReasonTypeDefenseBreak 表示护盾、屏障等防御层被击破的关键迁移语义。
	CombatTransitionReasonTypeDefenseBreak CombatTransitionReasonType = "defense_break"
	// CombatTransitionReasonTypeBlock 表示普通格挡、完美格挡这类防御裁定语义。
	CombatTransitionReasonTypeBlock CombatTransitionReasonType = "block"
	// CombatTransitionReasonTypeHitQuality 表示未命中、偏斜命中这类命中质量语义。
	CombatTransitionReasonTypeHitQuality CombatTransitionReasonType = "hit_quality"
	// CombatTransitionReasonTypeCritical 表示暴击命中这类高价值结果语义。
	CombatTransitionReasonTypeCritical CombatTransitionReasonType = "critical"
	// CombatTransitionReasonTypeExecution 表示处决这类直接终结目标的高价值结果语义。
	CombatTransitionReasonTypeExecution CombatTransitionReasonType = "execution"
	// CombatTransitionReasonTypeRevive 表示复活导致的阶段迁移。
	CombatTransitionReasonTypeRevive CombatTransitionReasonType = "revive"
	// CombatTransitionReasonTypeControl 表示控制进入、解除或控制型打断导致的阶段迁移。
	CombatTransitionReasonTypeControl CombatTransitionReasonType = "control"
	// CombatTransitionReasonTypeCast 表示普通施法阶段的开始、完成或打断。
	CombatTransitionReasonTypeCast CombatTransitionReasonType = "cast"
	// CombatTransitionReasonTypeChannel 表示引导阶段的开始或结束。
	CombatTransitionReasonTypeChannel CombatTransitionReasonType = "channel"
	// CombatTransitionReasonTypeMove 表示移动触发的阶段迁移或打断。
	CombatTransitionReasonTypeMove CombatTransitionReasonType = "move"
	// CombatTransitionReasonTypeRecovery 表示复活保护期等恢复类语义切换。
	CombatTransitionReasonTypeRecovery CombatTransitionReasonType = "recovery"
)

// CombatStateTransition 表示一次结构化战斗阶段迁移记录。
// 它用于给重连快照、GM 排障和事件回放稳定表达“为什么从一个阶段切到了另一个阶段”。
type CombatStateTransition struct {
	PlayerID       string                     `json:"playerId"`
	ZoneID         string                     `json:"zoneId,omitempty"`
	SceneID        string                     `json:"sceneId,omitempty"`
	FromStage      CombatStage                `json:"fromStage"`
	ToStage        CombatStage                `json:"toStage"`
	Reason         string                     `json:"reason"`
	ReasonType     CombatTransitionReasonType `json:"reasonType,omitempty"`
	ResultTags     []world.CombatTag          `json:"resultTags,omitempty"`
	RecoveryReason CombatRecoveryReason       `json:"recoveryReason,omitempty"`
	ActionSource   string                     `json:"actionSource,omitempty"`
	TargetID       string                     `json:"targetId,omitempty"`
	SkillID        string                     `json:"skillId,omitempty"`
	TriggeredAt    time.Time                  `json:"triggeredAt"`
}

// MarshalJSON 固定结构化战斗迁移记录的 JSON 契约。
// 这里显式输出原因类型、恢复原因和动作上下文字段，避免外部工具因为 omitempty 漂移而误判“字段不存在”与“字段为空”。
func (transition CombatStateTransition) MarshalJSON() ([]byte, error) {
	type jsonTransition struct {
		PlayerID       string                     `json:"playerId"`
		ZoneID         string                     `json:"zoneId,omitempty"`
		SceneID        string                     `json:"sceneId,omitempty"`
		FromStage      CombatStage                `json:"fromStage"`
		ToStage        CombatStage                `json:"toStage"`
		Reason         string                     `json:"reason"`
		ReasonType     CombatTransitionReasonType `json:"reasonType"`
		ResultTags     []world.CombatTag          `json:"resultTags"`
		RecoveryReason CombatRecoveryReason       `json:"recoveryReason"`
		ActionSource   string                     `json:"actionSource"`
		TargetID       string                     `json:"targetId"`
		SkillID        string                     `json:"skillId"`
		TriggeredAt    time.Time                  `json:"triggeredAt"`
	}

	return json.Marshal(jsonTransition{
		PlayerID:       transition.PlayerID,
		ZoneID:         transition.ZoneID,
		SceneID:        transition.SceneID,
		FromStage:      transition.FromStage,
		ToStage:        transition.ToStage,
		Reason:         transition.Reason,
		ReasonType:     transition.ReasonType,
		ResultTags:     cloneCombatResultTags(transition.ResultTags),
		RecoveryReason: transition.RecoveryReason,
		ActionSource:   transition.ActionSource,
		TargetID:       transition.TargetID,
		SkillID:        transition.SkillID,
		TriggeredAt:    transition.TriggeredAt,
	})
}

// CombatStateSnapshot 表示玩家当前可恢复的战斗瞬时态快照。
// 这一层专门承载控制、施法和冷却等 MMO 运行时里的短生命周期状态。
type CombatStateSnapshot struct {
	Stage                       CombatStage             `json:"stage,omitempty"`
	Controls                    []CombatControlSnapshot `json:"controls,omitempty"`
	Casting                     *SkillCastSnapshot      `json:"casting,omitempty"`
	ReviveCooldownUntil         time.Time               `json:"reviveCooldownUntil,omitempty"`
	ReviveProtectedUntil        time.Time               `json:"reviveProtectedUntil,omitempty"`
	SafeReviveActionLockedUntil time.Time               `json:"safeReviveActionLockedUntil,omitempty"`
	SharedCooldownReadyAt       time.Time               `json:"sharedCooldownReadyAt,omitempty"`
	SkillCooldownReadyAt        map[string]time.Time    `json:"skillCooldownReadyAt,omitempty"`
	LastTransition              *CombatStateTransition  `json:"lastTransition,omitempty"`
}

// CombatStageView 表示一个更适合上层直接消费的轻量战斗阶段视图。
// 它把“当前阶段”和“最近一次迁移”收敛到同一个稳定对象里，方便 GM、战报和排障层直接读取。
type CombatStageView struct {
	PlayerID       string                    `json:"playerId"`
	ZoneID         string                    `json:"zoneId,omitempty"`
	SceneID        string                    `json:"sceneId,omitempty"`
	Stage          CombatStage               `json:"stage,omitempty"`
	LastTransition *CombatStateTransition    `json:"lastTransition,omitempty"`
	RecoveryPolicy CombatStateRecoveryPolicy `json:"recoveryPolicy"`
}

// CombatStateRecoveryPolicy 描述战斗瞬时态在断线恢复或快照落盘回放时的默认恢复边界。
// 这层策略用于明确哪些状态会被视为“可恢复”，哪些状态会被主动清理，避免外部逻辑继续依赖隐式实现细节。
type CombatStateRecoveryPolicy struct {
	RestoreControls               bool `json:"restoreControls"`
	RestoreSkillCooldowns         bool `json:"restoreSkillCooldowns"`
	RestoreSharedCooldown         bool `json:"restoreSharedCooldown"`
	RestoreReviveCooldown         bool `json:"restoreReviveCooldown"`
	RestoreReviveProtection       bool `json:"restoreReviveProtection"`
	RestoreSafeReviveActionLock   bool `json:"restoreSafeReviveActionLock"`
	RestoreLastTransition         bool `json:"restoreLastTransition"`
	ClearActiveSkillCastOnRecover bool `json:"clearActiveSkillCastOnRecover"`
}

// MarshalJSON 清理战斗快照里的零值时间字段，避免状态同步里出现无意义的零时间字符串。
// 这样客户端只会看到真正生效的保护期和冷却截止时间，而不是 `"0001-01-01T00:00:00Z"` 这类噪声。
func (s CombatStateSnapshot) MarshalJSON() ([]byte, error) {
	type combatStateSnapshotJSON struct {
		Stage                       CombatStage             `json:"stage,omitempty"`
		Controls                    []CombatControlSnapshot `json:"controls,omitempty"`
		Casting                     *SkillCastSnapshot      `json:"casting,omitempty"`
		ReviveCooldownUntil         *time.Time              `json:"reviveCooldownUntil,omitempty"`
		ReviveProtectedUntil        *time.Time              `json:"reviveProtectedUntil,omitempty"`
		SafeReviveActionLockedUntil *time.Time              `json:"safeReviveActionLockedUntil,omitempty"`
		SharedCooldownReadyAt       *time.Time              `json:"sharedCooldownReadyAt,omitempty"`
		SkillCooldownReadyAt        map[string]time.Time    `json:"skillCooldownReadyAt,omitempty"`
		LastTransition              *CombatStateTransition  `json:"lastTransition,omitempty"`
	}

	payload := combatStateSnapshotJSON{
		Stage:          s.Stage,
		Controls:       s.Controls,
		Casting:        s.Casting,
		LastTransition: s.LastTransition,
	}
	if !s.ReviveProtectedUntil.IsZero() {
		until := s.ReviveProtectedUntil
		payload.ReviveProtectedUntil = &until
	}
	if !s.ReviveCooldownUntil.IsZero() {
		until := s.ReviveCooldownUntil
		payload.ReviveCooldownUntil = &until
	}
	if !s.SafeReviveActionLockedUntil.IsZero() {
		until := s.SafeReviveActionLockedUntil
		payload.SafeReviveActionLockedUntil = &until
	}
	if !s.SharedCooldownReadyAt.IsZero() {
		readyAt := s.SharedCooldownReadyAt
		payload.SharedCooldownReadyAt = &readyAt
	}
	if len(s.SkillCooldownReadyAt) > 0 {
		filtered := make(map[string]time.Time, len(s.SkillCooldownReadyAt))
		for skillID, readyAt := range s.SkillCooldownReadyAt {
			if readyAt.IsZero() {
				continue
			}
			filtered[skillID] = readyAt
		}
		if len(filtered) > 0 {
			payload.SkillCooldownReadyAt = filtered
		}
	}
	return json.Marshal(payload)
}

// CombatControlSnapshot 表示一条可恢复的控制效果快照。
// 当前阶段只保留会影响动作裁定和断线恢复的最小控制态字段。
type CombatControlSnapshot struct {
	BuffID      string            `json:"buffId"`
	SourceID    string            `json:"sourceId,omitempty"`
	Control     buffs.ControlKind `json:"control"`
	Priority    int               `json:"priority,omitempty"`
	Dispellable bool              `json:"dispellable,omitempty"`
	ExpiresAt   time.Time         `json:"expiresAt,omitempty"`
}

// SkillCastSnapshot 表示玩家当前进行中的施法快照。
// 它用于观测和保存施法上下文，但当前阶段默认不跨断线直接恢复未完成施法。
type SkillCastSnapshot struct {
	SkillID   string   `json:"skillId"`
	TargetID  string   `json:"targetId,omitempty"`
	TargetIDs []string `json:"targetIds,omitempty"`
	ManaCost  int      `json:"manaCost,omitempty"`
	AllowMove bool     `json:"allowMove,omitempty"`
	// Channeling 表示当前施法已经进入引导结算阶段，而不是仍停留在前摇或读条阶段。
	// 这个字段让重连载荷、HUD 恢复和 GM 排障不必再额外结合外层 Stage 去推断施法内部阶段。
	Channeling      bool          `json:"channeling,omitempty"`
	ChannelTicks    int           `json:"channelTicks,omitempty"`
	ChannelTotal    int           `json:"channelTotal,omitempty"`
	ChannelInterval time.Duration `json:"channelInterval,omitempty"`
	CompleteAt      time.Time     `json:"completeAt,omitempty"`
}

// BuildCombatStateSnapshot 构建一个玩家当前的战斗瞬时态快照。
// 业务层可以直接用它观察断线保存前的控制、施法和冷却状态。
func (r *Runtime) BuildCombatStateSnapshot(playerID string) CombatStateSnapshot {
	if playerID == "" {
		return CombatStateSnapshot{}
	}

	snapshot := CombatStateSnapshot{
		Stage:                       r.currentCombatStage(playerID),
		Controls:                    buildCombatControlSnapshots(r.buffs.Snapshot(playerID)),
		ReviveCooldownUntil:         r.ReviveCooldownUntil(playerID),
		ReviveProtectedUntil:        r.ReviveProtectionUntil(playerID),
		SafeReviveActionLockedUntil: r.SafeReviveActionLockedUntil(playerID),
		SharedCooldownReadyAt:       r.skills.SharedCooldownReadyAt(playerID),
		SkillCooldownReadyAt:        r.skills.CooldownSnapshot(playerID),
		LastTransition:              r.LastCombatStateTransition(playerID),
	}
	if casting := r.activeSkillCastSnapshot(playerID); casting != nil {
		snapshot.Casting = casting
	}
	return snapshot
}

// CombatStateRecoveryPolicy 返回运行时当前采用的战斗态恢复边界。
// 当前默认策略是：恢复控制态、冷却与保护期，但不直接恢复未完成施法，避免断线后把过期读条误恢复成活跃裁定。
func (r *Runtime) CombatStateRecoveryPolicy() CombatStateRecoveryPolicy {
	return defaultCombatStateRecoveryPolicy()
}

// CombatStageView 返回指定玩家当前的轻量战斗阶段视图。
// 这个入口适合 GM、房间排障和战报系统直接读取，不必每次都消费完整战斗快照。
func (r *Runtime) CombatStageView(playerID string) CombatStageView {
	view := CombatStageView{
		PlayerID:       playerID,
		Stage:          r.currentCombatStage(playerID),
		LastTransition: r.LastCombatStateTransition(playerID),
		RecoveryPolicy: r.CombatStateRecoveryPolicy(),
	}
	if playerCtx := r.gateway.Player(playerID); playerCtx != nil {
		view.ZoneID, view.SceneID = playerCtx.Location()
	}
	return view
}

// SceneCombatStageViews 返回指定场景内所有在线玩家的轻量战斗阶段视图。
// 返回结果会按玩家 ID 稳定排序，方便 UI、轮询器和快照对比直接消费。
func (r *Runtime) SceneCombatStageViews(zoneID, sceneID string) []CombatStageView {
	players := r.gateway.PlayersIn(zoneID, sceneID)
	if len(players) == 0 {
		return nil
	}
	playerIDs := make([]string, 0, len(players))
	for _, playerCtx := range players {
		if playerCtx == nil || playerCtx.ID() == "" {
			continue
		}
		playerIDs = append(playerIDs, playerCtx.ID())
	}
	if len(playerIDs) == 0 {
		return nil
	}
	sort.Strings(playerIDs)
	views := make([]CombatStageView, 0, len(playerIDs))
	for _, playerID := range playerIDs {
		view := r.CombatStageView(playerID)
		if view.PlayerID == "" {
			continue
		}
		views = append(views, view)
	}
	if len(views) == 0 {
		return nil
	}
	return views
}

func isEmptyCombatStateSnapshot(snapshot CombatStateSnapshot) bool {
	if snapshot.LastTransition != nil {
		return false
	}
	if snapshot.Stage != "" && snapshot.Stage != CombatStageIdle {
		return false
	}
	return len(snapshot.Controls) == 0 &&
		snapshot.Casting == nil &&
		snapshot.ReviveCooldownUntil.IsZero() &&
		snapshot.ReviveProtectedUntil.IsZero() &&
		snapshot.SafeReviveActionLockedUntil.IsZero() &&
		snapshot.SharedCooldownReadyAt.IsZero() &&
		len(snapshot.SkillCooldownReadyAt) == 0
}

func buildCombatControlSnapshots(entries map[string]buffs.Entry) []CombatControlSnapshot {
	if len(entries) == 0 {
		return nil
	}

	now := time.Now()
	keys := make([]string, 0, len(entries))
	for buffID, entry := range entries {
		if entry.Control == "" {
			continue
		}
		if !entry.ExpiresAt.IsZero() && !entry.ExpiresAt.After(now) {
			continue
		}
		keys = append(keys, buffID)
	}
	if len(keys) == 0 {
		return nil
	}
	sort.Strings(keys)

	snapshot := make([]CombatControlSnapshot, 0, len(keys))
	for _, buffID := range keys {
		entry := entries[buffID]
		snapshot = append(snapshot, CombatControlSnapshot{
			BuffID:      entry.BuffID,
			SourceID:    entry.SourceID,
			Control:     entry.Control,
			Priority:    entry.Priority,
			Dispellable: entry.Dispellable,
			ExpiresAt:   entry.ExpiresAt,
		})
	}
	return snapshot
}

func (r *Runtime) activeSkillCastSnapshot(playerID string) *SkillCastSnapshot {
	r.castMu.Lock()
	defer r.castMu.Unlock()

	cast := r.activeSkillCasts[playerID]
	if cast == nil {
		return nil
	}
	snapshot := cast.snapshot()
	return &snapshot
}

func (c *activeSkillCast) snapshot() SkillCastSnapshot {
	if c == nil {
		return SkillCastSnapshot{}
	}
	return SkillCastSnapshot{
		SkillID:         c.skillID,
		TargetID:        c.targetID,
		TargetIDs:       append([]string(nil), c.targetIDs...),
		ManaCost:        c.manaCost,
		AllowMove:       c.allowMove,
		Channeling:      c.channeling,
		ChannelTicks:    c.channelTicks,
		ChannelTotal:    c.channelTotal,
		ChannelInterval: c.channelInterval,
		CompleteAt:      c.completeAt,
	}
}

func (r *Runtime) restoreCombatStateSnapshot(playerID string, snapshot CombatStateSnapshot) error {
	if playerID == "" {
		return nil
	}

	policy := r.CombatStateRecoveryPolicy()
	if policy.ClearActiveSkillCastOnRecover {
		r.clearActiveSkillCast(playerID)
	}

	if policy.RestoreControls {
		if _, err := r.buffs.Dispel(playerID, buffs.DispelFilter{Category: buffs.CategoryControl}); err != nil {
			return err
		}

		now := time.Now()
		for _, control := range snapshot.Controls {
			if control.BuffID == "" || control.Control == "" {
				continue
			}
			if !control.ExpiresAt.IsZero() && !control.ExpiresAt.After(now) {
				continue
			}
			if err := r.buffs.Add(playerID, buffs.Entry{
				BuffID:      control.BuffID,
				SourceID:    control.SourceID,
				Category:    buffs.CategoryControl,
				Control:     control.Control,
				Priority:    control.Priority,
				Dispellable: control.Dispellable,
				ExpiresAt:   control.ExpiresAt,
			}); err != nil {
				return err
			}
		}
	}

	if policy.RestoreSkillCooldowns || policy.RestoreSharedCooldown {
		skillCooldowns := map[string]time.Time(nil)
		if policy.RestoreSkillCooldowns {
			skillCooldowns = snapshot.SkillCooldownReadyAt
		}
		sharedCooldownReadyAt := time.Time{}
		if policy.RestoreSharedCooldown {
			sharedCooldownReadyAt = snapshot.SharedCooldownReadyAt
		}
		r.skills.RestoreCooldownSnapshot(playerID, skillCooldowns, sharedCooldownReadyAt)
	}
	if policy.RestoreReviveCooldown {
		r.restoreReviveCooldown(playerID, snapshot.ReviveCooldownUntil)
	}
	if policy.RestoreReviveProtection {
		r.restoreReviveProtection(playerID, snapshot.ReviveProtectedUntil)
	}
	if policy.RestoreSafeReviveActionLock {
		r.restoreSafeReviveActionLock(playerID, snapshot.SafeReviveActionLockedUntil)
	}
	if policy.RestoreLastTransition {
		r.setLastCombatStateTransition(playerID, snapshot.LastTransition)
	}
	return nil
}

func defaultCombatStateRecoveryPolicy() CombatStateRecoveryPolicy {
	return CombatStateRecoveryPolicy{
		RestoreControls:               true,
		RestoreSkillCooldowns:         true,
		RestoreSharedCooldown:         true,
		RestoreReviveCooldown:         true,
		RestoreReviveProtection:       true,
		RestoreSafeReviveActionLock:   true,
		RestoreLastTransition:         true,
		ClearActiveSkillCastOnRecover: true,
	}
}

func (r *Runtime) clearActiveSkillCast(playerID string) {
	cast := r.removeActiveSkillCast(playerID)
	if cast == nil {
		return
	}
	if cast.timer != nil {
		cast.timer.Stop()
	}
}

// LastCombatStateTransition 返回玩家最近一次结构化战斗阶段迁移记录。
// 当玩家尚未产生过阶段迁移时，返回 nil。
func (r *Runtime) LastCombatStateTransition(playerID string) *CombatStateTransition {
	if playerID == "" {
		return nil
	}
	r.combatStateMu.Lock()
	defer r.combatStateMu.Unlock()
	transition, ok := r.lastCombatTransitions[playerID]
	if !ok {
		return nil
	}
	return cloneCombatStateTransition(&transition)
}

func (r *Runtime) currentCombatStage(playerID string) CombatStage {
	return r.currentCombatStageInternal(playerID, false)
}

func (r *Runtime) currentCombatStageIgnoringDeath(playerID string) CombatStage {
	return r.currentCombatStageInternal(playerID, true)
}

func (r *Runtime) currentCombatStageInternal(playerID string, ignoreDeath bool) CombatStage {
	if playerID == "" {
		return CombatStageIdle
	}
	playerCtx := r.gateway.Player(playerID)
	if playerCtx != nil {
		zoneID, sceneID := playerCtx.Location()
		if scene := r.world.Scene(zoneID, sceneID); scene != nil {
			if actor := scene.Actor(playerID); actor != nil && !ignoreDeath && !actor.Alive() {
				return CombatStageDead
			}
		}
	}

	r.castMu.Lock()
	cast := r.activeSkillCasts[playerID]
	r.castMu.Unlock()
	if cast != nil {
		return combatStageFromCast(cast)
	}
	if r.buffs.HasControl(playerID, buffs.ControlStun, buffs.ControlSilence, buffs.ControlRoot) {
		return CombatStageControlled
	}
	return CombatStageIdle
}

func (r *Runtime) setLastCombatStateTransition(playerID string, transition *CombatStateTransition) {
	if playerID == "" {
		return
	}
	r.combatStateMu.Lock()
	defer r.combatStateMu.Unlock()
	if transition == nil {
		delete(r.lastCombatTransitions, playerID)
		return
	}
	r.lastCombatTransitions[playerID] = *cloneCombatStateTransition(transition)
}

func (r *Runtime) recordCombatStateTransition(playerID, zoneID, sceneID string, fromStage, toStage CombatStage, reason string) {
	if playerID == "" || fromStage == "" || toStage == "" || fromStage == toStage {
		return
	}
	if zoneID == "" || sceneID == "" {
		if playerCtx := r.gateway.Player(playerID); playerCtx != nil {
			zoneID, sceneID = playerCtx.Location()
		}
	}
	transition := &CombatStateTransition{
		PlayerID:    playerID,
		ZoneID:      zoneID,
		SceneID:     sceneID,
		FromStage:   fromStage,
		ToStage:     toStage,
		Reason:      reason,
		ReasonType:  inferCombatTransitionReasonType(reason, ""),
		TriggeredAt: time.Now(),
	}
	r.setLastCombatStateTransition(playerID, transition)
	r.broadcastCombatStateTransition(zoneID, sceneID, transition)
}

// recordCombatStateObservation 记录一条“阶段名未变，但恢复语义已发生切换”的结构化观测。
// 这类观测主要用于复活保护期结束这类边界场景，方便快照、重连和 GM 排障直接看到最新恢复节点。
func (r *Runtime) recordCombatStateObservation(playerID, zoneID, sceneID string, stage CombatStage, reason string) {
	r.recordCombatStateObservationWithContext(playerID, zoneID, sceneID, stage, reason, "", "", "", "", nil)
}

// recordCombatStateObservationWithContext 记录一条附带恢复原因与动作上下文的结构化战斗观测。
// 它专门给“阶段名未变，但恢复语义或触发动作已经改变”的场景补充恢复原因、动作来源、目标和技能信息。
func (r *Runtime) recordCombatStateObservationWithContext(playerID, zoneID, sceneID string, stage CombatStage, reason string, recoveryReason CombatRecoveryReason, actionSource, targetID, skillID string, resultTags []world.CombatTag) {
	r.recordCombatStateObservationResolved(playerID, zoneID, sceneID, stage, reason, inferCombatTransitionReasonType(reason, recoveryReason), recoveryReason, actionSource, targetID, skillID, resultTags)
}

// recordCombatStateObservationResolved 记录一条已经解析好原因类型的结构化战斗观测。
// 它用于攻击观测这类已经走统一规则表的链路，避免再回到独立字符串推断分支。
func (r *Runtime) recordCombatStateObservationResolved(playerID, zoneID, sceneID string, stage CombatStage, reason string, reasonType CombatTransitionReasonType, recoveryReason CombatRecoveryReason, actionSource, targetID, skillID string, resultTags []world.CombatTag) {
	if playerID == "" || stage == "" || reason == "" {
		return
	}
	if zoneID == "" || sceneID == "" {
		if playerCtx := r.gateway.Player(playerID); playerCtx != nil {
			zoneID, sceneID = playerCtx.Location()
		}
	}
	transition := &CombatStateTransition{
		PlayerID:       playerID,
		ZoneID:         zoneID,
		SceneID:        sceneID,
		FromStage:      stage,
		ToStage:        stage,
		Reason:         reason,
		ReasonType:     reasonType,
		ResultTags:     cloneCombatResultTags(resultTags),
		RecoveryReason: recoveryReason,
		ActionSource:   actionSource,
		TargetID:       targetID,
		SkillID:        skillID,
		TriggeredAt:    time.Now(),
	}
	r.setLastCombatStateTransition(playerID, transition)
	r.broadcastCombatStateTransition(zoneID, sceneID, transition)
}

func (r *Runtime) broadcastCombatStateTransition(zoneID, sceneID string, transition *CombatStateTransition) {
	if transition == nil || zoneID == "" || sceneID == "" {
		return
	}
	_, _ = r.sendToPlayers(r.gateway.PlayersIn(zoneID, sceneID), "combat_state_transition", "", transition)
}

func (r *Runtime) handleCombatStateSceneEvent(zoneID, sceneID string, event world.Event) {
	switch typed := event.(type) {
	case world.ActorAttackedEvent:
		r.handleCombatAttackObservation(zoneID, sceneID, typed)
	case world.ActorDiedEvent:
		r.startReviveCooldown(typed.ActorID)
		r.clearReviveProtection(typed.ActorID)
		r.clearSafeReviveActionLock(typed.ActorID)
		r.clearPendingReviveDestinationKind(typed.ActorID)
		r.recordCombatStateTransition(typed.ActorID, zoneID, sceneID, r.currentCombatStageIgnoringDeath(typed.ActorID), CombatStageDead, "death")
	case world.ActorRevivedEvent:
		r.clearReviveCooldown(typed.ActorID)
		if r.consumePendingReviveDestinationKind(typed.ActorID) == ReviveDestinationKindSafeZone {
			r.startSafeReviveActionLock(typed.ActorID)
		} else {
			r.clearSafeReviveActionLock(typed.ActorID)
		}
		r.startReviveProtection(typed.ActorID)
		r.recordCombatStateTransition(typed.ActorID, zoneID, sceneID, CombatStageDead, r.currentCombatStage(typed.ActorID), "revive")
	}
}

func (r *Runtime) handleCombatAttackObservation(zoneID, sceneID string, event world.ActorAttackedEvent) {
	if event.TargetID == "" {
		return
	}
	stage := r.currentCombatStage(event.TargetID)
	actionSource := combatActionSourceFromAttackEvent(event)
	observation := buildCombatAttackObservation(event)
	if observation.Reason != "" {
		r.recordCombatStateObservationResolved(event.TargetID, zoneID, sceneID, stage, observation.Reason, observation.ReasonType, "", actionSource, event.AttackerID, event.SkillID, observation.ResultTags)
	}
}

// combatAttackObservation 表示一次攻击结算对战斗状态观测层暴露的统一语义结果。
// 它把主观测 reason 和附带 resultTags 收敛到同一份映射产物，避免运行时长期维护两套近似规则。
type combatAttackObservation struct {
	Reason     string
	ReasonType CombatTransitionReasonType
	ResultTags []world.CombatTag
}

// buildCombatAttackObservation 根据攻击事件构建统一观测结果。
// 优先使用场景事件里已经收敛好的 Tags；如果历史调用链没提供 Tags，再从布尔字段回退构造最小标签集。
func buildCombatAttackObservation(event world.ActorAttackedEvent) combatAttackObservation {
	resultTags := cloneCombatResultTags(event.Tags)
	if len(resultTags) == 0 {
		resultTags = deriveCombatAttackObservationTags(event)
	}
	return combatAttackObservation{
		Reason:     selectCombatAttackObservationReasonFromTags(resultTags),
		ReasonType: selectCombatAttackObservationReasonTypeFromTags(resultTags),
		ResultTags: resultTags,
	}
}

// selectCombatAttackObservationReason 负责为一次攻击结算挑选“主语义”观测原因。
// 同一击可能同时带着处决、破盾、格挡等多个结果，这里显式收敛优先级，避免主 reason 长期隐含在 switch 顺序里。
func selectCombatAttackObservationReason(event world.ActorAttackedEvent) string {
	return buildCombatAttackObservation(event).Reason
}

func selectCombatAttackObservationReasonFromTags(tags []world.CombatTag) string {
	for _, candidate := range combatAttackObservationPriority {
		for _, tag := range tags {
			if tag == candidate.Tag {
				return candidate.Reason
			}
		}
	}
	return ""
}

func selectCombatAttackObservationReasonTypeFromTags(tags []world.CombatTag) CombatTransitionReasonType {
	for _, candidate := range combatAttackObservationPriority {
		for _, tag := range tags {
			if tag == candidate.Tag {
				return candidate.ReasonType
			}
		}
	}
	return ""
}

type combatAttackObservationRule struct {
	Tag        world.CombatTag
	Reason     string
	ReasonType CombatTransitionReasonType
}

// CombatAttackObservationRuleView 表示一条可导出的攻击观测规则视图。
// 它给 GM、审计和测试工具稳定暴露主语义优先级、标签与原因类型映射。
type CombatAttackObservationRuleView struct {
	Priority   int                        `json:"priority"`
	Tag        world.CombatTag            `json:"tag"`
	Reason     string                     `json:"reason"`
	ReasonType CombatTransitionReasonType `json:"reasonType"`
}

// CombatAttackObservationRuleSnapshot 表示一份可直接缓存或持久化的攻击观测规则快照。
// 它给外部工具稳定暴露版本号和完整规则列表，避免缓存层依赖 Go 内部切片细节。
type CombatAttackObservationRuleSnapshot struct {
	Version string                            `json:"version"`
	Rules   []CombatAttackObservationRuleView `json:"rules"`
}

// MarshalJSON 固定攻击观测规则快照的 JSON 契约。
// 这里保证 rules 始终导出为空数组而不是 null，方便审计与缓存链路稳定比较。
func (snapshot CombatAttackObservationRuleSnapshot) MarshalJSON() ([]byte, error) {
	type jsonSnapshot struct {
		Version string                            `json:"version"`
		Rules   []CombatAttackObservationRuleView `json:"rules"`
	}
	return json.Marshal(jsonSnapshot{
		Version: snapshot.Version,
		Rules:   normalizeCombatAttackObservationRuleViews(snapshot.Rules),
	})
}

// CombatAttackObservationRuleSnapshotComparison 表示两份攻击观测规则快照之间的精简比较结果。
// 这个结构优先服务规则缓存、启动自检和审计系统，不展开逐字段 diff，只给出是否变化及版本摘要。
type CombatAttackObservationRuleSnapshotComparison struct {
	Changed       bool                                    `json:"changed"`
	BeforeVersion string                                  `json:"beforeVersion"`
	AfterVersion  string                                  `json:"afterVersion"`
	BeforeCount   int                                     `json:"beforeCount"`
	AfterCount    int                                     `json:"afterCount"`
	AddedCount    int                                     `json:"addedCount"`
	RemovedCount  int                                     `json:"removedCount"`
	ModifiedCount int                                     `json:"modifiedCount"`
	AddedRules    []CombatAttackObservationRuleView       `json:"addedRules,omitempty"`
	RemovedRules  []CombatAttackObservationRuleView       `json:"removedRules,omitempty"`
	ModifiedRules []CombatAttackObservationRuleRuleChange `json:"modifiedRules,omitempty"`
}

// MarshalJSON 固定攻击观测规则差异摘要的 JSON 契约。
// 这里保证 added/removed/modified 三个数组字段始终存在，方便缓存刷新器和审计链路稳定消费。
func (comparison CombatAttackObservationRuleSnapshotComparison) MarshalJSON() ([]byte, error) {
	type jsonComparison struct {
		Changed       bool                                    `json:"changed"`
		BeforeVersion string                                  `json:"beforeVersion"`
		AfterVersion  string                                  `json:"afterVersion"`
		BeforeCount   int                                     `json:"beforeCount"`
		AfterCount    int                                     `json:"afterCount"`
		AddedCount    int                                     `json:"addedCount"`
		RemovedCount  int                                     `json:"removedCount"`
		ModifiedCount int                                     `json:"modifiedCount"`
		AddedRules    []CombatAttackObservationRuleView       `json:"addedRules"`
		RemovedRules  []CombatAttackObservationRuleView       `json:"removedRules"`
		ModifiedRules []CombatAttackObservationRuleRuleChange `json:"modifiedRules"`
	}
	addedRules := normalizeCombatAttackObservationRuleViews(comparison.AddedRules)
	removedRules := normalizeCombatAttackObservationRuleViews(comparison.RemovedRules)
	modifiedRules := normalizeCombatAttackObservationRuleChanges(comparison.ModifiedRules)
	return json.Marshal(jsonComparison{
		Changed:       comparison.Changed,
		BeforeVersion: comparison.BeforeVersion,
		AfterVersion:  comparison.AfterVersion,
		BeforeCount:   comparison.BeforeCount,
		AfterCount:    comparison.AfterCount,
		AddedCount:    max(comparison.AddedCount, len(addedRules)),
		RemovedCount:  max(comparison.RemovedCount, len(removedRules)),
		ModifiedCount: max(comparison.ModifiedCount, len(modifiedRules)),
		AddedRules:    addedRules,
		RemovedRules:  removedRules,
		ModifiedRules: modifiedRules,
	})
}

// CombatAttackObservationRuleRuleChange 表示单条攻击观测规则在两次快照之间的变化。
// 它用于让外部工具直接看到某条 tag 对应的 reason 或 reasonType 是否被改动。
type CombatAttackObservationRuleRuleChange struct {
	Before CombatAttackObservationRuleView `json:"before"`
	After  CombatAttackObservationRuleView `json:"after"`
}

// CombatAttackObservationRuleReportHealthConclusion 表示统一规则报告的健康结论。
type CombatAttackObservationRuleReportHealthConclusion string

const (
	// CombatAttackObservationRuleReportHealthConclusionValid 表示当前规则报告未发现校验错误。
	CombatAttackObservationRuleReportHealthConclusionValid CombatAttackObservationRuleReportHealthConclusion = "valid"
	// CombatAttackObservationRuleReportHealthConclusionInvalid 表示当前规则报告发现了校验错误。
	CombatAttackObservationRuleReportHealthConclusionInvalid CombatAttackObservationRuleReportHealthConclusion = "invalid"
)

// CombatAttackObservationRuleReportChangeConclusion 表示统一规则报告的变化结论。
type CombatAttackObservationRuleReportChangeConclusion string

const (
	// CombatAttackObservationRuleReportChangeConclusionUnchanged 表示规则相对基线未变化。
	CombatAttackObservationRuleReportChangeConclusionUnchanged CombatAttackObservationRuleReportChangeConclusion = "unchanged"
	// CombatAttackObservationRuleReportChangeConclusionAddedOrRemoved 表示规则变化仅由新增或删除驱动。
	CombatAttackObservationRuleReportChangeConclusionAddedOrRemoved CombatAttackObservationRuleReportChangeConclusion = "added_or_removed"
	// CombatAttackObservationRuleReportChangeConclusionModified 表示规则变化仅由既有映射修改驱动。
	CombatAttackObservationRuleReportChangeConclusionModified CombatAttackObservationRuleReportChangeConclusion = "modified"
	// CombatAttackObservationRuleReportChangeConclusionMixed 表示规则变化同时包含结构变化和映射修改。
	CombatAttackObservationRuleReportChangeConclusionMixed CombatAttackObservationRuleReportChangeConclusion = "mixed"
	// CombatAttackObservationRuleReportChangeConclusionChanged 表示规则相对基线发生了变化。
	// 它保留给手工构造 comparison 但未提供细分差异详情的兼容回退场景。
	CombatAttackObservationRuleReportChangeConclusionChanged CombatAttackObservationRuleReportChangeConclusion = "changed"
)

// CombatAttackObservationRuleReportChangeScaleConclusion 表示统一规则报告的变化规模结论。
type CombatAttackObservationRuleReportChangeScaleConclusion string

const (
	// CombatAttackObservationRuleReportChangeScaleConclusionUnchanged 表示规则相对基线未变化。
	CombatAttackObservationRuleReportChangeScaleConclusionUnchanged CombatAttackObservationRuleReportChangeScaleConclusion = "unchanged"
	// CombatAttackObservationRuleReportChangeScaleConclusionSmall 表示规则变化规模较小，通常只涉及单条规则差异。
	CombatAttackObservationRuleReportChangeScaleConclusionSmall CombatAttackObservationRuleReportChangeScaleConclusion = "small"
	// CombatAttackObservationRuleReportChangeScaleConclusionLarge 表示规则变化规模较大，通常涉及多条规则差异。
	CombatAttackObservationRuleReportChangeScaleConclusionLarge CombatAttackObservationRuleReportChangeScaleConclusion = "large"
	// CombatAttackObservationRuleReportChangeScaleConclusionChanged 表示规则发生了变化，但未携带足够细节判断规模。
	CombatAttackObservationRuleReportChangeScaleConclusionChanged CombatAttackObservationRuleReportChangeScaleConclusion = "changed"
)

// CombatAttackObservationRuleReportChangeProfileConclusion 表示统一规则报告的变化画像摘要。
type CombatAttackObservationRuleReportChangeProfileConclusion string

const (
	// CombatAttackObservationRuleReportChangeProfileConclusionUnchanged 表示规则相对基线未变化。
	CombatAttackObservationRuleReportChangeProfileConclusionUnchanged CombatAttackObservationRuleReportChangeProfileConclusion = "unchanged"
	// CombatAttackObservationRuleReportChangeProfileConclusionSmallAddedOrRemoved 表示小规模新增或删除驱动的结构变化。
	CombatAttackObservationRuleReportChangeProfileConclusionSmallAddedOrRemoved CombatAttackObservationRuleReportChangeProfileConclusion = "small_added_or_removed"
	// CombatAttackObservationRuleReportChangeProfileConclusionLargeAddedOrRemoved 表示大规模新增或删除驱动的结构变化。
	CombatAttackObservationRuleReportChangeProfileConclusionLargeAddedOrRemoved CombatAttackObservationRuleReportChangeProfileConclusion = "large_added_or_removed"
	// CombatAttackObservationRuleReportChangeProfileConclusionSmallModified 表示小规模映射修改驱动的变化。
	CombatAttackObservationRuleReportChangeProfileConclusionSmallModified CombatAttackObservationRuleReportChangeProfileConclusion = "small_modified"
	// CombatAttackObservationRuleReportChangeProfileConclusionLargeModified 表示大规模映射修改驱动的变化。
	CombatAttackObservationRuleReportChangeProfileConclusionLargeModified CombatAttackObservationRuleReportChangeProfileConclusion = "large_modified"
	// CombatAttackObservationRuleReportChangeProfileConclusionSmallMixed 表示小规模混合变化。
	CombatAttackObservationRuleReportChangeProfileConclusionSmallMixed CombatAttackObservationRuleReportChangeProfileConclusion = "small_mixed"
	// CombatAttackObservationRuleReportChangeProfileConclusionLargeMixed 表示大规模混合变化。
	CombatAttackObservationRuleReportChangeProfileConclusionLargeMixed CombatAttackObservationRuleReportChangeProfileConclusion = "large_mixed"
	// CombatAttackObservationRuleReportChangeProfileConclusionChanged 表示规则发生了变化，但画像细节不足。
	CombatAttackObservationRuleReportChangeProfileConclusionChanged CombatAttackObservationRuleReportChangeProfileConclusion = "changed"
)

// CombatAttackObservationRuleReportConclusion 表示统一规则报告的总结合论。
type CombatAttackObservationRuleReportConclusion string

const (
	// CombatAttackObservationRuleReportConclusionHealthyUnchanged 表示规则健康且未变化。
	CombatAttackObservationRuleReportConclusionHealthyUnchanged CombatAttackObservationRuleReportConclusion = "healthy_unchanged"
	// CombatAttackObservationRuleReportConclusionHealthyChanged 表示规则健康但已变化。
	CombatAttackObservationRuleReportConclusionHealthyChanged CombatAttackObservationRuleReportConclusion = "healthy_changed"
	// CombatAttackObservationRuleReportConclusionInvalid 表示规则存在校验错误。
	CombatAttackObservationRuleReportConclusionInvalid CombatAttackObservationRuleReportConclusion = "invalid"
)

// CombatAttackObservationRuleReportDiagnosticTopic 表示统一规则报告的跨版本诊断主题。
// 它把“发生了什么变化”收敛成稳定关键词，方便 GM、巡检和审计系统直接消费。
type CombatAttackObservationRuleReportDiagnosticTopic string

const (
	// CombatAttackObservationRuleReportDiagnosticTopicBootstrap 表示当前变化更像基线初始化。
	CombatAttackObservationRuleReportDiagnosticTopicBootstrap CombatAttackObservationRuleReportDiagnosticTopic = "bootstrap"
	// CombatAttackObservationRuleReportDiagnosticTopicStructureChanged 表示规则集合本身发生了新增或删除。
	CombatAttackObservationRuleReportDiagnosticTopicStructureChanged CombatAttackObservationRuleReportDiagnosticTopic = "structure_changed"
	// CombatAttackObservationRuleReportDiagnosticTopicMappingChanged 表示已有规则的映射发生了修改。
	CombatAttackObservationRuleReportDiagnosticTopicMappingChanged CombatAttackObservationRuleReportDiagnosticTopic = "mapping_changed"
	// CombatAttackObservationRuleReportDiagnosticTopicMixedChange 表示结构变化和映射修改同时存在。
	CombatAttackObservationRuleReportDiagnosticTopicMixedChange CombatAttackObservationRuleReportDiagnosticTopic = "mixed_change"
	// CombatAttackObservationRuleReportDiagnosticTopicHighChangeVolume 表示变化量较大，适合提升巡检关注等级。
	CombatAttackObservationRuleReportDiagnosticTopicHighChangeVolume CombatAttackObservationRuleReportDiagnosticTopic = "high_change_volume"
	// CombatAttackObservationRuleReportDiagnosticTopicIncrementalChange 表示变化量较小，更像一次增量调优。
	CombatAttackObservationRuleReportDiagnosticTopicIncrementalChange CombatAttackObservationRuleReportDiagnosticTopic = "incremental_change"
	// CombatAttackObservationRuleReportDiagnosticTopicInvalidRules 表示当前规则表存在校验错误。
	CombatAttackObservationRuleReportDiagnosticTopicInvalidRules CombatAttackObservationRuleReportDiagnosticTopic = "invalid_rules"
)

// CombatAttackObservationRuleReportInspectionProfile 表示统一规则报告的高层巡检画像。
// 这层画像用于把多条变化结论压缩成一个更适合告警与看板消费的单字段语义。
type CombatAttackObservationRuleReportInspectionProfile string

const (
	// CombatAttackObservationRuleReportInspectionProfileSteady 表示规则稳定，无需额外巡检动作。
	CombatAttackObservationRuleReportInspectionProfileSteady CombatAttackObservationRuleReportInspectionProfile = "steady"
	// CombatAttackObservationRuleReportInspectionProfileBootstrap 表示当前更像基线初始化或首次建档。
	CombatAttackObservationRuleReportInspectionProfileBootstrap CombatAttackObservationRuleReportInspectionProfile = "bootstrap"
	// CombatAttackObservationRuleReportInspectionProfileIncrementalTuning 表示当前变化更像小步增量调优。
	CombatAttackObservationRuleReportInspectionProfileIncrementalTuning CombatAttackObservationRuleReportInspectionProfile = "incremental_tuning"
	// CombatAttackObservationRuleReportInspectionProfileStructuralShift 表示当前变化涉及结构层面的明显调整。
	CombatAttackObservationRuleReportInspectionProfileStructuralShift CombatAttackObservationRuleReportInspectionProfile = "structural_shift"
	// CombatAttackObservationRuleReportInspectionProfileMixedEvolution 表示当前变化同时包含多类演进路径。
	CombatAttackObservationRuleReportInspectionProfileMixedEvolution CombatAttackObservationRuleReportInspectionProfile = "mixed_evolution"
	// CombatAttackObservationRuleReportInspectionProfileInvalid 表示当前规则表存在校验异常。
	CombatAttackObservationRuleReportInspectionProfileInvalid CombatAttackObservationRuleReportInspectionProfile = "invalid"
)

// CombatAttackObservationRuleReport 表示一份聚合后的攻击观测规则报告。
// 它把当前快照、校验结果和与上一份快照的差异摘要收敛到一个稳定载体里，方便外部工具直接消费。
type CombatAttackObservationRuleReport struct {
	Valid                   bool                                                     `json:"valid"`
	HealthConclusion        CombatAttackObservationRuleReportHealthConclusion        `json:"healthConclusion"`
	ChangeConclusion        CombatAttackObservationRuleReportChangeConclusion        `json:"changeConclusion"`
	ChangeScaleConclusion   CombatAttackObservationRuleReportChangeScaleConclusion   `json:"changeScaleConclusion"`
	ChangeProfileConclusion CombatAttackObservationRuleReportChangeProfileConclusion `json:"changeProfileConclusion"`
	Conclusion              CombatAttackObservationRuleReportConclusion              `json:"conclusion"`
	Snapshot                CombatAttackObservationRuleSnapshot                      `json:"snapshot"`
	ValidationErrors        []string                                                 `json:"validationErrors"`
	Comparison              CombatAttackObservationRuleSnapshotComparison            `json:"comparison"`
}

// CombatAttackObservationRuleReportSummary 表示攻击观测统一规则报告的轻量摘要简表。
// 它只保留轮询器、GM 面板和审计摘要最常用的版本、结论和变化计数，避免外部每次拉取完整快照与差异数组。
type CombatAttackObservationRuleReportSummary struct {
	Changed                 bool                                                     `json:"changed"`
	Valid                   bool                                                     `json:"valid"`
	CurrentVersion          string                                                   `json:"currentVersion"`
	BaselineVersion         string                                                   `json:"baselineVersion"`
	HealthConclusion        CombatAttackObservationRuleReportHealthConclusion        `json:"healthConclusion"`
	ChangeConclusion        CombatAttackObservationRuleReportChangeConclusion        `json:"changeConclusion"`
	ChangeScaleConclusion   CombatAttackObservationRuleReportChangeScaleConclusion   `json:"changeScaleConclusion"`
	ChangeProfileConclusion CombatAttackObservationRuleReportChangeProfileConclusion `json:"changeProfileConclusion"`
	DiagnosticTopics        []CombatAttackObservationRuleReportDiagnosticTopic       `json:"diagnosticTopics"`
	InspectionProfile       CombatAttackObservationRuleReportInspectionProfile       `json:"inspectionProfile"`
	Conclusion              CombatAttackObservationRuleReportConclusion              `json:"conclusion"`
	BeforeCount             int                                                      `json:"beforeCount"`
	AfterCount              int                                                      `json:"afterCount"`
	AddedCount              int                                                      `json:"addedCount"`
	RemovedCount            int                                                      `json:"removedCount"`
	ModifiedCount           int                                                      `json:"modifiedCount"`
}

// MarshalJSON 固定攻击观测规则报告轻量摘要简表的 JSON 契约。
// 这里保证空路径也会稳定输出默认结论和计数字段，方便面板与轮询器长期依赖。
func (summary CombatAttackObservationRuleReportSummary) MarshalJSON() ([]byte, error) {
	type jsonSummary struct {
		Changed                 bool                                                     `json:"changed"`
		Valid                   bool                                                     `json:"valid"`
		CurrentVersion          string                                                   `json:"currentVersion"`
		BaselineVersion         string                                                   `json:"baselineVersion"`
		HealthConclusion        CombatAttackObservationRuleReportHealthConclusion        `json:"healthConclusion"`
		ChangeConclusion        CombatAttackObservationRuleReportChangeConclusion        `json:"changeConclusion"`
		ChangeScaleConclusion   CombatAttackObservationRuleReportChangeScaleConclusion   `json:"changeScaleConclusion"`
		ChangeProfileConclusion CombatAttackObservationRuleReportChangeProfileConclusion `json:"changeProfileConclusion"`
		DiagnosticTopics        []CombatAttackObservationRuleReportDiagnosticTopic       `json:"diagnosticTopics"`
		InspectionProfile       CombatAttackObservationRuleReportInspectionProfile       `json:"inspectionProfile"`
		Conclusion              CombatAttackObservationRuleReportConclusion              `json:"conclusion"`
		BeforeCount             int                                                      `json:"beforeCount"`
		AfterCount              int                                                      `json:"afterCount"`
		AddedCount              int                                                      `json:"addedCount"`
		RemovedCount            int                                                      `json:"removedCount"`
		ModifiedCount           int                                                      `json:"modifiedCount"`
	}
	valid := summary.Valid
	if !summary.Changed && summary.CurrentVersion == "" && summary.BaselineVersion == "" &&
		summary.HealthConclusion == "" && summary.ChangeConclusion == "" &&
		summary.ChangeScaleConclusion == "" && summary.ChangeProfileConclusion == "" &&
		summary.Conclusion == "" && summary.BeforeCount == 0 && summary.AfterCount == 0 &&
		summary.AddedCount == 0 && summary.RemovedCount == 0 && summary.ModifiedCount == 0 {
		valid = true
	}
	healthConclusion := summary.HealthConclusion
	changeConclusion := summary.ChangeConclusion
	changeScaleConclusion := summary.ChangeScaleConclusion
	changeProfileConclusion := summary.ChangeProfileConclusion
	diagnosticTopics := normalizeCombatAttackObservationRuleDiagnosticTopics(summary.DiagnosticTopics)
	inspectionProfile := summary.InspectionProfile
	conclusion := summary.Conclusion
	if healthConclusion == "" || changeConclusion == "" || changeScaleConclusion == "" || changeProfileConclusion == "" || conclusion == "" {
		healthConclusion, changeConclusion, changeScaleConclusion, changeProfileConclusion, conclusion = deriveCombatAttackObservationRuleReportConclusions(valid, CombatAttackObservationRuleSnapshotComparison{
			Changed:       summary.Changed,
			BeforeCount:   summary.BeforeCount,
			AfterCount:    summary.AfterCount,
			AddedCount:    summary.AddedCount,
			RemovedCount:  summary.RemovedCount,
			ModifiedCount: summary.ModifiedCount,
		})
	}
	if inspectionProfile == "" {
		diagnosticTopics, inspectionProfile = deriveCombatAttackObservationRuleReportDiagnostics(valid, CombatAttackObservationRuleSnapshotComparison{
			Changed:       summary.Changed,
			BeforeCount:   summary.BeforeCount,
			AfterCount:    summary.AfterCount,
			AddedCount:    summary.AddedCount,
			RemovedCount:  summary.RemovedCount,
			ModifiedCount: summary.ModifiedCount,
		})
	}
	return json.Marshal(jsonSummary{
		Changed:                 summary.Changed,
		Valid:                   valid,
		CurrentVersion:          summary.CurrentVersion,
		BaselineVersion:         summary.BaselineVersion,
		HealthConclusion:        healthConclusion,
		ChangeConclusion:        changeConclusion,
		ChangeScaleConclusion:   changeScaleConclusion,
		ChangeProfileConclusion: changeProfileConclusion,
		DiagnosticTopics:        diagnosticTopics,
		InspectionProfile:       inspectionProfile,
		Conclusion:              conclusion,
		BeforeCount:             summary.BeforeCount,
		AfterCount:              summary.AfterCount,
		AddedCount:              summary.AddedCount,
		RemovedCount:            summary.RemovedCount,
		ModifiedCount:           summary.ModifiedCount,
	})
}

// MarshalJSON 固定攻击观测规则报告的 JSON 契约。
// 这里保证 validationErrors 始终导出为空数组而不是 null，便于审计和缓存层稳定消费。
func (report CombatAttackObservationRuleReport) MarshalJSON() ([]byte, error) {
	type jsonReport struct {
		Valid                   bool                                                     `json:"valid"`
		HealthConclusion        CombatAttackObservationRuleReportHealthConclusion        `json:"healthConclusion"`
		ChangeConclusion        CombatAttackObservationRuleReportChangeConclusion        `json:"changeConclusion"`
		ChangeScaleConclusion   CombatAttackObservationRuleReportChangeScaleConclusion   `json:"changeScaleConclusion"`
		ChangeProfileConclusion CombatAttackObservationRuleReportChangeProfileConclusion `json:"changeProfileConclusion"`
		Conclusion              CombatAttackObservationRuleReportConclusion              `json:"conclusion"`
		Snapshot                CombatAttackObservationRuleSnapshot                      `json:"snapshot"`
		ValidationErrors        []string                                                 `json:"validationErrors"`
		Comparison              CombatAttackObservationRuleSnapshotComparison            `json:"comparison"`
	}
	valid := report.Valid
	if len(report.ValidationErrors) == 0 {
		valid = true
	}
	healthConclusion := report.HealthConclusion
	changeConclusion := report.ChangeConclusion
	changeScaleConclusion := report.ChangeScaleConclusion
	changeProfileConclusion := report.ChangeProfileConclusion
	conclusion := report.Conclusion
	if healthConclusion == "" || changeConclusion == "" || changeScaleConclusion == "" || changeProfileConclusion == "" || conclusion == "" {
		healthConclusion, changeConclusion, changeScaleConclusion, changeProfileConclusion, conclusion = deriveCombatAttackObservationRuleReportConclusions(valid, report.Comparison)
	}
	return json.Marshal(jsonReport{
		Valid:                   valid,
		HealthConclusion:        healthConclusion,
		ChangeConclusion:        changeConclusion,
		ChangeScaleConclusion:   changeScaleConclusion,
		ChangeProfileConclusion: changeProfileConclusion,
		Conclusion:              conclusion,
		Snapshot:                report.Snapshot,
		ValidationErrors:        normalizeCombatAttackObservationRuleValidationErrors(report.ValidationErrors),
		Comparison:              report.Comparison,
	})
}

var combatAttackObservationPriority = []combatAttackObservationRule{
	{Tag: world.CombatTagFatalProtected, Reason: "fatal_protected", ReasonType: CombatTransitionReasonTypeNearDeath},
	{Tag: world.CombatTagImmune, Reason: "damage_immune", ReasonType: CombatTransitionReasonTypeImmunity},
	{Tag: world.CombatTagExecuted, Reason: "executed", ReasonType: CombatTransitionReasonTypeExecution},
	{Tag: world.CombatTagMissed, Reason: "missed", ReasonType: CombatTransitionReasonTypeHitQuality},
	{Tag: world.CombatTagBarrierBroken, Reason: "barrier_broken", ReasonType: CombatTransitionReasonTypeDefenseBreak},
	{Tag: world.CombatTagShieldBroken, Reason: "shield_broken", ReasonType: CombatTransitionReasonTypeDefenseBreak},
	{Tag: world.CombatTagPerfectBlocked, Reason: "perfect_blocked", ReasonType: CombatTransitionReasonTypeBlock},
	{Tag: world.CombatTagCritical, Reason: "critical", ReasonType: CombatTransitionReasonTypeCritical},
	{Tag: world.CombatTagBlocked, Reason: "blocked", ReasonType: CombatTransitionReasonTypeBlock},
	{Tag: world.CombatTagGlancing, Reason: "glancing", ReasonType: CombatTransitionReasonTypeHitQuality},
}

// ExportCombatAttackObservationRules 导出当前攻击观测规则表。
// 返回值按主语义优先级稳定排序，方便外部工具直接展示和校验。
func (r *Runtime) ExportCombatAttackObservationRules() []CombatAttackObservationRuleView {
	return exportCombatAttackObservationRules(combatAttackObservationPriority)
}

// ValidateCombatAttackObservationRules 校验当前攻击观测规则表是否存在重复或缺失。
// 这个入口用于在测试、GM 排障或启动自检时快速确认核心战斗观测规则没有分裂。
func (r *Runtime) ValidateCombatAttackObservationRules() error {
	return validateCombatAttackObservationRules(combatAttackObservationPriority)
}

// ExportCombatAttackObservationRuleSnapshot 导出一份稳定的攻击观测规则快照。
// 外部系统可以直接缓存这份快照，并通过 Version 判断规则是否发生变化。
func (r *Runtime) ExportCombatAttackObservationRuleSnapshot() CombatAttackObservationRuleSnapshot {
	return exportCombatAttackObservationRuleSnapshot(combatAttackObservationPriority)
}

// CompareCombatAttackObservationRuleSnapshots 比较两份攻击观测规则快照。
// 这个入口用于规则缓存、启动自检和审计工具判断当前规则表是否发生变化。
func (r *Runtime) CompareCombatAttackObservationRuleSnapshots(before, after CombatAttackObservationRuleSnapshot) CombatAttackObservationRuleSnapshotComparison {
	return compareCombatAttackObservationRuleSnapshots(before, after)
}

// ExportCombatAttackObservationRuleReport 导出一份聚合后的攻击观测规则报告。
// 外部系统可以一次拿到当前快照、自检结果和与给定基线快照的差异摘要。
func (r *Runtime) ExportCombatAttackObservationRuleReport(previous CombatAttackObservationRuleSnapshot) CombatAttackObservationRuleReport {
	current := r.ExportCombatAttackObservationRuleSnapshot()
	var validationErrors []error
	if err := r.ValidateCombatAttackObservationRules(); err != nil {
		validationErrors = append(validationErrors, err)
	}
	return buildCombatAttackObservationRuleReport(current, validationErrors, r.CompareCombatAttackObservationRuleSnapshots(previous, current))
}

// ExportCombatAttackObservationRuleReportSummary 导出攻击观测统一规则报告的轻量摘要简表。
// 外部系统可以直接读取版本、结论和计数，不必每次消费完整规则快照和差异数组。
func (r *Runtime) ExportCombatAttackObservationRuleReportSummary(previous CombatAttackObservationRuleSnapshot) CombatAttackObservationRuleReportSummary {
	return buildCombatAttackObservationRuleReportSummary(r.ExportCombatAttackObservationRuleReport(previous), previous.Version)
}

func exportCombatAttackObservationRules(rules []combatAttackObservationRule) []CombatAttackObservationRuleView {
	exported := make([]CombatAttackObservationRuleView, 0, len(rules))
	for idx, rule := range rules {
		exported = append(exported, CombatAttackObservationRuleView{
			Priority:   idx,
			Tag:        rule.Tag,
			Reason:     rule.Reason,
			ReasonType: rule.ReasonType,
		})
	}
	return exported
}

func exportCombatAttackObservationRuleSnapshot(rules []combatAttackObservationRule) CombatAttackObservationRuleSnapshot {
	exportedRules := exportCombatAttackObservationRules(rules)
	return CombatAttackObservationRuleSnapshot{
		Version: buildCombatAttackObservationRuleSnapshotVersion(exportedRules),
		Rules:   exportedRules,
	}
}

func buildCombatAttackObservationRuleReport(snapshot CombatAttackObservationRuleSnapshot, validationErrors []error, comparison CombatAttackObservationRuleSnapshotComparison) CombatAttackObservationRuleReport {
	stringified := stringifyCombatAttackObservationRuleValidationErrors(validationErrors)
	valid := len(stringified) == 0
	healthConclusion, changeConclusion, changeScaleConclusion, changeProfileConclusion, conclusion := deriveCombatAttackObservationRuleReportConclusions(valid, comparison)
	return CombatAttackObservationRuleReport{
		Valid:                   valid,
		HealthConclusion:        healthConclusion,
		ChangeConclusion:        changeConclusion,
		ChangeScaleConclusion:   changeScaleConclusion,
		ChangeProfileConclusion: changeProfileConclusion,
		Conclusion:              conclusion,
		Snapshot:                snapshot,
		ValidationErrors:        stringified,
		Comparison:              comparison,
	}
}

func buildCombatAttackObservationRuleReportSummary(report CombatAttackObservationRuleReport, baselineVersion string) CombatAttackObservationRuleReportSummary {
	valid := report.Valid
	if len(report.ValidationErrors) == 0 {
		valid = true
	}
	healthConclusion := report.HealthConclusion
	changeConclusion := report.ChangeConclusion
	changeScaleConclusion := report.ChangeScaleConclusion
	changeProfileConclusion := report.ChangeProfileConclusion
	conclusion := report.Conclusion
	if healthConclusion == "" || changeConclusion == "" || changeScaleConclusion == "" || changeProfileConclusion == "" || conclusion == "" {
		healthConclusion, changeConclusion, changeScaleConclusion, changeProfileConclusion, conclusion = deriveCombatAttackObservationRuleReportConclusions(valid, report.Comparison)
	}
	diagnosticTopics, inspectionProfile := deriveCombatAttackObservationRuleReportDiagnostics(valid, report.Comparison)
	return CombatAttackObservationRuleReportSummary{
		Changed:                 report.Comparison.Changed,
		Valid:                   valid,
		CurrentVersion:          report.Snapshot.Version,
		BaselineVersion:         baselineVersion,
		HealthConclusion:        healthConclusion,
		ChangeConclusion:        changeConclusion,
		ChangeScaleConclusion:   changeScaleConclusion,
		ChangeProfileConclusion: changeProfileConclusion,
		DiagnosticTopics:        diagnosticTopics,
		InspectionProfile:       inspectionProfile,
		Conclusion:              conclusion,
		BeforeCount:             report.Comparison.BeforeCount,
		AfterCount:              report.Comparison.AfterCount,
		AddedCount:              max(report.Comparison.AddedCount, len(report.Comparison.AddedRules)),
		RemovedCount:            max(report.Comparison.RemovedCount, len(report.Comparison.RemovedRules)),
		ModifiedCount:           max(report.Comparison.ModifiedCount, len(report.Comparison.ModifiedRules)),
	}
}

func compareCombatAttackObservationRuleSnapshots(before, after CombatAttackObservationRuleSnapshot) CombatAttackObservationRuleSnapshotComparison {
	beforeRules := normalizeCombatAttackObservationRuleViews(before.Rules)
	afterRules := normalizeCombatAttackObservationRuleViews(after.Rules)
	beforeVersion := before.Version
	if beforeVersion == "" {
		beforeVersion = buildCombatAttackObservationRuleSnapshotVersion(beforeRules)
	}
	afterVersion := after.Version
	if afterVersion == "" {
		afterVersion = buildCombatAttackObservationRuleSnapshotVersion(afterRules)
	}
	comparison := CombatAttackObservationRuleSnapshotComparison{
		Changed:       beforeVersion != afterVersion || !combatAttackObservationRuleViewsEqual(beforeRules, afterRules),
		BeforeVersion: beforeVersion,
		AfterVersion:  afterVersion,
		BeforeCount:   len(beforeRules),
		AfterCount:    len(afterRules),
	}
	beforeByTag := make(map[world.CombatTag]CombatAttackObservationRuleView, len(beforeRules))
	afterByTag := make(map[world.CombatTag]CombatAttackObservationRuleView, len(afterRules))
	for _, rule := range beforeRules {
		beforeByTag[rule.Tag] = rule
	}
	for _, rule := range afterRules {
		afterByTag[rule.Tag] = rule
	}
	for _, rule := range afterRules {
		beforeRule, exists := beforeByTag[rule.Tag]
		if !exists {
			comparison.AddedRules = append(comparison.AddedRules, rule)
			continue
		}
		if !combatAttackObservationRuleViewMappingEqual(beforeRule, rule) {
			comparison.ModifiedRules = append(comparison.ModifiedRules, CombatAttackObservationRuleRuleChange{
				Before: beforeRule,
				After:  rule,
			})
		}
	}
	for _, rule := range beforeRules {
		if _, exists := afterByTag[rule.Tag]; !exists {
			comparison.RemovedRules = append(comparison.RemovedRules, rule)
		}
	}
	comparison.AddedCount = len(comparison.AddedRules)
	comparison.RemovedCount = len(comparison.RemovedRules)
	comparison.ModifiedCount = len(comparison.ModifiedRules)
	return comparison
}

func validateCombatAttackObservationRules(rules []combatAttackObservationRule) error {
	seenTags := make(map[world.CombatTag]int, len(rules))
	seenReasons := make(map[string]int, len(rules))
	for idx, rule := range rules {
		if rule.Tag == "" {
			return fmt.Errorf("combat attack observation rule %d has empty tag", idx)
		}
		if rule.Reason == "" {
			return fmt.Errorf("combat attack observation rule %d has empty reason", idx)
		}
		if rule.ReasonType == "" {
			return fmt.Errorf("combat attack observation rule %d has empty reasonType", idx)
		}
		if previous, exists := seenTags[rule.Tag]; exists {
			return fmt.Errorf("combat attack observation rule %d duplicates tag %q from rule %d", idx, rule.Tag, previous)
		}
		if previous, exists := seenReasons[rule.Reason]; exists {
			return fmt.Errorf("combat attack observation rule %d duplicates reason %q from rule %d", idx, rule.Reason, previous)
		}
		seenTags[rule.Tag] = idx
		seenReasons[rule.Reason] = idx
	}
	if len(rules) == 0 {
		return errors.New("combat attack observation rules are empty")
	}
	return nil
}

func buildCombatAttackObservationRuleSnapshotVersion(rules []CombatAttackObservationRuleView) string {
	hash := sha256.New()
	for _, rule := range rules {
		_, _ = fmt.Fprintf(hash, "%d|%s|%s|%s\n", rule.Priority, rule.Tag, rule.Reason, rule.ReasonType)
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func normalizeCombatAttackObservationRuleViews(rules []CombatAttackObservationRuleView) []CombatAttackObservationRuleView {
	if len(rules) == 0 {
		return []CombatAttackObservationRuleView{}
	}
	cloned := make([]CombatAttackObservationRuleView, len(rules))
	copy(cloned, rules)
	return cloned
}

func normalizeCombatAttackObservationRuleChanges(changes []CombatAttackObservationRuleRuleChange) []CombatAttackObservationRuleRuleChange {
	if len(changes) == 0 {
		return []CombatAttackObservationRuleRuleChange{}
	}
	cloned := make([]CombatAttackObservationRuleRuleChange, len(changes))
	copy(cloned, changes)
	return cloned
}

func normalizeCombatAttackObservationRuleValidationErrors(errors []string) []string {
	if len(errors) == 0 {
		return []string{}
	}
	cloned := make([]string, len(errors))
	copy(cloned, errors)
	return cloned
}

func normalizeCombatAttackObservationRuleDiagnosticTopics(topics []CombatAttackObservationRuleReportDiagnosticTopic) []CombatAttackObservationRuleReportDiagnosticTopic {
	if len(topics) == 0 {
		return []CombatAttackObservationRuleReportDiagnosticTopic{}
	}
	cloned := make([]CombatAttackObservationRuleReportDiagnosticTopic, len(topics))
	copy(cloned, topics)
	return cloned
}

func deriveCombatAttackObservationRuleReportConclusions(valid bool, comparison CombatAttackObservationRuleSnapshotComparison) (CombatAttackObservationRuleReportHealthConclusion, CombatAttackObservationRuleReportChangeConclusion, CombatAttackObservationRuleReportChangeScaleConclusion, CombatAttackObservationRuleReportChangeProfileConclusion, CombatAttackObservationRuleReportConclusion) {
	healthConclusion := CombatAttackObservationRuleReportHealthConclusionInvalid
	if valid {
		healthConclusion = CombatAttackObservationRuleReportHealthConclusionValid
	}
	changeConclusion := deriveCombatAttackObservationRuleReportChangeConclusion(comparison)
	changeScaleConclusion := deriveCombatAttackObservationRuleReportChangeScaleConclusion(comparison)
	changeProfileConclusion := deriveCombatAttackObservationRuleReportChangeProfileConclusion(changeConclusion, changeScaleConclusion)
	changed := changeConclusion != CombatAttackObservationRuleReportChangeConclusionUnchanged
	if !valid {
		return healthConclusion, changeConclusion, changeScaleConclusion, changeProfileConclusion, CombatAttackObservationRuleReportConclusionInvalid
	}
	if changed {
		return healthConclusion, changeConclusion, changeScaleConclusion, changeProfileConclusion, CombatAttackObservationRuleReportConclusionHealthyChanged
	}
	return healthConclusion, changeConclusion, changeScaleConclusion, changeProfileConclusion, CombatAttackObservationRuleReportConclusionHealthyUnchanged
}

func deriveCombatAttackObservationRuleReportDiagnostics(valid bool, comparison CombatAttackObservationRuleSnapshotComparison) ([]CombatAttackObservationRuleReportDiagnosticTopic, CombatAttackObservationRuleReportInspectionProfile) {
	if !valid {
		return []CombatAttackObservationRuleReportDiagnosticTopic{
			CombatAttackObservationRuleReportDiagnosticTopicInvalidRules,
		}, CombatAttackObservationRuleReportInspectionProfileInvalid
	}
	if !comparison.Changed {
		return []CombatAttackObservationRuleReportDiagnosticTopic{}, CombatAttackObservationRuleReportInspectionProfileSteady
	}

	changeConclusion := deriveCombatAttackObservationRuleReportChangeConclusion(comparison)
	scaleConclusion := deriveCombatAttackObservationRuleReportChangeScaleConclusion(comparison)
	addedCount := max(comparison.AddedCount, len(comparison.AddedRules))
	removedCount := max(comparison.RemovedCount, len(comparison.RemovedRules))
	modifiedCount := max(comparison.ModifiedCount, len(comparison.ModifiedRules))
	topics := make([]CombatAttackObservationRuleReportDiagnosticTopic, 0, 4)

	if comparison.BeforeCount == 0 && comparison.AfterCount > 0 && addedCount > 0 && removedCount == 0 && modifiedCount == 0 {
		topics = append(topics,
			CombatAttackObservationRuleReportDiagnosticTopicBootstrap,
			CombatAttackObservationRuleReportDiagnosticTopicStructureChanged,
		)
		if scaleConclusion == CombatAttackObservationRuleReportChangeScaleConclusionLarge {
			topics = append(topics, CombatAttackObservationRuleReportDiagnosticTopicHighChangeVolume)
		}
		return normalizeCombatAttackObservationRuleDiagnosticTopics(topics), CombatAttackObservationRuleReportInspectionProfileBootstrap
	}

	switch changeConclusion {
	case CombatAttackObservationRuleReportChangeConclusionAddedOrRemoved:
		topics = append(topics, CombatAttackObservationRuleReportDiagnosticTopicStructureChanged)
	case CombatAttackObservationRuleReportChangeConclusionModified:
		topics = append(topics, CombatAttackObservationRuleReportDiagnosticTopicMappingChanged)
	case CombatAttackObservationRuleReportChangeConclusionMixed:
		topics = append(topics,
			CombatAttackObservationRuleReportDiagnosticTopicMixedChange,
			CombatAttackObservationRuleReportDiagnosticTopicStructureChanged,
			CombatAttackObservationRuleReportDiagnosticTopicMappingChanged,
		)
	}

	if scaleConclusion == CombatAttackObservationRuleReportChangeScaleConclusionSmall {
		topics = append(topics, CombatAttackObservationRuleReportDiagnosticTopicIncrementalChange)
	}
	if scaleConclusion == CombatAttackObservationRuleReportChangeScaleConclusionLarge {
		topics = append(topics, CombatAttackObservationRuleReportDiagnosticTopicHighChangeVolume)
	}

	switch changeConclusion {
	case CombatAttackObservationRuleReportChangeConclusionModified:
		return normalizeCombatAttackObservationRuleDiagnosticTopics(topics), CombatAttackObservationRuleReportInspectionProfileIncrementalTuning
	case CombatAttackObservationRuleReportChangeConclusionAddedOrRemoved:
		return normalizeCombatAttackObservationRuleDiagnosticTopics(topics), CombatAttackObservationRuleReportInspectionProfileStructuralShift
	case CombatAttackObservationRuleReportChangeConclusionMixed:
		return normalizeCombatAttackObservationRuleDiagnosticTopics(topics), CombatAttackObservationRuleReportInspectionProfileMixedEvolution
	default:
		if scaleConclusion == CombatAttackObservationRuleReportChangeScaleConclusionSmall {
			return normalizeCombatAttackObservationRuleDiagnosticTopics(topics), CombatAttackObservationRuleReportInspectionProfileIncrementalTuning
		}
		return normalizeCombatAttackObservationRuleDiagnosticTopics(topics), CombatAttackObservationRuleReportInspectionProfileStructuralShift
	}
}

func deriveCombatAttackObservationRuleReportChangeConclusion(comparison CombatAttackObservationRuleSnapshotComparison) CombatAttackObservationRuleReportChangeConclusion {
	if !comparison.Changed {
		return CombatAttackObservationRuleReportChangeConclusionUnchanged
	}

	hasAddedOrRemoved := len(comparison.AddedRules) > 0 || len(comparison.RemovedRules) > 0
	hasModified := len(comparison.ModifiedRules) > 0
	switch {
	case hasAddedOrRemoved && hasModified:
		return CombatAttackObservationRuleReportChangeConclusionMixed
	case hasAddedOrRemoved:
		return CombatAttackObservationRuleReportChangeConclusionAddedOrRemoved
	case hasModified:
		return CombatAttackObservationRuleReportChangeConclusionModified
	default:
		return CombatAttackObservationRuleReportChangeConclusionChanged
	}
}

func deriveCombatAttackObservationRuleReportChangeScaleConclusion(comparison CombatAttackObservationRuleSnapshotComparison) CombatAttackObservationRuleReportChangeScaleConclusion {
	if !comparison.Changed {
		return CombatAttackObservationRuleReportChangeScaleConclusionUnchanged
	}

	changeCount := max(comparison.AddedCount, len(comparison.AddedRules)) +
		max(comparison.RemovedCount, len(comparison.RemovedRules)) +
		max(comparison.ModifiedCount, len(comparison.ModifiedRules))
	switch {
	case changeCount == 0:
		return CombatAttackObservationRuleReportChangeScaleConclusionChanged
	case changeCount == 1:
		return CombatAttackObservationRuleReportChangeScaleConclusionSmall
	default:
		return CombatAttackObservationRuleReportChangeScaleConclusionLarge
	}
}

func deriveCombatAttackObservationRuleReportChangeProfileConclusion(changeConclusion CombatAttackObservationRuleReportChangeConclusion, scaleConclusion CombatAttackObservationRuleReportChangeScaleConclusion) CombatAttackObservationRuleReportChangeProfileConclusion {
	if changeConclusion == CombatAttackObservationRuleReportChangeConclusionUnchanged {
		return CombatAttackObservationRuleReportChangeProfileConclusionUnchanged
	}
	if changeConclusion == CombatAttackObservationRuleReportChangeConclusionChanged || scaleConclusion == CombatAttackObservationRuleReportChangeScaleConclusionChanged {
		return CombatAttackObservationRuleReportChangeProfileConclusionChanged
	}

	switch changeConclusion {
	case CombatAttackObservationRuleReportChangeConclusionAddedOrRemoved:
		if scaleConclusion == CombatAttackObservationRuleReportChangeScaleConclusionSmall {
			return CombatAttackObservationRuleReportChangeProfileConclusionSmallAddedOrRemoved
		}
		return CombatAttackObservationRuleReportChangeProfileConclusionLargeAddedOrRemoved
	case CombatAttackObservationRuleReportChangeConclusionModified:
		if scaleConclusion == CombatAttackObservationRuleReportChangeScaleConclusionSmall {
			return CombatAttackObservationRuleReportChangeProfileConclusionSmallModified
		}
		return CombatAttackObservationRuleReportChangeProfileConclusionLargeModified
	case CombatAttackObservationRuleReportChangeConclusionMixed:
		if scaleConclusion == CombatAttackObservationRuleReportChangeScaleConclusionSmall {
			return CombatAttackObservationRuleReportChangeProfileConclusionSmallMixed
		}
		return CombatAttackObservationRuleReportChangeProfileConclusionLargeMixed
	default:
		return CombatAttackObservationRuleReportChangeProfileConclusionChanged
	}
}

func stringifyCombatAttackObservationRuleValidationErrors(errs []error) []string {
	if len(errs) == 0 {
		return []string{}
	}
	out := make([]string, 0, len(errs))
	for _, err := range errs {
		if err == nil {
			continue
		}
		out = append(out, err.Error())
	}
	return normalizeCombatAttackObservationRuleValidationErrors(out)
}

func combatAttackObservationRuleViewsEqual(a, b []CombatAttackObservationRuleView) bool {
	if len(a) != len(b) {
		return false
	}
	for idx := range a {
		if a[idx] != b[idx] {
			return false
		}
	}
	return true
}

func combatAttackObservationRuleViewMappingEqual(a, b CombatAttackObservationRuleView) bool {
	return a.Tag == b.Tag && a.Reason == b.Reason && a.ReasonType == b.ReasonType
}

func deriveCombatAttackObservationTags(event world.ActorAttackedEvent) []world.CombatTag {
	tags := make([]world.CombatTag, 0, len(combatAttackObservationPriority))
	for _, candidate := range combatAttackObservationPriority {
		if combatAttackObservationTagMatchesEvent(candidate.Tag, event) {
			tags = append(tags, candidate.Tag)
		}
	}
	return tags
}

func combatAttackObservationTagMatchesEvent(tag world.CombatTag, event world.ActorAttackedEvent) bool {
	switch tag {
	case world.CombatTagFatalProtected:
		return event.FatalProtected
	case world.CombatTagImmune:
		return event.Immune
	case world.CombatTagExecuted:
		return event.Executed
	case world.CombatTagMissed:
		return event.Missed
	case world.CombatTagBarrierBroken:
		return event.BarrierBroken
	case world.CombatTagShieldBroken:
		return event.ShieldBroken
	case world.CombatTagPerfectBlocked:
		return event.PerfectBlocked
	case world.CombatTagCritical:
		return event.Critical
	case world.CombatTagBlocked:
		return event.Blocked
	case world.CombatTagGlancing:
		return event.Glancing
	default:
		return false
	}
}

// handleControlBuffAdded 在控制效果进入时补一条结构化阶段迁移。
// 施法中的打断迁移由施法链路自己负责，这里只补“纯控制切换”的阶段变化。
func (r *Runtime) handleControlBuffAdded(playerID string, entry buffs.Entry) {
	if playerID == "" || entry.Control == "" {
		return
	}
	if r.currentCombatStage(playerID) != CombatStageControlled {
		return
	}
	if hasOtherActiveControl(r.buffs.Snapshot(playerID), entry.BuffID) {
		return
	}
	r.recordCombatStateTransition(playerID, "", "", CombatStageIdle, CombatStageControlled, "control_applied:"+string(entry.Control))
}

// handleControlBuffRemoved 在控制效果解除后补一条受控恢复迁移。
// 当前阶段先只在完全脱离控制后回到 idle 时发事件，避免把死亡等更高优先级状态误判成解控恢复。
func (r *Runtime) handleControlBuffRemoved(playerID string, entry buffs.Entry) {
	if playerID == "" || entry.Control == "" {
		return
	}
	if r.currentCombatStage(playerID) != CombatStageIdle {
		return
	}
	if hasAnyActiveControl(r.buffs.Snapshot(playerID)) {
		return
	}
	r.recordCombatStateTransition(playerID, "", "", CombatStageControlled, CombatStageIdle, "control_cleared:"+string(entry.Control))
}

func combatStageFromCast(cast *activeSkillCast) CombatStage {
	if cast == nil {
		return CombatStageIdle
	}
	if cast.channeling {
		return CombatStageChanneling
	}
	return CombatStageCasting
}

func cloneCombatStateTransition(transition *CombatStateTransition) *CombatStateTransition {
	if transition == nil {
		return nil
	}
	cloned := *transition
	cloned.ResultTags = cloneCombatResultTags(transition.ResultTags)
	return &cloned
}

func cloneCombatResultTags(tags []world.CombatTag) []world.CombatTag {
	if len(tags) == 0 {
		return nil
	}
	cloned := make([]world.CombatTag, len(tags))
	copy(cloned, tags)
	return cloned
}

func inferCombatTransitionReasonType(reason string, recoveryReason CombatRecoveryReason) CombatTransitionReasonType {
	if recoveryReason != "" {
		return CombatTransitionReasonTypeRecovery
	}
	switch reason {
	case "death":
		return CombatTransitionReasonTypeDeath
	case "fatal_protected":
		return CombatTransitionReasonTypeNearDeath
	case "damage_immune":
		return CombatTransitionReasonTypeImmunity
	case "missed", "glancing":
		return CombatTransitionReasonTypeHitQuality
	case "critical":
		return CombatTransitionReasonTypeCritical
	case "executed":
		return CombatTransitionReasonTypeExecution
	case "shield_broken", "barrier_broken":
		return CombatTransitionReasonTypeDefenseBreak
	case "blocked", "perfect_blocked":
		return CombatTransitionReasonTypeBlock
	case "revive":
		return CombatTransitionReasonTypeRevive
	case "move":
		return CombatTransitionReasonTypeMove
	case "cast_started", "cast_completed", "disconnect", "context_changed":
		return CombatTransitionReasonTypeCast
	case "channel_started":
		return CombatTransitionReasonTypeChannel
	}
	switch {
	case strings.HasPrefix(reason, "control:"),
		strings.HasPrefix(reason, "control_applied:"),
		strings.HasPrefix(reason, "control_cleared:"):
		return CombatTransitionReasonTypeControl
	case strings.HasPrefix(reason, "cast_"):
		return CombatTransitionReasonTypeCast
	case strings.HasPrefix(reason, "channel_"):
		return CombatTransitionReasonTypeChannel
	default:
		return ""
	}
}

func combatActionSourceFromAttackEvent(event world.ActorAttackedEvent) string {
	if event.Kind == world.CombatActionSkill || event.SkillID != "" {
		return "skill"
	}
	return "attack"
}

func hasAnyActiveControl(entries map[string]buffs.Entry) bool {
	return hasOtherActiveControl(entries, "")
}

func hasOtherActiveControl(entries map[string]buffs.Entry, excludedBuffID string) bool {
	now := time.Now()
	for buffID, entry := range entries {
		if buffID == excludedBuffID || entry.Control == "" {
			continue
		}
		if !entry.ExpiresAt.IsZero() && !entry.ExpiresAt.After(now) {
			continue
		}
		return true
	}
	return false
}
