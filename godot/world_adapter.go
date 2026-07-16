package godot

import (
	"errors"

	"github.com/QTTQ/nano-master/game"
	"github.com/QTTQ/nano-master/world"
)

// ApplyInput 将已校验的 Godot 输入转换为 world 的权威命令。
// 它不直接修改 Actor，移动何时生效、能否通过碰撞均由场景 Tick 裁定。
func ApplyInput(scene *world.Scene, command InputCommand) error {
	if scene == nil {
		return errors.New("world scene is required")
	}
	if err := command.Validate(); err != nil {
		return err
	}
	if scene.Actor(command.PlayerID) == nil {
		return errors.New("input player is not in scene")
	}
	return scene.EnqueueSequencedMove(command.PlayerID, command.Sequence, world.MoveCommand{DX: command.MoveX, DY: command.MoveY})
}

// ApplySkill 将 Godot 技能意图按内容包解析为权威攻击命令。
// 技能不存在或目标不在当前场景时直接拒绝，客户端不能绕过配置制造任意伤害。
func ApplySkill(scene *world.Scene, content game.Content, command SkillCommand) error {
	if scene == nil {
		return errors.New("world scene is required")
	}
	if err := command.Validate(); err != nil {
		return err
	}
	if scene.Actor(command.PlayerID) == nil || scene.Actor(command.TargetID) == nil {
		return errors.New("skill actor is not in scene")
	}
	skill, ok := content.Skill(command.SkillID)
	if !ok {
		return errors.New("skill content not found")
	}
	attack, err := world.NewAttackCommandFromContent(command.TargetID, skill)
	if err != nil {
		return err
	}
	return scene.EnqueueSequencedAttack(command.PlayerID, command.Sequence, attack)
}

// BuildStateSnapshot 从场景当前权威状态生成一位玩家的 Godot 同步快照。
// 它只读取已经由 Tick 结算完成的 Actor 状态，因此不会把刚入队的客户端意图伪装成服务端结果。
func BuildStateSnapshot(scene *world.Scene, playerID string, acknowledgedSequence uint64) (StateSnapshot, error) {
	if scene == nil {
		return StateSnapshot{}, errors.New("world scene is required")
	}
	actor := scene.Actor(playerID)
	if actor == nil {
		return StateSnapshot{}, errors.New("snapshot player is not in scene")
	}
	x, y := actor.Position()
	actors := make([]ActorState, 0)
	for _, state := range scene.SyncActors() {
		if !scene.CanObserveActor(playerID, state.ActorID) {
			continue
		}
		actors = append(actors, ActorState{ID: state.ActorID, Kind: string(state.Kind), Position: Position{X: state.X, Y: state.Y}, Health: state.Health, MaxHP: state.MaxHP, Alive: state.Alive})
	}
	return StateSnapshot{SceneID: scene.ID(), Tick: uint64(scene.TickCount()), AcknowledgedSequence: acknowledgedSequence, Player: Position{X: x, Y: y}, Health: actor.Health(), Alive: actor.Alive(), Actors: actors}, nil
}
