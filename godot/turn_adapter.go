package godot

import (
	"errors"

	"github.com/QTTQ/nano-master/world"
	"github.com/QTTQ/nano-master/world/turn"
)

// 回合制协议适配错误。
//
// 这些错误用于把"命令不该被接受"和"命令已入队但尚未结算"区分开，
// 让业务层能决定是提示玩家重试还是忽略这条命令。
var (
	// ErrTurnBattleRequired 表示没有可用的回合战斗。
	ErrTurnBattleRequired = errors.New("turn battle is required")
	// ErrTurnPlayerMismatch 表示命令发起者不是当前行动者。
	ErrTurnPlayerMismatch = errors.New("turn command player is not the current actor")
	// ErrTurnTargetNotInBattle 表示行动目标不在本场战斗中。
	ErrTurnTargetNotInBattle = errors.New("turn action target is not in battle")
)

// ApplyTurnRating 把协议层的评级命令转成回合管理器的评级提交。
//
// 调用方必须保证 battle 已经创建；本函数只做身份与目标校验，
// 评级如何从 EffectID 解析完全由 battle 配置的 RatingProvider 决定。
func ApplyTurnRating(battle *turn.Battle, command TurnRatingCommand) error {
	if battle == nil {
		return ErrTurnBattleRequired
	}
	if err := command.Validate(); err != nil {
		return err
	}
	if current := battle.CurrentActorID(); current != "" && current != command.PlayerID {
		return ErrTurnPlayerMismatch
	}
	_, err := battle.SubmitRating(command.EffectID)
	return err
}

// ApplyTurnAction 把协议层的行动命令转成回合管理器的行动提交。
//
// 它不携带伤害：伤害由服务端的 DamageCalculator 裁定。
// 评级为 pending 时 battle 不会入队也不会推进回合，本函数返回 nil，
// 调用方应当通过 BuildTurnState 读回 LastRating 并提示玩家重念。
func ApplyTurnAction(battle *turn.Battle, command TurnActionCommand) error {
	if battle == nil {
		return ErrTurnBattleRequired
	}
	if err := command.Validate(); err != nil {
		return err
	}
	if current := battle.CurrentActorID(); current != "" && current != command.PlayerID {
		return ErrTurnPlayerMismatch
	}
	if !isTurnParticipant(battle, command.TargetID) {
		return ErrTurnTargetNotInBattle
	}
	kind := world.CombatActionBasic
	if command.Kind == TurnActionKindSkill {
		kind = world.CombatActionSkill
	}
	return battle.SubmitAction(world.AttackCommand{
		TargetID: command.TargetID,
		Kind:     kind,
		SkillID:  command.SkillID,
	})
}

// isTurnParticipant 判断目标是否在本场战斗的参战方里。
//
// 目标不在战斗里时必须显式拒绝：场景会静默丢弃指向未知 Actor 的攻击，
// 回合管理器等不到命令被消费，玩家会卡在当前回合。
func isTurnParticipant(battle *turn.Battle, targetID string) bool {
	for _, participant := range battle.Participants() {
		if participant.ActorID == targetID {
			return true
		}
	}
	return false
}

// BuildTurnState 从权威场景与回合管理器生成下发给客户端的回合状态。
//
// lastDamage 由业务层传入（最近一次结算出的伤害），协议层不自行推导：
// 伤害公式属于业务规则，框架不内置。
func BuildTurnState(scene *world.Scene, battle *turn.Battle, lastDamage int) (TurnState, error) {
	state, err := buildTurnState(scene, battle)
	if err != nil {
		return TurnState{}, err
	}
	state.LastDamage = lastDamage
	return state, nil
}

// BuildTurnStateWithAction 生成带最近一次行动明细的回合状态。
//
// 表现层需要知道"谁打谁、打了多少、为什么是这个数"才能播放结算演出：
// 只给一个伤害数字，客户端无法决定飘字落在谁头上，也无法区分"念错了所以 0 伤害"
// 和"这一回合本来就没出手"。last 为 nil 时行为与 BuildTurnState 一致。
func BuildTurnStateWithAction(scene *world.Scene, battle *turn.Battle, last *TurnActionResult) (TurnState, error) {
	state, err := buildTurnState(scene, battle)
	if err != nil {
		return TurnState{}, err
	}
	if last != nil {
		state.LastAction = last
		state.LastDamage = last.Damage
	}
	return state, nil
}

// buildTurnState 组装不含最近行动明细的回合状态。
func buildTurnState(scene *world.Scene, battle *turn.Battle) (TurnState, error) {
	if scene == nil {
		return TurnState{}, errors.New("world scene is required")
	}
	if battle == nil {
		return TurnState{}, ErrTurnBattleRequired
	}

	state := TurnState{
		Phase:          string(battle.Phase()),
		Round:          battle.Round(),
		MaxRounds:      battle.MaxRounds(),
		CurrentActorID: battle.CurrentActorID(),
		CurrentSide:    string(battle.CurrentSide()),
		Ended:          battle.Ended(),
	}
	if outcome := battle.Outcome(); outcome != turn.OutcomeNone {
		state.Outcome = string(outcome)
	}
	// 评级只对当前行动者有意义；战斗结束后不再下发，避免客户端误判可以继续提交。
	if state.CurrentActorID != "" {
		if rating, ok := battle.RatingFor(state.CurrentActorID); ok {
			state.LastRating = string(rating)
		}
	}

	participants := battle.Participants()
	state.Participants = make([]TurnParticipantState, 0, len(participants))
	for _, participant := range participants {
		actor := scene.Actor(participant.ActorID)
		if actor == nil {
			// 参战方已离开场景时仍要保留条目，否则客户端行动条会缺人。
			state.Participants = append(state.Participants, TurnParticipantState{
				ActorID: participant.ActorID,
				Side:    string(participant.Side),
			})
			continue
		}
		state.Participants = append(state.Participants, TurnParticipantState{
			ActorID: participant.ActorID,
			Side:    string(participant.Side),
			Health:  actor.Health(),
			MaxHP:   actor.MaxHealth(),
			Alive:   actor.Alive(),
		})
	}
	return state, nil
}
