package turn

import (
	"context"
	"testing"
	"time"

	"github.com/QTTQ/nano-master/world"
)

// newTestScene 创建一个带一名玩家和一只怪物的测试场景。
func newTestScene(t *testing.T, monsterHP int) *world.Scene {
	t.Helper()
	scene := world.NewScene("turn-test", 5*time.Millisecond)
	scene.Enter(world.PlayerEntity("hero"))
	scene.Enter(world.NewMonster("slime", 1, 1, monsterHP))
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}
	return scene
}

// defaultConfig 返回一份玩家先手、自动推进敌方的标准配置。
func defaultConfig() Config {
	return Config{
		Participants: []Participant{
			{ActorID: "hero", Side: SidePlayer, Order: 0},
			{ActorID: "slime", Side: SideEnemy, Order: 1},
		},
		MaxRounds:        8,
		AutoAdvanceEnemy: true,
		EnemyPlanner: EnemyPlanFunc(func(_ *Battle, actorID string) *world.AttackCommand {
			return &world.AttackCommand{TargetID: "hero", Damage: 2}
		}),
	}
}

// waitFor 轮询等待条件成立。
func waitFor(t *testing.T, timeout time.Duration, condition func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return true
		}
		time.Sleep(2 * time.Millisecond)
	}
	return false
}

// TestNewBattleValidatesConfig 验证非法配置会被拒绝。
func TestNewBattleValidatesConfig(t *testing.T) {
	scene := world.NewScene("validate", 5*time.Millisecond)
	if _, err := NewBattle(nil, defaultConfig()); err == nil {
		t.Fatal("nil scene should be rejected")
	}
	if _, err := NewBattle(scene, Config{}); err == nil {
		t.Fatal("empty participants should be rejected")
	}
	onlyPlayer := Config{Participants: []Participant{{ActorID: "hero", Side: SidePlayer}}}
	if _, err := NewBattle(scene, onlyPlayer); err == nil {
		t.Fatal("battle without enemy should be rejected")
	}
	badSide := Config{Participants: []Participant{
		{ActorID: "hero", Side: Side("nobody")},
		{ActorID: "slime", Side: SideEnemy},
	}}
	if _, err := NewBattle(scene, badSide); err == nil {
		t.Fatal("invalid side should be rejected")
	}
}

// TestBattleAdvancesTurnAfterPlayerAction 验证玩家行动后回合会推进到敌方并自动回环。
func TestBattleAdvancesTurnAfterPlayerAction(t *testing.T) {
	scene := newTestScene(t, 100)
	battle, err := NewBattle(scene, defaultConfig())
	if err != nil {
		t.Fatalf("new battle: %v", err)
	}
	if err := battle.Start(); err != nil {
		t.Fatalf("start battle: %v", err)
	}
	if battle.CurrentActorID() != "hero" {
		t.Fatalf("current actor = %q, want hero", battle.CurrentActorID())
	}
	if battle.CurrentSide() != SidePlayer {
		t.Fatalf("current side = %q, want player", battle.CurrentSide())
	}

	if _, err := battle.SubmitRating(string(RatingGood)); err != nil {
		t.Fatalf("submit rating: %v", err)
	}
	if err := battle.SubmitAction(world.AttackCommand{TargetID: "slime", Damage: 10}); err != nil {
		t.Fatalf("submit action: %v", err)
	}

	// 敌方回合自动推进后应回到玩家，且回合数递增。
	if !waitFor(t, 2*time.Second, func() bool {
		return battle.CurrentActorID() == "hero" && battle.Round() == 2
	}) {
		t.Fatalf("battle did not return to player turn, actor=%q round=%d", battle.CurrentActorID(), battle.Round())
	}
	if slime := scene.Actor("slime"); slime.Health() != 90 {
		t.Fatalf("slime health = %d, want 90", slime.Health())
	}
	if hero := scene.Actor("hero"); hero.Health() != 98 {
		t.Fatalf("hero health = %d, want 98", hero.Health())
	}
}

// TestBattleEndsOnEnemyDefeat 验证敌方全灭时战斗以胜利结束。
func TestBattleEndsOnEnemyDefeat(t *testing.T) {
	scene := newTestScene(t, 10)
	battle, err := NewBattle(scene, defaultConfig())
	if err != nil {
		t.Fatalf("new battle: %v", err)
	}
	if err := battle.Start(); err != nil {
		t.Fatalf("start battle: %v", err)
	}

	if _, err := battle.SubmitRating(string(RatingPerfect)); err != nil {
		t.Fatalf("submit rating: %v", err)
	}
	if err := battle.SubmitAction(world.AttackCommand{TargetID: "slime", Damage: 10}); err != nil {
		t.Fatalf("submit action: %v", err)
	}

	if !waitFor(t, 2*time.Second, func() bool { return battle.Ended() }) {
		t.Fatal("battle should have ended after enemy defeat")
	}
	if battle.Outcome() != OutcomeVictory {
		t.Fatalf("outcome = %q, want victory", battle.Outcome())
	}
	if err := battle.SubmitAction(world.AttackCommand{TargetID: "slime", Damage: 1}); err != ErrBattleEnded {
		t.Fatalf("submit after end error = %v, want ErrBattleEnded", err)
	}
}

