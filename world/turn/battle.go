// Package turn 提供回合制战斗状态机。
//
// 它以 world.Driver 和 world.CommandObserver 的形式挂接在既有权威场景上，
// 不修改场景内部循环，也不要求场景进入"回合模式"。
// 同一个场景可以同时挂实时驱动和回合驱动，因此实时探索与回合战斗可以共存。
//
// 设计边界：
//   - 框架不关心"评级"从哪里来（端侧评测、客户端上报、服务端复核），
//     只通过 RatingProvider 接收一个已确定的评级。
//   - 框架不内置伤害公式，伤害由业务实现 world.DamageCalculator 决定。
//   - 回合管理器只负责"现在轮到谁"和"战斗是否结束"，不负责结算数值。
package turn

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/QTTQ/nano-master/world"
)

// Phase 表示回合战斗当前所处的阶段。
type Phase string

const (
	// PhaseIdle 表示战斗尚未开始。
	PhaseIdle Phase = "idle"
	// PhaseAwaitingActor 表示正在等待当前行动者提交行动。
	PhaseAwaitingActor Phase = "awaiting_actor"
	// PhaseEnemyTurn 表示当前行动者是敌方，由 EnemyPlanner 决策。
	PhaseEnemyTurn Phase = "enemy_turn"
	// PhaseEnded 表示战斗已经结束。
	PhaseEnded Phase = "ended"
)

// Outcome 表示战斗结束时的结果。
type Outcome string

const (
	// OutcomeNone 表示战斗尚未结束。
	OutcomeNone Outcome = ""
	// OutcomeVictory 表示玩家一方获胜。
	OutcomeVictory Outcome = "victory"
	// OutcomeDefeat 表示玩家一方失败。
	OutcomeDefeat Outcome = "defeat"
	// OutcomeDraw 表示达到回合上限仍未分出胜负。
	OutcomeDraw Outcome = "draw"
	// OutcomeAborted 表示战斗被外部中止。
	OutcomeAborted Outcome = "aborted"
)

// Side 表示行动者所属阵营。
type Side string

const (
	// SidePlayer 表示玩家一方。
	SidePlayer Side = "player"
	// SideEnemy 表示敌方。
	SideEnemy Side = "enemy"
)

// ErrBattleEnded 表示战斗已经结束，无法继续提交行动或评级。
var ErrBattleEnded = errors.New("turn battle already ended")

// ErrNotAwaitingActor 表示当前不在等待该行动者行动。
var ErrNotAwaitingActor = errors.New("turn is not awaiting this actor")

// ErrUnknownActor 表示行动者不在本场战斗的参与者列表中。
var ErrUnknownActor = errors.New("actor is not a participant of this battle")

// ErrNoRatingSubmitted 表示当前行动者尚未提交评级。
var ErrNoRatingSubmitted = errors.New("no rating submitted for current actor")

// Rating 表示一次行动的表现评级。
//
// 框架只识别这四个标准值，不关心它们的判定阈值；
// 阈值、置信度和打分权重全部由业务层决定。
type Rating string

const (
	// RatingPerfect 表示完美表现。
	RatingPerfect Rating = "perfect"
	// RatingGood 表示合格表现。
	RatingGood Rating = "good"
	// RatingFail 表示失败表现。
	RatingFail Rating = "fail"
	// RatingPending 表示评测置信度不足，需要重试。
	// 业务层应把它当作"本次行动不结算"处理，而不是失败。
	RatingPending Rating = "pending"
)

// RatingProvider 把一次行动的表现评级交给回合管理器。
//
// 框架不校验评级来源：低风险场景可以直接采信客户端上报，
// 高风险场景可以在实现里附加服务端复核、抽样审计或异常检测。
type RatingProvider interface {
	// ResolveRating 返回某次行动的评级。
	// effectID 是业务自定义的凭证（例如录音标识、句子标识或行动令牌）。
	ResolveRating(actorID, effectID string) (Rating, error)
}

// RatingFunc 让普通函数满足 RatingProvider，避免业务为单次实现额外定义类型。
type RatingFunc func(actorID, effectID string) (Rating, error)

// ResolveRating 调用底层函数。
func (f RatingFunc) ResolveRating(actorID, effectID string) (Rating, error) {
	return f(actorID, effectID)
}

// ClientTrustedRating 直接采信客户端上报的评级，不做任何校验。
//
// 适用于评测在端侧完成、评级随行动命令一起提交的场景：服务端不重复评测，
// 因此不引入额外请求和等待。
// 它不防作弊，仅适用于"作弊动机低、体验优先"的场景。
type ClientTrustedRating struct{}

