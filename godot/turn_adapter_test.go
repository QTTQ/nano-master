package godot

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/QTTQ/nano-master/world"
	"github.com/QTTQ/nano-master/world/turn"
)

// newTurnBattleFixture 创建一个可立即开始的回合战斗。
func newTurnBattleFixture(t *testing.T, maxRounds int) (*world.Scene, *turn.Battle) {
	t.Helper()
	scene := world.NewScene("turn-adapter", 10*time.Millisecond)
	scene.Enter(world.PlayerEntity("hero"))
	scene.Enter(world.NewMonster("slime", 1, 1, 600))

	battle, err := turn.NewBattle(scene, turn.Config{
		Participants: []turn.Participant{
			{ActorID: "hero", Side: turn.SidePlayer, Order: 0},
			{ActorID: "slime", Side: turn.SideEnemy, Order: 1},
		},
		MaxRounds:        maxRounds,
		AutoAdvanceEnemy: false,
		EnemyPlanner:     turn.EnemyPlanFunc(func(_ *turn.Battle, _ string) *world.AttackCommand { return nil }),
	})
	if err != nil {
		t.Fatalf("new battle: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}
	if err := battle.Start(); err != nil {
		t.Fatalf("start battle: %v", err)
	}
	return scene, battle
}

// TestApplyTurnRatingRejectsForeignPlayer 验证不能替别的玩家提交评级。
func TestApplyTurnRatingRejectsForeignPlayer(t *testing.T) {
	_, battle := newTurnBattleFixture(t, 8)

	err := ApplyTurnRating(battle, TurnRatingCommand{PlayerID: "intruder", EffectID: "perfect"})
	if !errors.Is(err, ErrTurnPlayerMismatch) {
		t.Fatalf("err = %v, want ErrTurnPlayerMismatch", err)
	}
}

// TestApplyTurnRatingAcceptsCurrentActor 验证当前行动者可以提交评级。
func TestApplyTurnRatingAcceptsCurrentActor(t *testing.T) {
	_, battle := newTurnBattleFixture(t, 8)

	if err := ApplyTurnRating(battle, TurnRatingCommand{PlayerID: "hero", EffectID: string(turn.RatingGood)}); err != nil {
		t.Fatalf("apply rating: %v", err)
	}
	rating, ok := battle.RatingFor("hero")
	if !ok || rating != turn.RatingGood {
		t.Fatalf("rating = %q ok=%v, want good", rating, ok)
	}
}

// TestApplyTurnActionRequiresRatingFirst 验证评级必须先于行动提交。
//
// 这是协议层的硬约束：伤害结算在场景 Tick 中同步读取评级，
// 没有评级就入队会让结算读到空评级。
func TestApplyTurnActionRequiresRatingFirst(t *testing.T) {
	_, battle := newTurnBattleFixture(t, 8)

	err := ApplyTurnAction(battle, TurnActionCommand{PlayerID: "hero", TargetID: "slime", Kind: TurnActionKindBasic})
	if !errors.Is(err, turn.ErrNoRatingSubmitted) {
		t.Fatalf("err = %v, want ErrNoRatingSubmitted", err)
	}
}

// TestApplyTurnActionPendingKeepsTurn 验证待定评级不会消耗回合。
//
// "没听清，请再念一遍"必须不耗回合、不计失败，
// 玩家可以重新提交评级和行动。
func TestApplyTurnActionPendingKeepsTurn(t *testing.T) {
	_, battle := newTurnBattleFixture(t, 8)

	if err := ApplyTurnRating(battle, TurnRatingCommand{PlayerID: "hero", EffectID: string(turn.RatingPending)}); err != nil {
		t.Fatalf("apply rating: %v", err)
	}
	if err := ApplyTurnAction(battle, TurnActionCommand{PlayerID: "hero", TargetID: "slime", Kind: TurnActionKindBasic}); err != nil {
		t.Fatalf("apply action: %v", err)
	}
	if battle.Round() != 1 {
		t.Fatalf("round = %d, want 1 (pending must not consume a turn)", battle.Round())
	}
	if battle.CurrentActorID() != "hero" {
		t.Fatalf("current actor = %q, want hero", battle.CurrentActorID())
	}
	if battle.Ended() {
		t.Fatal("battle must not end on pending rating")
	}
}

// TestApplyTurnActionAdvancesTurn 验证有效行动会推进回合。
func TestApplyTurnActionAdvancesTurn(t *testing.T) {
	_, battle := newTurnBattleFixture(t, 8)

	if err := ApplyTurnRating(battle, TurnRatingCommand{PlayerID: "hero", EffectID: string(turn.RatingGood)}); err != nil {
		t.Fatalf("apply rating: %v", err)
	}
	if err := ApplyTurnAction(battle, TurnActionCommand{PlayerID: "hero", TargetID: "slime", Kind: TurnActionKindBasic}); err != nil {
		t.Fatalf("apply action: %v", err)
	}
	if !waitForTurn(t, battle, func() bool { return battle.CurrentActorID() == "slime" }) {
		t.Fatalf("turn did not advance, actor=%q", battle.CurrentActorID())
	}
}

// TestApplyTurnActionRejectsUnknownTarget 验证目标不存在时行动被拒绝且不耗回合。
func TestApplyTurnActionRejectsUnknownTarget(t *testing.T) {
	scene, battle := newTurnBattleFixture(t, 8)
	_ = scene

	if err := ApplyTurnRating(battle, TurnRatingCommand{PlayerID: "hero", EffectID: string(turn.RatingGood)}); err != nil {
		t.Fatalf("apply rating: %v", err)
	}
	err := ApplyTurnAction(battle, TurnActionCommand{PlayerID: "hero", TargetID: "ghost", Kind: TurnActionKindBasic})
	if !errors.Is(err, ErrTurnTargetNotInBattle) {
		t.Fatalf("err = %v, want ErrTurnTargetNotInBattle", err)
	}
	if battle.CurrentActorID() != "hero" {
		t.Fatalf("current actor = %q, want hero (rejected action must not advance)", battle.CurrentActorID())
	}
}

// TestApplyTurnActionRejectsForeignPlayer 验证不能替别的玩家提交行动。
func TestApplyTurnActionRejectsForeignPlayer(t *testing.T) {
	_, battle := newTurnBattleFixture(t, 8)

	if err := ApplyTurnRating(battle, TurnRatingCommand{PlayerID: "hero", EffectID: string(turn.RatingGood)}); err != nil {
		t.Fatalf("apply rating: %v", err)
	}
	err := ApplyTurnAction(battle, TurnActionCommand{PlayerID: "intruder", TargetID: "slime", Kind: TurnActionKindBasic})
	if !errors.Is(err, ErrTurnPlayerMismatch) {
		t.Fatalf("err = %v, want ErrTurnPlayerMismatch", err)
	}
}

// TestBuildTurnStateReflectsBattle 验证状态推送反映权威战斗状态。
func TestBuildTurnStateReflectsBattle(t *testing.T) {
	scene, battle := newTurnBattleFixture(t, 5)

	state, err := BuildTurnState(scene, battle, 0)
	if err != nil {
		t.Fatalf("build state: %v", err)
	}
	if state.Phase != string(turn.PhaseAwaitingActor) {
		t.Fatalf("phase = %q, want awaiting_actor", state.Phase)
	}
	if state.Round != 1 {
		t.Fatalf("round = %d, want 1", state.Round)
	}
	if state.MaxRounds != 5 {
		t.Fatalf("max rounds = %d, want 5", state.MaxRounds)
	}
	if state.CurrentActorID != "hero" || state.CurrentSide != string(turn.SidePlayer) {
		t.Fatalf("current actor = %q side = %q", state.CurrentActorID, state.CurrentSide)
	}
	if state.Ended {
		t.Fatal("battle should not be ended")
	}
	if state.Outcome != "" {
		t.Fatalf("outcome = %q, want empty while running", state.Outcome)
	}
	if len(state.Participants) != 2 {
		t.Fatalf("participants = %d, want 2", len(state.Participants))
	}
	for _, participant := range state.Participants {
		if participant.ActorID == "slime" && participant.MaxHP != 600 {
			t.Fatalf("slime max hp = %d, want 600", participant.MaxHP)
		}
	}
}

// TestBuildTurnStateCarriesSubmittedRating 验证状态里带上本次已提交的评级。
//
// 客户端靠它决定是提示"再念一遍"还是播放技能表现。
func TestBuildTurnStateCarriesSubmittedRating(t *testing.T) {
	scene, battle := newTurnBattleFixture(t, 8)

	if err := ApplyTurnRating(battle, TurnRatingCommand{PlayerID: "hero", EffectID: string(turn.RatingPending)}); err != nil {
		t.Fatalf("apply rating: %v", err)
	}
	state, err := BuildTurnState(scene, battle, 0)
	if err != nil {
		t.Fatalf("build state: %v", err)
	}
	if state.LastRating != string(turn.RatingPending) {
		t.Fatalf("last rating = %q, want pending", state.LastRating)
	}
}

// TestBuildTurnStateReportsOutcome 验证战斗结束后状态带上结果。
func TestBuildTurnStateReportsOutcome(t *testing.T) {
	scene, battle := newTurnBattleFixture(t, 8)

	battle.Abort("client disconnected")
	state, err := BuildTurnState(scene, battle, 0)
	if err != nil {
		t.Fatalf("build state: %v", err)
	}
	if !state.Ended {
		t.Fatal("state should report ended")
	}
	if state.Outcome != string(turn.OutcomeAborted) {
		t.Fatalf("outcome = %q, want aborted", state.Outcome)
	}
	if state.CurrentActorID != "" {
		t.Fatalf("current actor = %q, want empty after end", state.CurrentActorID)
	}
}

// TestBuildTurnStateRejectsNilInputs 验证空输入被明确拒绝。
func TestBuildTurnStateRejectsNilInputs(t *testing.T) {
	if _, err := BuildTurnState(nil, nil, 0); err == nil {
		t.Fatal("expected error for nil scene and battle")
	}
	scene, _ := newTurnBattleFixture(t, 8)
	if _, err := BuildTurnState(scene, nil, 0); err == nil {
		t.Fatal("expected error for nil battle")
	}
}

// waitForTurn 等待回合状态满足条件。
func waitForTurn(t *testing.T, battle *turn.Battle, condition func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return true
		}
		time.Sleep(2 * time.Millisecond)
	}
	return false
}