// TestBattleEndsOnPlayerDefeat 验证玩家全灭时战斗以失败结束。
func TestBattleEndsOnPlayerDefeat(t *testing.T) {
	scene := newTestScene(t, 1000)
	scene.Actor("hero").SetHealth(2)
	battle, err := NewBattle(scene, defaultConfig())
	if err != nil {
		t.Fatalf("new battle: %v", err)
	}
	if err := battle.Start(); err != nil {
		t.Fatalf("start battle: %v", err)
	}
	if _, err := battle.SubmitRating(string(RatingGood)); err != nil {
		t.Fatalf("submit rating: %v", err)
	}
	if err := battle.SubmitAction(world.AttackCommand{TargetID: "slime", Damage: 1}); err != nil {
		t.Fatalf("submit action: %v", err)
	}

	if !waitFor(t, 2*time.Second, func() bool { return battle.Ended() }) {
		t.Fatal("battle should have ended after player defeat")
	}
	if battle.Outcome() != OutcomeDefeat {
		t.Fatalf("outcome = %q, want defeat", battle.Outcome())
	}
}

// TestBattleEndsAsDrawOnMaxRounds 验证达到回合上限仍未分胜负时以平局结束。
func TestBattleEndsAsDrawOnMaxRounds(t *testing.T) {
	scene := newTestScene(t, 100000)
	config := defaultConfig()
	config.MaxRounds = 2
	// 敌方放弃行动，让双方都不死。
	config.EnemyPlanner = EnemyPlanFunc(func(_ *Battle, _ string) *world.AttackCommand { return nil })
	battle, err := NewBattle(scene, config)
	if err != nil {
		t.Fatalf("new battle: %v", err)
	}
	if err := battle.Start(); err != nil {
		t.Fatalf("start battle: %v", err)
	}

	// 逐回合提交，直到战斗结束。
	// 等待条件用"回合数已递增"而不是"当前行动者是玩家"：
	// 后者在敌方回合刚开始的瞬间仍可能读到旧值，导致提前提交而评级尚未就绪。
	for attempt := 0; attempt < 4 && !battle.Ended(); attempt++ {
		expectedRound := attempt + 1
		if !waitFor(t, 2*time.Second, func() bool {
			return battle.Ended() || (battle.CurrentActorID() == "hero" && battle.Round() == expectedRound)
		}) {
			t.Fatalf("battle did not reach player turn of round %d, actor=%q round=%d",
				expectedRound, battle.CurrentActorID(), battle.Round())
		}
		if battle.Ended() {
			break
		}
		if _, err := battle.SubmitRating(string(RatingGood)); err != nil {
			t.Fatalf("submit rating attempt %d: %v", attempt, err)
		}
		if err := battle.SubmitAction(world.AttackCommand{TargetID: "slime", Damage: 1}); err != nil {
			t.Fatalf("submit action attempt %d: %v", attempt, err)
		}
	}

	if !waitFor(t, 2*time.Second, func() bool { return battle.Ended() }) {
		t.Fatalf("battle should end as draw, round=%d", battle.Round())
	}
	if battle.Outcome() != OutcomeDraw {
		t.Fatalf("outcome = %q, want draw", battle.Outcome())
	}
}

// TestPendingRatingDoesNotConsumeTurn 验证待定评级不会消耗回合。
// 这是"评测置信度不足时提示重读"这一设计的框架层保证。
func TestPendingRatingDoesNotConsumeTurn(t *testing.T) {
	scene := newTestScene(t, 100)
	battle, err := NewBattle(scene, defaultConfig())
	if err != nil {
		t.Fatalf("new battle: %v", err)
	}
	if err := battle.Start(); err != nil {
		t.Fatalf("start battle: %v", err)
	}

	if _, err := battle.SubmitRating(string(RatingPending)); err != nil {
		t.Fatalf("submit rating: %v", err)
	}
	if err := battle.SubmitAction(world.AttackCommand{TargetID: "slime", Damage: 10}); err != nil {
		t.Fatalf("submit pending action should not error: %v", err)
	}

	// 给场景若干 Tick，确认回合没有被推进。
	time.Sleep(50 * time.Millisecond)
	if battle.CurrentActorID() != "hero" {
		t.Fatalf("current actor = %q, want hero (pending must not consume turn)", battle.CurrentActorID())
	}
	if slime := scene.Actor("slime"); slime.Health() != 100 {
		t.Fatalf("slime health = %d, want 100 (pending must not deal damage)", slime.Health())
	}

	// 重读后提交正式评级，回合应当正常推进。
	if _, err := battle.SubmitRating(string(RatingGood)); err != nil {
		t.Fatalf("submit rating after retry: %v", err)
	}
	if err := battle.SubmitAction(world.AttackCommand{TargetID: "slime", Damage: 10}); err != nil {
		t.Fatalf("submit action: %v", err)
	}
	if !waitFor(t, 2*time.Second, func() bool { return scene.Actor("slime").Health() == 90 }) {
		t.Fatalf("slime health = %d, want 90 after retry", scene.Actor("slime").Health())
	}
}