// ResolveRating 直接返回客户端上报的评级。
func (ClientTrustedRating) ResolveRating(_, effectID string) (Rating, error) {
	if effectID == "" {
		return "", ErrNoRatingSubmitted
	}
	return Rating(effectID), nil
}

// Participant 描述一个战斗参与者。
type Participant struct {
	// ActorID 是参与者在权威场景中的 Actor 标识。
	ActorID string
	// Side 是参与者所属阵营。
	Side Side
	// Order 是行动顺序权重，数值越小越先行动；相同权重按加入顺序。
	Order int
}

// EnemyPlanner 为敌方回合选择行动。
//
// 框架不内置敌方 AI：回合制的敌方决策通常是"按回合表出招"或"按玩家评级调整"，
// 由业务层实现。返回 nil 表示敌方本回合放弃行动。
type EnemyPlanner interface {
	// PlanEnemyAction 返回敌方本回合要提交的行动命令。
	PlanEnemyAction(battle *Battle, actorID string) *world.AttackCommand
}

// EnemyPlanFunc 让普通函数满足 EnemyPlanner。
type EnemyPlanFunc func(battle *Battle, actorID string) *world.AttackCommand

// PlanEnemyAction 调用底层函数。
func (f EnemyPlanFunc) PlanEnemyAction(battle *Battle, actorID string) *world.AttackCommand {
	return f(battle, actorID)
}

// Config 描述一场回合战斗的静态配置。
type Config struct {
	// Participants 是参与者列表，至少需要一个玩家方和一个敌方。
	Participants []Participant
	// MaxRounds 是回合上限；0 表示不限制。
	// 达到上限仍未分出胜负时战斗以平局结束。
	MaxRounds int
	// Ratings 是评级来源；为空时使用 ClientTrustedRating。
	Ratings RatingProvider
	// EnemyPlanner 是敌方决策器；为空时敌方每回合放弃行动。
	EnemyPlanner EnemyPlanner
	// AutoAdvanceEnemy 为 true 时，敌方回合在 Tick 中自动推进；
	// 为 false 时需要业务显式调用 SubmitEnemyAction。
	AutoAdvanceEnemy bool
	// EnemyTurnDelay 是敌方回合开始前的等待时间，用于给表现层留出时间。
	EnemyTurnDelay time.Duration
	// SequenceStart 是首个行动命令的客户端确认序号起点。
	SequenceStart uint64
}

// Battle 是回合战斗状态机。
//
// 它同时实现 world.Driver 和 world.CommandObserver：
// 前者用于在 Tick 中推进敌方回合，后者用于感知玩家行动已经结算。
type Battle struct {
	scene  *world.Scene
	config Config

	mu        sync.RWMutex
	phase     Phase
	outcome   Outcome
	round     int
	order     []*Participant
	current   int
	sequence  uint64
	ratings   map[string]Rating
	// pendingTick 是敌方回合最早可以行动的场景 Tick 计数；0 表示不延迟。
	// 用场景 Tick 而不是墙上时钟，是为了让敌方延迟在测试和回放中可复现。
	pendingTick int64
	// turnToken 在每次进入新回合时递增，用于识别"基于过期快照的推进请求"。
	turnToken uint64
	ended     bool
}

// NewBattle 创建一个回合战斗并挂接到场景上。
//
// 战斗不会立刻开始，需要调用 Start。
// 传入 nil 场景会返回错误，因为回合战斗必须依赖权威场景做结算。
func NewBattle(scene *world.Scene, config Config) (*Battle, error) {
	if scene == nil {
		return nil, errors.New("turn battle requires a scene")
	}
	if len(config.Participants) == 0 {
		return nil, errors.New("turn battle requires at least one participant")
	}
	hasPlayer, hasEnemy := false, false
	order := make([]*Participant, 0, len(config.Participants))
	for index := range config.Participants {
		participant := config.Participants[index]
		if participant.ActorID == "" {
			return nil, fmt.Errorf("participant %d has empty actor id", index)
		}
		switch participant.Side {
		case SidePlayer:
			hasPlayer = true
		case SideEnemy:
			hasEnemy = true
		default:
			return nil, fmt.Errorf("participant %q has invalid side %q", participant.ActorID, participant.Side)
		}
		copied := participant
		order = append(order, &copied)
	}
	if !hasPlayer || !hasEnemy {
		return nil, errors.New("turn battle requires both player and enemy participants")
	}
	if config.Ratings == nil {
		config.Ratings = ClientTrustedRating{}
	}
	if config.SequenceStart == 0 {
		config.SequenceStart = 1
	}

	// 稳定排序：相同 Order 保持配置顺序，保证行动顺序可预期。
	for i := 1; i < len(order); i++ {
		for j := i; j > 0 && order[j-1].Order > order[j].Order; j-- {
			order[j-1], order[j] = order[j], order[j-1]
		}
	}

	battle := &Battle{
		scene:    scene,
		config:   config,
		phase:    PhaseIdle,
		outcome:  OutcomeNone,
		round:    0,
		order:    order,
		current:  0,
		sequence: config.SequenceStart,
		ratings:  make(map[string]Rating, len(order)),
	}
	scene.AddDriver(battle)
	scene.SetCommandObserver(battle)
	return battle, nil
}

