package runtime

import (
	"time"

	"github.com/QTTQ/nano-masterai/buffs"
	"github.com/QTTQ/nano-masterai/world"
)

type activeSkillCast struct {
	playerID        string
	zoneID          string
	sceneID         string
	targetID        string
	targetIDs       []string
	skillID         string
	damage          int
	manaCost        int
	channelTicks    int
	channelTotal    int
	channelInterval time.Duration
	allowMove       bool
	channeling      bool
	refundable      bool
	cooldown        time.Duration
	sharedCooldown  time.Duration
	completeAt      time.Time
	timer           *time.Timer
}

type runtimeBuffObserver struct {
	runtime *Runtime
}

// OnBuffAdded 在控制类 Buff 进入玩家状态时同步处理施法打断与阶段迁移。
// 这样控制效果与施法状态机会走同一条服务器权威路径，而不是散落在玩法逻辑里。
func (o runtimeBuffObserver) OnBuffAdded(playerID string, entry buffs.Entry) {
	if o.runtime == nil {
		return
	}
	wasCasting := o.runtime.hasActiveSkillCast(playerID)
	switch entry.Control {
	case buffs.ControlStun:
		o.runtime.InterruptSkillCast(playerID, "control:stun")
	case buffs.ControlSilence:
		o.runtime.InterruptSkillCast(playerID, "control:silence")
	}
	if wasCasting {
		return
	}
	o.runtime.handleControlBuffAdded(playerID, entry)
}

// OnBuffRemoved 在控制类 Buff 离开玩家状态时同步处理阶段恢复。
// 它负责把“控制解除后的当前可行动阶段”重新收敛到统一运行时观测中。
func (o runtimeBuffObserver) OnBuffRemoved(playerID string, entry buffs.Entry) {
	if o.runtime == nil {
		return
	}
	o.runtime.handleControlBuffRemoved(playerID, entry)
}

// InterruptSkillCast 中断一个玩家当前正在进行的技能施法。
// 这个入口统一处理退款、状态清理和同步事件，方便移动、控制、切图与断线复用同一逻辑。
func (r *Runtime) InterruptSkillCast(playerID, reason string) bool {
	cast := r.removeActiveSkillCast(playerID)
	if cast == nil {
		return false
	}
	fromStage := combatStageFromCast(cast)
	if cast.timer != nil {
		cast.timer.Stop()
	}
	if cast.refundable && cast.manaCost > 0 {
		_, _ = r.stats.Adjust(playerID, "mana", 0, cast.manaCost)
	}
	if scene := r.world.Scene(cast.zoneID, cast.sceneID); scene != nil {
		scene.EmitCastInterrupted(cast.playerID, cast.targetID, cast.skillID, reason)
	}
	r.recordCombatStateTransition(cast.playerID, cast.zoneID, cast.sceneID, fromStage, r.currentCombatStage(cast.playerID), reason)
	return true
}

func (r *Runtime) interruptAllSkillCasts(reason string) {
	for _, playerCtx := range r.gateway.Players() {
		if playerCtx == nil {
			continue
		}
		r.InterruptSkillCast(playerCtx.ID(), reason)
	}
}

