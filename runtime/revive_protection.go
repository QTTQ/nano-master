package runtime

import "time"

// ReviveProtectionExpiredPayload 表示一次复活保护期结束广播。
// 它用于把“目标何时恢复成正常可受击状态”稳定暴露给客户端、GM 和战报系统。
type ReviveProtectionExpiredPayload struct {
	PlayerID  string    `json:"playerId"`
	ZoneID    string    `json:"zoneId,omitempty"`
	SceneID   string    `json:"sceneId,omitempty"`
	ExpiredAt time.Time `json:"expiredAt"`
}

// ReviveProtectionBrokenPayload 表示一次复活保护期被主动破除的广播。
// 它用于把“玩家因主动出手而结束保护期”的原因稳定暴露给客户端、GM 和战报系统。
type ReviveProtectionBrokenPayload struct {
	PlayerID string    `json:"playerId"`
	ZoneID   string    `json:"zoneId,omitempty"`
	SceneID  string    `json:"sceneId,omitempty"`
	BrokenAt time.Time `json:"brokenAt"`
	Reason   string    `json:"reason"`
	TargetID string    `json:"targetId,omitempty"`
	SkillID  string    `json:"skillId,omitempty"`
}

// SetReviveProtectionDuration 设置复活保护期时长。
// 保护期用于统一约束“刚复活的玩家短时间内不再次吃到伤害”，便于团战、跑图和野外复活复用。
func (r *Runtime) SetReviveProtectionDuration(duration time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reviveProtectionDuration = duration
}

// ReviveProtectionDuration 返回当前运行时使用的复活保护期时长。
func (r *Runtime) ReviveProtectionDuration() time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.reviveProtectionDuration
}

// ReviveProtectionUntil 返回玩家当前复活保护期的截止时间。
// 如果保护期已经结束，这里返回零值时间；真正的状态清理由过期定时器统一完成。
func (r *Runtime) ReviveProtectionUntil(playerID string) time.Time {
	if playerID == "" {
		return time.Time{}
	}

	r.reviveProtectionMu.Lock()
	defer r.reviveProtectionMu.Unlock()

	until, ok := r.reviveProtectionUntil[playerID]
	if !ok {
		return time.Time{}
	}
	if !until.After(time.Now()) {
		return time.Time{}
	}
	return until
}

func (r *Runtime) hasReviveProtection(playerID string) bool {
	return !r.ReviveProtectionUntil(playerID).IsZero()
}

func (r *Runtime) startReviveProtection(playerID string) time.Time {
	if playerID == "" {
		return time.Time{}
	}
	duration := r.ReviveProtectionDuration()
	if duration <= 0 {
		r.clearReviveProtection(playerID)
		return time.Time{}
	}
	until := time.Now().Add(duration)
	r.setReviveProtection(playerID, until)
	return until
}

func (r *Runtime) restoreReviveProtection(playerID string, until time.Time) {
	if playerID == "" || until.IsZero() || !until.After(time.Now()) {
		r.clearReviveProtection(playerID)
		return
	}
	r.setReviveProtection(playerID, until)
}

func (r *Runtime) clearReviveProtection(playerID string) {
	if playerID == "" {
		return
	}
	r.reviveProtectionMu.Lock()
	defer r.reviveProtectionMu.Unlock()
	if timer := r.reviveProtectionTimers[playerID]; timer != nil {
		timer.Stop()
		delete(r.reviveProtectionTimers, playerID)
	}
	delete(r.reviveProtectionUntil, playerID)
}

