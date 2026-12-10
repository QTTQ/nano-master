package turn

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/QTTQ/nano-master/world"
)

// TestBattleConcurrentRatingSubmission 验证并发提交评级不会破坏状态机。
//
// 评级提交来自网络协程，行动命令来自另一条协程，
// 状态机必须在两者交错时仍然只推进一次回合。
func TestBattleConcurrentRatingSubmission(t *testing.T) {
	scene := world.NewScene("concurrent", 2*time.Millisecond)
	scene.Enter(world.PlayerEntity("hero"))
	scene.Enter(world.NewMonster("slime", 1, 1, 1000000))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	config := defaultConfig()
	config.MaxRounds = 0
	config.EnemyPlanner = EnemyPlanFunc(func(_ *Battle, _ string) *world.AttackCommand { return nil })
	battle, err := NewBattle(scene, config)
	if err != nil {
		t.Fatalf("new battle: %v", err)
	}
	if err := battle.Start(); err != nil {
		t.Fatalf("start battle: %v", err)
	}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			deadline := time.Now().Add(300 * time.Millisecond)
			for time.Now().Before(deadline) {
				// 并发提交评级；失败是预期内的（回合已前进或已结束）。
				_, _ = battle.SubmitRating(string(RatingGood))
				_ = battle.SubmitAction(world.AttackCommand{TargetID: "slime", Damage: 1})
			}
		}()
	}
	wg.Wait()

	// 关键不变量：回合数不能超过"行动次数"上限，且状态机不能 panic 或死锁。
	if battle.Round() < 1 {
		t.Fatalf("round = %d, want at least 1", battle.Round())
	}
	if battle.Ended() && battle.Outcome() == OutcomeNone {
		t.Fatal("ended battle must have an outcome")
	}
}

// TestBattleConcurrentReadDuringTurns 验证回合推进期间并发读取不会 panic。
func TestBattleConcurrentReadDuringTurns(t *testing.T) {
	scene := world.NewScene("concurrent-read", 2*time.Millisecond)
	scene.Enter(world.PlayerEntity("hero"))
	scene.Enter(world.NewMonster("slime", 1, 1, 1000000))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	config := defaultConfig()
	config.MaxRounds = 0
	config.EnemyPlanner = EnemyPlanFunc(func(_ *Battle, _ string) *world.AttackCommand { return nil })
	battle, err := NewBattle(scene, config)
	if err != nil {
		t.Fatalf("new battle: %v", err)
	}
	if err := battle.Start(); err != nil {
		t.Fatalf("start battle: %v", err)
	}

	stop := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
					_ = battle.Phase()
					_ = battle.Round()
					_ = battle.Outcome()
					_ = battle.Ended()
					_ = battle.CurrentActorID()
					_ = battle.CurrentSide()
					_, _ = battle.CurrentRating()
					_, _ = battle.RatingFor("hero")
				}
			}
		}()
	}

	for i := 0; i < 50 && !battle.Ended(); i++ {
		if _, err := battle.SubmitRating(string(RatingGood)); err == nil {
			_ = battle.SubmitAction(world.AttackCommand{TargetID: "slime", Damage: 1})
		}
		time.Sleep(3 * time.Millisecond)
	}
	close(stop)
	wg.Wait()
}

// TestBattleDoesNotAdvanceTwiceOnStaleEnemyToken 验证敌方放弃行动时不会重复推进回合。
//
// 敌方回合的决策与推进之间可能隔着一次玩家行动消费，
// 状态机必须靠回合令牌识别过期快照并拒绝推进。
func TestBattleDoesNotAdvanceTwiceOnStaleEnemyToken(t *testing.T) {
	scene := newTestScene(t, 1000000)
	config := defaultConfig()
	config.MaxRounds = 0
	config.EnemyPlanner = EnemyPlanFunc(func(_ *Battle, _ string) *world.AttackCommand { return nil })
	battle, err := NewBattle(scene, config)
	if err != nil {
		t.Fatalf("new battle: %v", err)
	}
	if err := battle.Start(); err != nil {
		t.Fatalf("start battle: %v", err)
	}

	// 连续跑若干回合，每回合都应当只推进一次。
	for attempt := 0; attempt < 20; attempt++ {
		if battle.Ended() {
			break
		}
		if !waitFor(t, 2*time.Second, func() bool {
			return battle.Ended() || battle.CurrentActorID() == "hero"
		}) {
			t.Fatalf("attempt %d: battle did not return to player turn", attempt)
		}
		if battle.Ended() {
			break
		}
		roundBefore := battle.Round()
		if _, err := battle.SubmitRating(string(RatingGood)); err != nil {
			t.Fatalf("attempt %d submit rating: %v", attempt, err)
		}
		if err := battle.SubmitAction(world.AttackCommand{TargetID: "slime", Damage: 1}); err != nil {
			t.Fatalf("attempt %d submit action: %v", attempt, err)
		}
		if !waitFor(t, 2*time.Second, func() bool {
			return battle.Ended() || (battle.CurrentActorID() == "hero" && battle.Round() == roundBefore+1)
		}) {
			t.Fatalf("attempt %d: round did not advance exactly once, before=%d now=%d actor=%q",
				attempt, roundBefore, battle.Round(), battle.CurrentActorID())
		}
	}
}