// Scene 返回战斗所在的权威场景。
func (b *Battle) Scene() *world.Scene { return b.scene }

// Phase 返回当前阶段。
func (b *Battle) Phase() Phase {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.phase
}

// Outcome 返回战斗结果；未结束时返回 OutcomeNone。
func (b *Battle) Outcome() Outcome {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.outcome
}

// Round 返回当前回合数，从 1 开始；未开始时为 0。
func (b *Battle) Round() int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.round
}

// Ended 返回战斗是否已经结束。
func (b *Battle) Ended() bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.ended
}

// CurrentActorID 返回当前行动者标识；战斗未开始或已结束时返回空串。
func (b *Battle) CurrentActorID() string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.currentActorIDLocked()
}

// currentActorIDLocked 在持锁前提下返回当前行动者。
func (b *Battle) currentActorIDLocked() string {
	if b.ended || b.phase == PhaseIdle || b.current >= len(b.order) {
		return ""
	}
	return b.order[b.current].ActorID
}

// CurrentSide 返回当前行动者阵营。
func (b *Battle) CurrentSide() Side {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.ended || b.phase == PhaseIdle || b.current >= len(b.order) {
		return ""
	}
	return b.order[b.current].Side
}

// CurrentRating 返回当前行动者已提交的评级。
// 尚未提交时返回 ErrNoRatingSubmitted。
func (b *Battle) CurrentRating() (Rating, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	actorID := b.currentActorIDLocked()
	if actorID == "" {
		return "", ErrBattleEnded
	}
	rating, ok := b.ratings[actorID]
	if !ok {
		return "", ErrNoRatingSubmitted
	}
	return rating, nil
}

// RatingFor 返回指定行动者最近一次提交的评级。
func (b *Battle) RatingFor(actorID string) (Rating, bool) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	rating, ok := b.ratings[actorID]
	return rating, ok
}

// MaxRounds 返回回合上限；0 表示不限制。
//
// 表现层需要它来展示"第几回合 / 共几回合"，因此对外只读暴露。
func (b *Battle) MaxRounds() int {
	return b.config.MaxRounds
}

// Participants 按行动顺序返回参战方快照。
//
// 返回的是副本，调用方修改不会影响状态机；顺序与实际行动顺序一致，
// 因此表现层可以直接用它渲染行动条。
func (b *Battle) Participants() []Participant {
	b.mu.RLock()
	defer b.mu.RUnlock()
	participants := make([]Participant, 0, len(b.order))
	for _, participant := range b.order {
		participants = append(participants, *participant)
	}
	return participants
}

// Start 开始战斗并推进到第一个行动者。
func (b *Battle) Start() error {
	b.mu.Lock()
	if b.phase != PhaseIdle {
		b.mu.Unlock()
		return errors.New("turn battle already started")
	}
	b.round = 1
	b.current = 0
	b.mu.Unlock()

	b.beginCurrentTurn()
	return nil
}

// Abort 中止战斗。
// 用于玩家退出、场景销毁或业务主动取消；中止后的战斗不再接受任何行动。
func (b *Battle) Abort(reason string) {
	b.mu.Lock()
	if b.ended {
		b.mu.Unlock()
		return
	}
	b.ended = true
	b.phase = PhaseEnded
	b.outcome = OutcomeAborted
	b.mu.Unlock()

	b.scene.Emit(BattleEndedEvent{Outcome: OutcomeAborted, Round: b.Round(), Reason: reason})
}