// TestSubmitActionRequiresRating 验证未提交评级时不能行动。
func TestSubmitActionRequiresRating(t *testing.T) {
	scene := newTestScene(t, 100)
	battle, err := NewBattle(scene, defaultConfig())
	if err != nil {
		t.Fatalf("new battle: %v", err)
	}
	if err := battle.Start(); err != nil {
		t.Fatalf("start battle: %v", err)
	}
	if err := battle.SubmitAction(world.AttackCommand{TargetID: "slime", Damage: 10}); err != ErrNoRatingSubmitted {
		t.Fatalf("error = %v, want ErrNoRatingSubmitted", err)
	}
}

// TestRejectedActionDoesNotAdvanceTurn 验证被场景拒绝的行动不会消耗回合。
func TestRejectedActionDoesNotAdvanceTurn(t *testing.T) {
	scene := newTestScene(t, 100)
	battle, err := NewBattle(scene, defaultConfig())
	if err != nil {
		t.Fatalf("new battle: %v", err)
	}
	if err := battle.Start(); err != nil {
		t.Fatalf("start battle: %v", err)
	}
	if _, err := battle.SubmitRating(string(RatingGood)); err != nil {
		t.Fatalf("submit rating: %v", err)
	}
	// 目标不存在，场景会拒绝这条攻击。
	if err := battle.SubmitAction(world.AttackCommand{TargetID: "ghost", Damage: 10}); err != nil {
		t.Fatalf("submit action: %v", err)
	}

	time.Sleep(50 * time.Millisecond)
	if battle.CurrentActorID() != "hero" {
		t.Fatalf("current actor = %q, want hero (rejected action must not consume turn)", battle.CurrentActorID())
	}
	if battle.Round() != 1 {
		t.Fatalf("round = %d, want 1", battle.Round())
	}
}

// TestRatingIsClearedBetweenTurns 验证进入新回合时旧评级不会残留。
func TestRatingIsClearedBetweenTurns(t *testing.T) {
	scene := newTestScene(t, 100)
	battle, err := NewBattle(scene, defaultConfig())
	if err != nil {
		t.Fatalf("new battle: %v", err)
	}
	if err := battle.Start(); err != nil {
		t.Fatalf("start battle: %v", err)
	}
	if _, err := battle.SubmitRating(string(RatingPerfect)); err != nil {
		t.Fatalf("submit rating: %v", err)
	}
	if err := battle.SubmitAction(world.AttackCommand{TargetID: "slime", Damage: 5}); err != nil {
		t.Fatalf("submit action: %v", err)
	}
	if !waitFor(t, 2*time.Second, func() bool {
		return battle.CurrentActorID() == "hero" && battle.Round() == 2
	}) {
		t.Fatal("turn did not advance")
	}

	if _, err := battle.CurrentRating(); err != ErrNoRatingSubmitted {
		t.Fatalf("rating error = %v, want ErrNoRatingSubmitted after new turn", err)
	}
	if _, ok := battle.RatingFor("hero"); ok {
		t.Fatal("hero rating should be cleared at new turn")
	}
}

// TestUnknownRatingIsRejected 验证非标准评级会被拒绝。
func TestUnknownRatingIsRejected(t *testing.T) {
	scene := newTestScene(t, 100)
	battle, err := NewBattle(scene, defaultConfig())
	if err != nil {
		t.Fatalf("new battle: %v", err)
	}
	if err := battle.Start(); err != nil {
		t.Fatalf("start battle: %v", err)
	}
	if _, err := battle.SubmitRating("super-duper"); err == nil {
		t.Fatal("unknown rating should be rejected")
	}
}

// TestAbortEndsBattle 验证中止会让战斗立即结束且不再接受行动。
func TestAbortEndsBattle(t *testing.T) {
	scene := newTestScene(t, 100)
	battle, err := NewBattle(scene, defaultConfig())
	if err != nil {
		t.Fatalf("new battle: %v", err)
	}
	if err := battle.Start(); err != nil {
		t.Fatalf("start battle: %v", err)
	}
	battle.Abort("player left")
	if !battle.Ended() {
		t.Fatal("battle should be ended after abort")
	}
	if battle.Outcome() != OutcomeAborted {
		t.Fatalf("outcome = %q, want aborted", battle.Outcome())
	}
	if _, err := battle.SubmitRating(string(RatingGood)); err != ErrBattleEnded {
		t.Fatalf("submit rating after abort error = %v, want ErrBattleEnded", err)
	}
}

