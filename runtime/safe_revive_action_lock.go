package runtime

import "time"

// SafeReviveActionLockExpiredPayload 表示一次安全区复活行动锁自然结束广播。
// 它用于把“角色何时恢复正常移动和出手”稳定暴露给客户端、GM 和排障系统。
type SafeReviveActionLockExpiredPayload struct {
	PlayerID  string    `json:"playerId"`
	ZoneID    string    `json:"zoneId,omitempty"`
	SceneID   string    `json:"sceneId,omitempty"`
	ExpiredAt time.Time `json:"expiredAt"`
}

// SetSafeReviveActionLockDuration 设置安全区复活后的行动锁时长。
// 只有复活到安全区类落点时才会启用这段时间，期间主动移动和出手都会被统一拒绝。
func (r *Runtime) SetSafeReviveActionLockDuration(duration time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.safeReviveActionLockDuration = duration
}

// SafeReviveActionLockDuration 返回当前运行时使用的安全区复活行动锁时长。
func (r *Runtime) SafeReviveActionLockDuration() time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.safeReviveActionLockDuration
}

// SafeReviveActionLockedUntil 返回玩家当前安全区复活行动锁的截止时间。
// 如果锁已经结束，这里返回零值时间，并在读取时顺手清理过期状态。
func (r *Runtime) SafeReviveActionLockedUntil(playerID string) time.Time {
	if playerID == "" {
		return time.Time{}
	}

	r.safeReviveActionLockMu.Lock()
	defer r.safeReviveActionLockMu.Unlock()

	until, ok := r.safeReviveActionLockUntil[playerID]
	if !ok {
		return time.Time{}
	}
	if !until.After(time.Now()) {
		delete(r.safeReviveActionLockUntil, playerID)
		return time.Time{}
	}
	return until
}

func (r *Runtime) hasSafeReviveActionLock(playerID string) bool {
	return !r.SafeReviveActionLockedUntil(playerID).IsZero()
}

func (r *Runtime) startSafeReviveActionLock(playerID string) time.Time {
	if playerID == "" {
		return time.Time{}
	}
	duration := r.SafeReviveActionLockDuration()
	if duration <= 0 {
		r.clearSafeReviveActionLock(playerID)
		return time.Time{}
	}
	until := time.Now().Add(duration)
	r.setSafeReviveActionLock(playerID, until)
	return until
}

func (r *Runtime) restoreSafeReviveActionLock(playerID string, until time.Time) {
	if playerID == "" || until.IsZero() || !until.After(time.Now()) {
		r.clearSafeReviveActionLock(playerID)
		return
	}
	r.setSafeReviveActionLock(playerID, until)
}

func (r *Runtime) clearSafeReviveActionLock(playerID string) {
	if playerID == "" {
		return
	}
	r.safeReviveActionLockMu.Lock()
	defer r.safeReviveActionLockMu.Unlock()
	if timer := r.safeReviveActionLockTimers[playerID]; timer != nil {
		timer.Stop()
		delete(r.safeReviveActionLockTimers, playerID)
	}
	delete(r.safeReviveActionLockUntil, playerID)
}

func (r *Runtime) setSafeReviveActionLock(playerID string, until time.Time) {
	if playerID == "" {
		return
	}
	r.safeReviveActionLockMu.Lock()
	if timer := r.safeReviveActionLockTimers[playerID]; timer != nil {
		timer.Stop()
		delete(r.safeReviveActionLockTimers, playerID)
	}
	if until.IsZero() || !until.After(time.Now()) {
		delete(r.safeReviveActionLockUntil, playerID)
		r.safeReviveActionLockMu.Unlock()
		return
	}
	r.safeReviveActionLockUntil[playerID] = until
	delay := time.Until(until)
	if delay <= 0 {
		r.safeReviveActionLockMu.Unlock()
		r.handleSafeReviveActionLockExpired(playerID, until)
		return
	}
	r.safeReviveActionLockTimers[playerID] = time.AfterFunc(delay, func() {
		r.handleSafeReviveActionLockExpired(playerID, until)
	})
	r.safeReviveActionLockMu.Unlock()
}

func (r *Runtime) setPendingReviveDestinationKind(playerID string, kind ReviveDestinationKind) {
	if playerID == "" {
		return
	}
	r.safeReviveActionLockMu.Lock()
	defer r.safeReviveActionLockMu.Unlock()
	if kind == "" {
		delete(r.pendingReviveKinds, playerID)
		return
	}
	r.pendingReviveKinds[playerID] = kind
}

func (r *Runtime) clearPendingReviveDestinationKind(playerID string) {
	if playerID == "" {
		return
	}
	r.safeReviveActionLockMu.Lock()
	defer r.safeReviveActionLockMu.Unlock()
	delete(r.pendingReviveKinds, playerID)
}

func (r *Runtime) consumePendingReviveDestinationKind(playerID string) ReviveDestinationKind {
	if playerID == "" {
		return ""
	}
	r.safeReviveActionLockMu.Lock()
	defer r.safeReviveActionLockMu.Unlock()
	kind := r.pendingReviveKinds[playerID]
	delete(r.pendingReviveKinds, playerID)
	return kind
}

func (r *Runtime) ensureSafeReviveActionUnlocked(playerID string) error {
	if r.hasSafeReviveActionLock(playerID) {
		return ErrActionBlockedBySafeReviveLock
	}
	return nil
}

// handleSafeReviveActionLockExpired 统一收口安全区复活行动锁到时后的状态清理、广播和恢复观测。
// 旧定时器如果晚到，会通过截止时间比对自动失效，避免覆盖更新后的行动锁。
func (r *Runtime) handleSafeReviveActionLockExpired(playerID string, expectedUntil time.Time) {
	if playerID == "" {
		return
	}

	r.safeReviveActionLockMu.Lock()
	currentUntil, ok := r.safeReviveActionLockUntil[playerID]
	if !ok || currentUntil.IsZero() || !currentUntil.Equal(expectedUntil) || currentUntil.After(time.Now()) {
		r.safeReviveActionLockMu.Unlock()
		return
	}
	delete(r.safeReviveActionLockUntil, playerID)
	delete(r.safeReviveActionLockTimers, playerID)
	r.safeReviveActionLockMu.Unlock()

	playerCtx := r.gateway.Player(playerID)
	if playerCtx == nil {
		return
	}
	zoneID, sceneID := playerCtx.Location()
	if zoneID == "" || sceneID == "" {
		return
	}

	// 安全区复活行动锁结束时也补一条结构化恢复观测，
	// 让外部系统不必自己计时猜测角色是否已经恢复正常行动。
	r.recordCombatStateObservationWithContext(
		playerID,
		zoneID,
		sceneID,
		r.currentCombatStage(playerID),
		"safe_revive_action_lock_expired",
		CombatRecoveryReasonExpired,
		"",
		"",
		"",
		nil,
	)
	_, _ = r.broadcast.Scene(zoneID, sceneID, "combat.safe_revive_action_lock.expired", SafeReviveActionLockExpiredPayload{
		PlayerID:  playerID,
		ZoneID:    zoneID,
		SceneID:   sceneID,
		ExpiredAt: currentUntil,
	})
}