// SubmitRating 为当前行动者提交评级。
//
// effectID 是业务自定义凭证，由 RatingProvider 解析成评级。
// 评级必须在行动命令入队之前提交，这样 DamageCalculator 才能在结算时同步读取。
func (b *Battle) SubmitRating(effectID string) (Rating, error) {
	b.mu.RLock()
	if b.ended {
		b.mu.RUnlock()
		return "", ErrBattleEnded
	}
	actorID := b.currentActorIDLocked()
	b.mu.RUnlock()

	if actorID == "" {
		return "", ErrBattleEnded
	}
	rating, err := b.config.Ratings.ResolveRating(actorID, effectID)
	if err != nil {
		return "", err
	}
	if !isKnownRating(rating) {
		return "", fmt.Errorf("unknown rating %q", rating)
	}

	b.mu.Lock()
	if b.ended {
		b.mu.Unlock()
		return "", ErrBattleEnded
	}
	b.ratings[actorID] = rating
	b.mu.Unlock()
	return rating, nil
}

// isKnownRating 判断评级是否是框架识别的标准值。
func isKnownRating(rating Rating) bool {
	switch rating {
	case RatingPerfect, RatingGood, RatingFail, RatingPending:
		return true
	default:
		return false
	}
}

// SubmitAction 为当前行动者提交一次行动命令。
//
// 评级为 RatingPending 时命令不会入队，战斗保持等待，
// 业务层应提示玩家重试。这保证了"待定"不会被当作失败结算。
func (b *Battle) SubmitAction(command world.AttackCommand) error {
	b.mu.Lock()
	if b.ended {
		b.mu.Unlock()
		return ErrBattleEnded
	}
	actorID := b.currentActorIDLocked()
	if actorID == "" {
		b.mu.Unlock()
		return ErrBattleEnded
	}
	if b.order[b.current].Side == SideEnemy && !b.config.AutoAdvanceEnemy {
		b.mu.Unlock()
		return ErrNotAwaitingActor
	}
	rating, ok := b.ratings[actorID]
	if !ok {
		b.mu.Unlock()
		return ErrNoRatingSubmitted
	}
	if rating == RatingPending {
		b.mu.Unlock()
		return nil
	}
	b.sequence++
	sequence := b.sequence
	b.mu.Unlock()

	return b.scene.EnqueueSequencedAttack(actorID, sequence, command)
}

// SubmitEnemyAction 在手动模式下为敌方提交行动命令。
func (b *Battle) SubmitEnemyAction(command world.AttackCommand) error {
	return b.submitEnemyAction(command, 0)
}

// submitEnemyAction 提交敌方行动命令。
//
// token 非零时要求当前回合令牌仍然匹配，用于自动模式下防止
// "决策期间回合已经前进"的过期行动被错误入队。
func (b *Battle) submitEnemyAction(command world.AttackCommand, token uint64) error {
	b.mu.Lock()
	if b.ended {
		b.mu.Unlock()
		return ErrBattleEnded
	}
	if token != 0 && b.turnToken != token {
		b.mu.Unlock()
		return ErrNotAwaitingActor
	}
	if b.current >= len(b.order) || b.order[b.current].Side != SideEnemy {
		b.mu.Unlock()
		return ErrNotAwaitingActor
	}
	actorID := b.order[b.current].ActorID
	b.sequence++
	sequence := b.sequence
	b.mu.Unlock()

	return b.scene.EnqueueSequencedAttack(actorID, sequence, command)
}

// OnCommandConsumed 实现 world.CommandObserver。
//
// 它在行动命令被场景消费后推进回合：先检查胜负，再切到下一个行动者。
// 未生效的命令（目标不存在、冷却中）不会推进回合，玩家可以重新提交。
func (b *Battle) OnCommandConsumed(actorID string, kind world.CommandKind, _ uint64, applied bool) {
	if kind != world.CommandKindAttack {
		return
	}
	b.mu.RLock()
	if b.ended || b.phase == PhaseIdle {
		b.mu.RUnlock()
		return
	}
	current := b.currentActorIDLocked()
	b.mu.RUnlock()

	if current != actorID || !applied {
		return
	}
	b.advance()
}

