package runtime

import "time"

// SetReviveCooldownDuration 设置玩家死亡后的复活冷却时长。
// 该冷却用于约束“死亡后不能立刻原地复活”，便于团战、野外跑图和副本失败恢复共用同一条基础规则。
func (r *Runtime) SetReviveCooldownDuration(duration time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reviveCooldownDuration = duration
}

// ReviveCooldownDuration 返回当前运行时使用的复活冷却时长。
func (r *Runtime) ReviveCooldownDuration() time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.reviveCooldownDuration
}

// ReviveCooldownUntil 返回玩家当前复活冷却的截止时间。
// 如果冷却已经结束，这里返回零值时间；真正的状态清理由查询和恢复链路统一完成。
func (r *Runtime) ReviveCooldownUntil(playerID string) time.Time {
	if playerID == "" {
		return time.Time{}
	}

	r.reviveCooldownMu.Lock()
	defer r.reviveCooldownMu.Unlock()

	until, ok := r.reviveCooldownUntil[playerID]
	if !ok {
		return time.Time{}
	}
	if !until.After(time.Now()) {
		delete(r.reviveCooldownUntil, playerID)
		return time.Time{}
	}
	return until
}

func (r *Runtime) startReviveCooldown(playerID string) time.Time {
	if playerID == "" {
		return time.Time{}
	}
	duration := r.ReviveCooldownDuration()
	if duration <= 0 {
		r.clearReviveCooldown(playerID)
		return time.Time{}
	}
	until := time.Now().Add(duration)
	r.setReviveCooldown(playerID, until)
	return until
}

func (r *Runtime) restoreReviveCooldown(playerID string, until time.Time) {
	if playerID == "" || until.IsZero() || !until.After(time.Now()) {
		r.clearReviveCooldown(playerID)
		return
	}
	r.setReviveCooldown(playerID, until)
}

func (r *Runtime) clearReviveCooldown(playerID string) {
	if playerID == "" {
		return
	}
	r.reviveCooldownMu.Lock()
	defer r.reviveCooldownMu.Unlock()
	delete(r.reviveCooldownUntil, playerID)
}

func (r *Runtime) setReviveCooldown(playerID string, until time.Time) {
	if playerID == "" {
		return
	}
	r.reviveCooldownMu.Lock()
	defer r.reviveCooldownMu.Unlock()
	if until.IsZero() || !until.After(time.Now()) {
		delete(r.reviveCooldownUntil, playerID)
		return
	}
	r.reviveCooldownUntil[playerID] = until
}
