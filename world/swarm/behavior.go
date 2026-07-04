package swarm

// UpdateBehavior 按输入候选目标推进怪群的最小行为状态。
// 这里故意只做纯模型判断：首次按最近目标获取、当前目标有效时保持锁定、失效时再重选，以及脱战和攻击冷却就绪。
// 它不引入 Scene、寻路或仇恨表。
func (g *Group) UpdateBehavior(input BehaviorInput) BehaviorState {
	if g == nil {
		return BehaviorState{}
	}
	if g.aliveCount() == 0 {
		g.behaviorState = BehaviorState{}
		return g.behaviorState
	}

	target, ok := selectBehaviorTarget(input.Candidates, g.behaviorState.CurrentTargetID, g.behavior)
	if !ok {
		g.behaviorState = BehaviorState{}
		return g.behaviorState
	}

	state := g.behaviorState
	targetChanged := state.CurrentTargetID != target.ActorID
	state.CurrentTargetID = target.ActorID
	state.InCombat = true
	if targetChanged {
		state.NextAttackTick = input.SceneTick + g.behavior.AttackIntervalTicks
	}
	state.AttackReady = target.Distance <= g.behavior.AttackRadius && input.SceneTick >= state.NextAttackTick

	g.behaviorState = state
	return g.behaviorState
}

// ConsumeAttack 在一次攻击真正被消费后推进下一次冷却。
// 这样驱动层只需要在命中或出手成立时告知纯模型，避免冷却结束后每个 Tick 重复出手。
func (g *Group) ConsumeAttack(sceneTick uint64) BehaviorState {
	if g == nil {
		return BehaviorState{}
	}
	if g.aliveCount() == 0 {
		g.behaviorState = BehaviorState{}
		return g.behaviorState
	}

	state := g.behaviorState
	if state.CurrentTargetID == "" || !state.InCombat || sceneTick < state.NextAttackTick {
		state.AttackReady = false
		g.behaviorState = state
		return g.behaviorState
	}

	state.NextAttackTick = sceneTick + g.behavior.AttackIntervalTicks
	state.AttackReady = false
	g.behaviorState = state
	return g.behaviorState
}

func validateBehaviorConfig(cfg BehaviorConfig) bool {
	return cfg.AcquireRadius >= 0 && cfg.AttackRadius >= 0
}

func validateBehaviorState(state BehaviorState, aliveCount int) bool {
	if aliveCount == 0 {
		return state == (BehaviorState{})
	}
	if state.CurrentTargetID == "" {
		return state == (BehaviorState{})
	}
	return state.InCombat
}

func sanitizeBehaviorState(state BehaviorState, aliveCount int) BehaviorState {
	if aliveCount == 0 {
		return BehaviorState{}
	}
	return state
}

// selectBehaviorTarget 封装怪群当前的最小选目标契约。
// 如果当前目标仍然是有效候选，就继续保留，避免因为更近的新候选抖动切换并反复推迟攻击冷却。
func selectBehaviorTarget(candidates []TargetCandidate, currentTargetID string, cfg BehaviorConfig) (TargetCandidate, bool) {
	if currentTargetID != "" {
		for _, candidate := range candidates {
			if candidate.ActorID == currentTargetID && isValidTargetCandidate(candidate, cfg) {
				return candidate, true
			}
		}
	}
	return selectTargetCandidate(candidates, cfg)
}

func selectTargetCandidate(candidates []TargetCandidate, cfg BehaviorConfig) (TargetCandidate, bool) {
	var (
		best  TargetCandidate
		found bool
	)

	for _, candidate := range candidates {
		if !isValidTargetCandidate(candidate, cfg) {
			continue
		}
		if !found || candidate.Distance < best.Distance || (candidate.Distance == best.Distance && candidate.ActorID < best.ActorID) {
			best = candidate
			found = true
		}
	}

	return best, found
}

func isValidTargetCandidate(candidate TargetCandidate, cfg BehaviorConfig) bool {
	if !candidate.Alive || candidate.ActorID == "" {
		return false
	}
	return candidate.Distance >= 0 && candidate.Distance <= cfg.AcquireRadius
}
