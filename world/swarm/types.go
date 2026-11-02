package swarm

// TargetMode 表示怪群挑选攻击目标时使用的策略。
// Task 1 只保留最小枚举，后续仇恨和技能逻辑都基于这里扩展。
type TargetMode string

const (
	// TargetModeNearestPlayer 表示首次按最近玩家获取目标。
	// 进入战斗后如果当前目标仍然有效则继续保持，只有当前目标失效时才重新按最近玩家选择。
	TargetModeNearestPlayer TargetMode = "nearest_player"
)

// Point 表示二维整点坐标。
// 怪群纯模型只记录出生点，不在这里引入寻路或连续位移语义。
type Point struct {
	X int
	Y int
}

// Config 描述创建怪群时所需的最小静态配置。
// 这份配置只覆盖数量、血量、伤害和出生点，避免提前引入行为层状态。
type Config struct {
	GroupID      string
	UnitCount    int
	UnitMaxHP    int
	AttackDamage int
	TargetMode   TargetMode
	Behavior     BehaviorConfig
	SpawnPoints  []Point
}

// BehaviorConfig 描述怪群行为层需要的最小静态参数。
// 这里把索敌半径、攻击半径和攻击间隔留在纯模型中，避免行为判断依赖 Scene 运行时。
type BehaviorConfig struct {
	AcquireRadius       int
	AttackRadius        int
	AttackIntervalTicks uint64
}

// TargetCandidate 描述一次行为更新时可供挑选的目标。
// Distance 口径统一为上层传入的离散距离值，纯模型只比较大小，不负责具体几何算法。
type TargetCandidate struct {
	ActorID  string
	Distance int
	Alive    bool
}

// BehaviorInput 描述一次行为推进所需的外部输入。
// 纯模型只消费当前 Tick 和候选目标，不直接持有场景对象或寻路结果。
type BehaviorInput struct {
	SceneTick  uint64
	Candidates []TargetCandidate
}

// BehaviorState 描述怪群当前的最小行为态。
// 它只覆盖当前目标、是否处于战斗、下次可攻击 Tick 和攻击是否就绪。
type BehaviorState struct {
	CurrentTargetID string
	InCombat        bool
	NextAttackTick  uint64
	AttackReady     bool
}

// UnitSnapshot 表示单个怪物单位的稳定快照。
// 它用于测试、存档恢复和上层状态同步，不暴露运行时内部指针。
type UnitSnapshot struct {
	HP         int
	Alive      bool
	SpawnPoint Point
}

// GroupSnapshot 表示整个怪群的稳定快照。
// 快照既保留静态配置，也保留单位当前存活状态，便于完整恢复。
type GroupSnapshot struct {
	GroupID       string
	UnitMaxHP     int
	AttackDamage  int
	TargetMode    TargetMode
	Behavior      BehaviorConfig
	SpawnPoints   []Point
	AliveCount    int
	TotalCount    int
	Units         []UnitSnapshot
	BehaviorState BehaviorState
}

// SyncSummary 表示怪群对外同步所需的最小摘要。
// 与 GroupSnapshot 的区别是不展开 Units，专门服务于每帧按观察者读取的只读同步路径。
type SyncSummary struct {
	GroupID       string
	SpawnPoints   []Point
	AliveCount    int
	TotalCount    int
	Behavior      BehaviorConfig
	BehaviorState BehaviorState
}

// DamageResult 描述一次群体受伤后的结果摘要。
// 上层先只关心击杀数量和剩余存活数，避免过早扩大结算面。
type DamageResult struct {
	Killed         int
	RemainingAlive int
}

// Valid 返回目标选择策略是否处于当前模型允许的最小集合内。
// Task 1 只接受“首次最近、有效则保留、失效再重选”的最近玩家策略，避免零值或未知枚举混入快照和运行时状态。
func (m TargetMode) Valid() bool {
	return m == TargetModeNearestPlayer
}