func (r *Runtime) startSkillCast(scene *world.Scene, cast *activeSkillCast, castTime time.Duration) error {
	if scene == nil || cast == nil {
		return nil
	}
	if cast.channelTicks <= 0 {
		cast.channelTicks = 1
	}
	if cast.channelTotal <= 0 {
		cast.channelTotal = cast.channelTicks
	}
	if cast.channelTicks > 1 && cast.channelInterval <= 0 {
		cast.channelInterval = scene.TickInterval()
		if cast.channelInterval <= 0 {
			cast.channelInterval = 50 * time.Millisecond
		}
	}
	cast.refundable = true
	if cast.manaCost > 0 {
		if _, err := r.stats.Adjust(cast.playerID, "mana", 0, -cast.manaCost); err != nil {
			return err
		}
	}
	totalDuration := castTime
	if cast.channelTicks > 1 {
		totalDuration += cast.channelInterval * time.Duration(cast.channelTicks)
	}
	cast.completeAt = time.Now().Add(totalDuration)
	fromStage := r.currentCombatStageIgnoringDeath(cast.playerID)
	if !r.storeActiveSkillCast(cast) {
		if cast.manaCost > 0 {
			_, _ = r.stats.Adjust(cast.playerID, "mana", 0, cast.manaCost)
		}
		return ErrSkillCastInProgress
	}
	r.recordCombatStateTransition(cast.playerID, cast.zoneID, cast.sceneID, fromStage, combatStageFromCast(cast), "cast_started")
	if castTime > 0 {
		cast.timer = time.AfterFunc(castTime, func() {
			r.beginSkillCastResolution(cast.playerID)
		})
	} else if cast.channelTicks > 1 {
		// 纯引导技能没有单独读条阶段，进入施法后就立刻切入 channeling。
		fromStage = combatStageFromCast(cast)
		cast.channeling = true
		r.recordCombatStateTransition(cast.playerID, cast.zoneID, cast.sceneID, fromStage, combatStageFromCast(cast), "channel_started")
		cast.timer = time.AfterFunc(cast.channelInterval, func() {
			r.advanceChannelSkillCast(cast.playerID)
		})
	} else {
		cast.timer = time.AfterFunc(0, func() {
			r.completeSkillCast(cast.playerID)
		})
	}
	scene.EmitCastStarted(cast.playerID, cast.targetID, cast.skillID, totalDuration, cast.completeAt)
	return nil
}

func (r *Runtime) beginSkillCastResolution(playerID string) {
	cast := r.removeActiveSkillCast(playerID)
	if cast == nil {
		return
	}

	scene, ok := r.validateSkillCast(cast)
	if !ok {
		return
	}
	if cast.channelTicks > 1 {
		fromStage := combatStageFromCast(cast)
		cast.channeling = true
		cast.timer = time.AfterFunc(cast.channelInterval, func() {
			r.advanceChannelSkillCast(cast.playerID)
		})
		if !r.storeActiveSkillCast(cast) {
			return
		}
		r.recordCombatStateTransition(cast.playerID, cast.zoneID, cast.sceneID, fromStage, combatStageFromCast(cast), "channel_started")
		return
	}
	r.finishSkillCast(scene, cast)
}

func (r *Runtime) advanceChannelSkillCast(playerID string) {
	cast := r.removeActiveSkillCast(playerID)
	if cast == nil {
		return
	}

	scene, ok := r.validateSkillCast(cast)
	if !ok {
		return
	}

	r.applySkillCastTick(scene, cast)
	cast.refundable = false
	cast.channelTicks--
	if cast.channelTicks > 0 {
		cast.timer = time.AfterFunc(cast.channelInterval, func() {
			r.advanceChannelSkillCast(cast.playerID)
		})
		if !r.storeActiveSkillCast(cast) {
			return
		}
		return
	}
	r.finishSkillCast(scene, cast)
}

func (r *Runtime) completeSkillCast(playerID string) {
	cast := r.removeActiveSkillCast(playerID)
	if cast == nil {
		return
	}

	scene, ok := r.validateSkillCast(cast)
	if !ok {
		return
	}
	r.finishSkillCast(scene, cast)
}

func (r *Runtime) skillCastControlReason(playerID string) string {
	switch {
	case r.buffs.HasControl(playerID, buffs.ControlStun):
		return "control:stun"
	case r.buffs.HasControl(playerID, buffs.ControlSilence):
		return "control:silence"
	default:
		return ""
	}
}