// Tick 实现 world.Driver。
//
// 它只做两件事：检查是否有行动者已经阵亡需要结束战斗，
// 以及在自动模式下推进敌方回合。玩家回合不会在 Tick 中被推进，
// 必须等玩家显式提交行动。
func (b *Battle) Tick(scene *world.Scene) {
	if scene == nil {
		return
	}
	b.mu.RLock()
	ended := b.ended
	phase := b.phase
	actorID := b.currentActorIDLocked()
	side := Side("")
	if !b.ended && b.phase != PhaseIdle && b.current < len(b.order) {
		side = b.order[b.current].Side
	}
	pendingTick := b.pendingTick
	auto := b.config.AutoAdvanceEnemy
	token := b.turnToken
	b.mu.RUnlock()

	if ended || phase == PhaseIdle {
		return
	}
	if b.checkOutcome() {
		return
	}
	if phase != PhaseEnemyTurn || !auto || side != SideEnemy {
		return
	}
	if pendingTick > 0 && scene.TickCount() < pendingTick {
		return
	}

	command := (*world.AttackCommand)(nil)
	if b.config.EnemyPlanner != nil {
		command = b.config.EnemyPlanner.PlanEnemyAction(b, actorID)
	}
	if command == nil {
		// 敌方放弃行动：只有仍然停在同一个回合令牌上才推进，
		// 避免本 Tick 期间玩家行动已被消费、回合已经前进时重复推进。
		b.advanceIfCurrent(token)
		return
	}
	if err := b.submitEnemyAction(*command, token); err != nil {
		b.advanceIfCurrent(token)
	}
}

// advanceIfCurrent 仅在回合令牌仍然匹配时推进回合。
//
// 令牌在每次进入新回合时递增，用于防止 Tick 中基于过期快照重复推进：
// 敌方回合的决策和推进之间可能隔着一次玩家行动消费，
// 此时令牌已经变化，本 Tick 观察到的行动者不再是当前行动者。
func (b *Battle) advanceIfCurrent(token uint64) {
	b.mu.Lock()
	if b.ended || b.turnToken != token {
		b.mu.Unlock()
		return
	}
	b.mu.Unlock()
	b.advance()
}

// checkOutcome 检查是否有一方已经全部阵亡，并在必要时结束战斗。
func (b *Battle) checkOutcome() bool {
	playerAlive, enemyAlive := false, false
	for _, participant := range b.order {
		actor := b.scene.Actor(participant.ActorID)
		alive := actor != nil && actor.Alive()
		switch participant.Side {
		case SidePlayer:
			playerAlive = playerAlive || alive
		case SideEnemy:
			enemyAlive = enemyAlive || alive
		}
	}
	switch {
	case !enemyAlive:
		b.finish(OutcomeVictory)
		return true
	case !playerAlive:
		b.finish(OutcomeDefeat)
		return true
	default:
		return false
	}
}

// finish 以指定结果结束战斗。
func (b *Battle) finish(outcome Outcome) {
	b.mu.Lock()
	if b.ended {
		b.mu.Unlock()
		return
	}
	b.ended = true
	b.phase = PhaseEnded
	b.outcome = outcome
	round := b.round
	b.mu.Unlock()

	b.scene.Emit(BattleEndedEvent{Outcome: outcome, Round: round})
}

// advance 推进到下一个行动者，并处理回合递增与回合上限。
func (b *Battle) advance() {
	if b.checkOutcome() {
		return
	}

	b.mu.Lock()
	if b.ended {
		b.mu.Unlock()
		return
	}
	finishedActor := b.currentActorIDLocked()
	b.current++
	wrapped := false
	if b.current >= len(b.order) {
		b.current = 0
		b.round++
		wrapped = true
	}
	round := b.round
	b.mu.Unlock()

	if finishedActor != "" {
		b.scene.Emit(TurnEndedEvent{ActorID: finishedActor, Round: round})
	}

	if wrapped && b.config.MaxRounds > 0 && round > b.config.MaxRounds {
		b.finish(OutcomeDraw)
		return
	}
	b.beginCurrentTurn()
}

// beginCurrentTurn 进入当前行动者的回合。
func (b *Battle) beginCurrentTurn() {
	b.mu.Lock()
	if b.ended {
		b.mu.Unlock()
		return
	}
	participant := b.order[b.current]
	// 进入新回合时清掉上一个行动者遗留的评级，避免评级被跨回合复用。
	delete(b.ratings, participant.ActorID)
	b.pendingTick = 0
	// 令牌递增：任何基于旧令牌快照的推进请求都会在这里失效。
	b.turnToken++
	if participant.Side == SideEnemy {
		b.phase = PhaseEnemyTurn
		if delay := b.config.EnemyTurnDelay; delay > 0 {
			interval := b.scene.TickInterval()
			if interval > 0 {
				b.pendingTick = b.scene.TickCount() + int64(delay/interval) + 1
			}
		}
	} else {
		b.phase = PhaseAwaitingActor
	}
	round := b.round
	b.mu.Unlock()

	b.scene.Emit(TurnStartedEvent{ActorID: participant.ActorID, Side: participant.Side, Round: round})
}
