package world

// CommandKind 表示一条已被场景消费的权威命令类别。
//
// 它的存在是为了让外部扩展（例如回合制驱动器）能够感知"某个 Actor 的行动已经结算"，
// 而不必反向解析场景内部命令结构，也不必靠轮询 acknowledgedSequences 猜测。
type CommandKind string

const (
	// CommandKindMove 表示移动命令。
	CommandKindMove CommandKind = "move"
	// CommandKindAttack 表示攻击命令。
	CommandKindAttack CommandKind = "attack"
	// CommandKindSkill 表示技能命令。
	CommandKindSkill CommandKind = "skill"
	// CommandKindHeal 表示治疗命令。
	CommandKindHeal CommandKind = "heal"
	// CommandKindShield 表示护盾命令。
	CommandKindShield CommandKind = "shield"
	// CommandKindRevive 表示复活命令。
	CommandKindRevive CommandKind = "revive"
)

// CommandObserver 观察场景权威命令的消费结果。
//
// 观察者只收到"命令已被消费"的既成事实，不参与结算，也不能修改场景状态。
// 这保证了扩展点不会反过来影响权威裁定结果。
//
// 实现者必须快速且非阻塞：通知发生在场景 Tick 的命令消费临界区内，
// 在回调中访问数据库、调用 HTTP 或等待网络会拖慢整个场景。
type CommandObserver interface {
	// OnCommandConsumed 在一条命令被场景消费后调用。
	// actorID 是命令发起者；kind 是命令类别；sequence 是客户端确认序号（无序号命令为 0）；
	// applied 表示命令是否真正产生了权威效果（例如目标不存在时攻击会被拒绝，applied 为 false）。
	OnCommandConsumed(actorID string, kind CommandKind, sequence uint64, applied bool)
}

// SetCommandObserver 设置场景命令观察者；传入 nil 表示取消观察。
//
// 未设置观察者时场景行为与设置前完全一致，这是该扩展点不破坏原有功能的保证。
// 重复设置时后者生效，便于运行时在不重建场景的前提下替换驱动器。
func (s *Scene) SetCommandObserver(observer CommandObserver) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.commandObserver = observer
}

// commandObserver 返回当前观察者快照，供命令消费路径在锁外读取后回调。
// 观察者字段与命令消费共用同一把锁，避免回调期间被并发替换。
func (s *Scene) commandObserverLocked() CommandObserver {
	return s.commandObserver
}

// Emit 发布一条自定义场景事件。
//
// 这是外部扩展包（例如回合制）向场景事件流发布事件的唯一公开出口。
// 事件会进入统一版本流与事件窗口，因此同样支持断线重连时的增量回放与权威快照纠偏。
//
// 传入 nil 事件会被忽略，不会推进场景版本号。
func (s *Scene) Emit(event Event) {
	if s == nil || event == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.emitEventLocked(event)
}