func (r *Runtime) interruptSkillCastOnMove(playerID string) bool {
	r.castMu.Lock()
	cast := r.activeSkillCasts[playerID]
	allowMove := cast != nil && cast.allowMove
	r.castMu.Unlock()
	if allowMove {
		return false
	}
	return r.InterruptSkillCast(playerID, "move")
}

func (r *Runtime) hasActiveSkillCast(playerID string) bool {
	r.castMu.Lock()
	defer r.castMu.Unlock()
	_, ok := r.activeSkillCasts[playerID]
	return ok
}

func (r *Runtime) storeActiveSkillCast(cast *activeSkillCast) bool {
	r.castMu.Lock()
	defer r.castMu.Unlock()
	if _, exists := r.activeSkillCasts[cast.playerID]; exists {
		return false
	}
	r.activeSkillCasts[cast.playerID] = cast
	return true
}

func (r *Runtime) validateSkillCast(cast *activeSkillCast) (*world.Scene, bool) {
	if cast == nil {
		return nil, false
	}
	playerCtx := r.gateway.Player(cast.playerID)
	if playerCtx == nil {
		r.refundSkillCast(cast, "context_changed")
		return nil, false
	}
	zoneID, sceneID := playerCtx.Location()
	if zoneID != cast.zoneID || sceneID != cast.sceneID {
		r.refundSkillCast(cast, "context_changed")
		return nil, false
	}
	scene := r.world.Scene(cast.zoneID, cast.sceneID)
	if scene == nil || scene.Actor(cast.playerID) == nil {
		r.refundSkillCast(cast, "context_changed")
		return nil, false
	}
	if reason := r.skillCastControlReason(cast.playerID); reason != "" {
		r.refundSkillCast(cast, reason)
		return nil, false
	}
	return scene, true
}

func (r *Runtime) applySkillCastTick(scene *world.Scene, cast *activeSkillCast) {
	if scene == nil || cast == nil {
		return
	}
	for _, targetID := range cast.targetIDs {
		scene.EnqueueAttack(cast.playerID, world.AttackCommand{
			TargetID: targetID,
			Kind:     world.CombatActionSkill,
			SkillID:  cast.skillID,
			Damage:   cast.damage,
		})
	}
}

func (r *Runtime) finishSkillCast(scene *world.Scene, cast *activeSkillCast) {
	if scene == nil || cast == nil {
		return
	}
	fromStage := combatStageFromCast(cast)
	now := time.Now()
	if cast.channelTotal <= 1 {
		r.applySkillCastTick(scene, cast)
	}
	r.skills.StartCooldown(cast.playerID, cast.skillID, now, cast.cooldown)
	r.skills.StartSharedCooldown(cast.playerID, now, cast.sharedCooldown)
	scene.EmitCastCompleted(cast.playerID, cast.targetID, cast.skillID, now)
	r.recordCombatStateTransition(cast.playerID, cast.zoneID, cast.sceneID, fromStage, r.currentCombatStage(cast.playerID), "cast_completed")
}

func (r *Runtime) refundSkillCast(cast *activeSkillCast, reason string) {
	if cast == nil {
		return
	}
	fromStage := combatStageFromCast(cast)
	if cast.refundable && cast.manaCost > 0 {
		_, _ = r.stats.Adjust(cast.playerID, "mana", 0, cast.manaCost)
	}
	if scene := r.world.Scene(cast.zoneID, cast.sceneID); scene != nil {
		scene.EmitCastInterrupted(cast.playerID, cast.targetID, cast.skillID, reason)
	}
	r.recordCombatStateTransition(cast.playerID, cast.zoneID, cast.sceneID, fromStage, r.currentCombatStage(cast.playerID), reason)
}

func (r *Runtime) removeActiveSkillCast(playerID string) *activeSkillCast {
	r.castMu.Lock()
	defer r.castMu.Unlock()
	cast := r.activeSkillCasts[playerID]
	if cast != nil {
		delete(r.activeSkillCasts, playerID)
	}
	return cast
}