// TestManualEnemyMode 验证手动模式下敌方回合不会自动推进。
func TestManualEnemyMode(t *testing.T) {
	scene := newTestScene(t, 100)
	config := defaultConfig()
	config.AutoAdvanceEnemy = false
	battle, err := NewBattle(scene, config)
	if err != nil {
		t.Fatalf("new battle: %v", err)
	}
	if err := battle.Start(); err != nil {
		t.Fatalf("start battle: %v", err)
	}
	if _, err := battle.SubmitRating(string(RatingGood)); err != nil {
		t.Fatalf("submit rating: %v", err)
	}
	if err := battle.SubmitAction(world.AttackCommand{TargetID: "slime", Damage: 5}); err != nil {
		t.Fatalf("submit action: %v", err)
	}
	if !waitFor(t, 2*time.Second, func() bool { return battle.CurrentActorID() == "slime" }) {
		t.Fatalf("current actor = %q, want slime", battle.CurrentActorID())
	}

	time.Sleep(50 * time.Millisecond)
	if battle.CurrentActorID() != "slime" {
		t.Fatal("manual mode should not auto advance enemy turn")
	}

	if err := battle.SubmitEnemyAction(world.AttackCommand{TargetID: "hero", Damage: 3}); err != nil {
		t.Fatalf("submit enemy action: %v", err)
	}
	if !waitFor(t, 2*time.Second, func() bool { return battle.CurrentActorID() == "hero" }) {
		t.Fatalf("current actor = %q, want hero after enemy action", battle.CurrentActorID())
	}
}

// TestCustomRatingProvider 验证业务可以替换评级来源。
// 高风险场景可以在自定义实现里附加服务端复核，而不需要修改框架。
func TestCustomRatingProvider(t *testing.T) {
	scene := newTestScene(t, 100)
	config := defaultConfig()
	config.Ratings = RatingFunc(func(actorID, effectID string) (Rating, error) {
		if effectID == "verified-token" {
			return RatingPerfect, nil
		}
		return RatingFail, nil
	})
	battle, err := NewBattle(scene, config)
	if err != nil {
		t.Fatalf("new battle: %v", err)
	}
	if err := battle.Start(); err != nil {
		t.Fatalf("start battle: %v", err)
	}

	rating, err := battle.SubmitRating("verified-token")
	if err != nil {
		t.Fatalf("submit rating: %v", err)
	}
	if rating != RatingPerfect {
		t.Fatalf("rating = %q, want perfect", rating)
	}
	rating, err = battle.SubmitRating("bad-token")
	if err != nil {
		t.Fatalf("submit rating: %v", err)
	}
	if rating != RatingFail {
		t.Fatalf("rating = %q, want fail", rating)
	}
}

// TestBattleEmitsTurnEvents 验证回合事件会进入场景事件流。
func TestBattleEmitsTurnEvents(t *testing.T) {
	scene := newTestScene(t, 100)
	battle, err := NewBattle(scene, defaultConfig())
	if err != nil {
		t.Fatalf("new battle: %v", err)
	}
	if err := battle.Start(); err != nil {
		t.Fatalf("start battle: %v", err)
	}

	started := false
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && !started {
		select {
		case event := <-scene.Events():
			if _, ok := event.Event.(TurnStartedEvent); ok {
				started = true
			}
		default:
			time.Sleep(2 * time.Millisecond)
		}
	}
	if !started {
		t.Fatal("expected TurnStartedEvent in scene event stream")
	}
}

// TestParticipantOrderIsRespected 验证行动顺序按 Order 排序而不是配置顺序。
func TestParticipantOrderIsRespected(t *testing.T) {
	scene := world.NewScene("order-test", 5*time.Millisecond)
	scene.Enter(world.PlayerEntity("hero"))
	scene.Enter(world.NewMonster("slime", 1, 1, 100))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	battle, err := NewBattle(scene, Config{
		Participants: []Participant{
			{ActorID: "slime", Side: SideEnemy, Order: 5},
			{ActorID: "hero", Side: SidePlayer, Order: 1},
		},
		AutoAdvanceEnemy: true,
	})
	if err != nil {
		t.Fatalf("new battle: %v", err)
	}
	if err := battle.Start(); err != nil {
		t.Fatalf("start battle: %v", err)
	}
	if battle.CurrentActorID() != "hero" {
		t.Fatalf("current actor = %q, want hero (lower order acts first)", battle.CurrentActorID())
	}
}