// breakReviveProtection 在玩家主动出手时立刻破除复活保护期，并向场景广播原因。
// 它让“主动出手即失去保护期”成为统一运行时规则，而不是散落在具体玩法判断里。
func (r *Runtime) breakReviveProtection(playerID, reason, targetID, skillID string) bool {
	if playerID == "" {
		return false
	}

	r.reviveProtectionMu.Lock()
	until, ok := r.reviveProtectionUntil[playerID]
	if !ok || until.IsZero() || !until.After(time.Now()) {
		r.reviveProtectionMu.Unlock()
		return false
	}
	if timer := r.reviveProtectionTimers[playerID]; timer != nil {
		timer.Stop()
		delete(r.reviveProtectionTimers, playerID)
	}
	delete(r.reviveProtectionUntil, playerID)
	r.reviveProtectionMu.Unlock()

	playerCtx := r.gateway.Player(playerID)
	if playerCtx == nil {
		return true
	}
	zoneID, sceneID := playerCtx.Location()
	if zoneID == "" || sceneID == "" {
		return true
	}
	// 主动出手破除保护期后，也补一条结构化恢复观测，
	// 让外部系统能直接知道角色当前回到了哪个可战斗阶段，而不必只靠 broken 广播猜测。
	r.recordCombatStateObservationWithContext(
		playerID,
		zoneID,
		sceneID,
		r.currentCombatStage(playerID),
		"revive_protection_broken",
		CombatRecoveryReasonBroken,
		reason,
		targetID,
		skillID,
		nil,
	)
	_, _ = r.broadcast.Scene(zoneID, sceneID, "combat.revive_protection.broken", ReviveProtectionBrokenPayload{
		PlayerID: playerID,
		ZoneID:   zoneID,
		SceneID:  sceneID,
		BrokenAt: time.Now(),
		Reason:   reason,
		TargetID: targetID,
		SkillID:  skillID,
	})
	return true
}

func (r *Runtime) setReviveProtection(playerID string, until time.Time) {
	if playerID == "" {
		return
	}
	r.reviveProtectionMu.Lock()
	if timer := r.reviveProtectionTimers[playerID]; timer != nil {
		timer.Stop()
		delete(r.reviveProtectionTimers, playerID)
	}
	if until.IsZero() {
		delete(r.reviveProtectionUntil, playerID)
		r.reviveProtectionMu.Unlock()
		return
	}
	r.reviveProtectionUntil[playerID] = until
	delay := time.Until(until)
	if delay <= 0 {
		r.reviveProtectionMu.Unlock()
		r.handleReviveProtectionExpired(playerID, until)
		return
	}
	r.reviveProtectionTimers[playerID] = time.AfterFunc(delay, func() {
		r.handleReviveProtectionExpired(playerID, until)
	})
	r.reviveProtectionMu.Unlock()
}

// handleReviveProtectionExpired 统一收口复活保护期到时后的状态清理与广播。
// 旧定时器如果晚到，会通过截止时间比对自动失效，避免覆盖更新后的保护期。
func (r *Runtime) handleReviveProtectionExpired(playerID string, expectedUntil time.Time) {
	if playerID == "" {
		return
	}

	r.reviveProtectionMu.Lock()
	currentUntil, ok := r.reviveProtectionUntil[playerID]
	if !ok || currentUntil.IsZero() || !currentUntil.Equal(expectedUntil) || currentUntil.After(time.Now()) {
		r.reviveProtectionMu.Unlock()
		return
	}
	delete(r.reviveProtectionUntil, playerID)
	delete(r.reviveProtectionTimers, playerID)
	r.reviveProtectionMu.Unlock()

	playerCtx := r.gateway.Player(playerID)
	if playerCtx == nil {
		return
	}
	zoneID, sceneID := playerCtx.Location()
	if zoneID == "" || sceneID == "" {
		return
	}
	// 保护期结束时角色通常已经处于 idle，但这里仍补一条结构化恢复观测，
	// 方便快照、重连和排障层明确知道“保护结束后已经回到当前可战斗阶段”。
	r.recordCombatStateObservationWithContext(
		playerID,
		zoneID,
		sceneID,
		r.currentCombatStage(playerID),
		"revive_protection_expired",
		CombatRecoveryReasonExpired,
		"",
		"",
		"",
		nil,
	)
	_, _ = r.broadcast.Scene(zoneID, sceneID, "combat.revive_protection.expired", ReviveProtectionExpiredPayload{
		PlayerID:  playerID,
		ZoneID:    zoneID,
		SceneID:   sceneID,
		ExpiredAt: currentUntil,
	})
}
