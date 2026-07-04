package instances_test

import (
	"testing"
	"time"

	"github.com/QTTQ/nano-masterai/economy"
	"github.com/QTTQ/nano-masterai/instances"
)

func TestServiceAdvancesWaveAndCompletesBoss(t *testing.T) {
	svc := instances.New()

	progress, err := svc.Start("instance-1", instances.Config{
		TotalWaves: 2,
		BossID:     "boss-1",
	})
	if err != nil {
		t.Fatalf("start encounter: %v", err)
	}
	if progress.CurrentWave != 1 || progress.Status != instances.StatusActive {
		t.Fatalf("expected encounter to start at wave 1 active, got %+v", progress)
	}

	progress, err = svc.AdvanceWave("instance-1")
	if err != nil {
		t.Fatalf("advance wave: %v", err)
	}
	if progress.CurrentWave != 2 {
		t.Fatalf("expected wave 2 after advance, got %+v", progress)
	}

	progress, err = svc.CompleteBoss("instance-1", "boss-1", economy.Reward{
		Currencies: []economy.Currency{{CurrencyID: "gold", Amount: 50}},
	})
	if err != nil {
		t.Fatalf("complete boss: %v", err)
	}
	if progress.Status != instances.StatusVictory || !progress.BossDefeated {
		t.Fatalf("expected victory after boss complete, got %+v", progress)
	}
	if len(progress.Reward.Currencies) != 1 || progress.Reward.Currencies[0].Amount != 50 {
		t.Fatalf("expected stored reward after boss completion, got %+v", progress.Reward)
	}
}

func TestServiceRejectsBossCompletionBeforeFinalWave(t *testing.T) {
	svc := instances.New()

	if _, err := svc.Start("instance-2", instances.Config{
		TotalWaves: 3,
		BossID:     "boss-2",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}

	if _, err := svc.CompleteBoss("instance-2", "boss-2", economy.Reward{}); err == nil {
		t.Fatalf("expected boss completion before final wave to fail")
	}
}

func TestServiceCloseMarksTerminalProgressClosed(t *testing.T) {
	svc := instances.New()

	if _, err := svc.Start("instance-3", instances.Config{
		TotalWaves: 1,
		BossID:     "boss-3",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}
	if _, err := svc.CompleteBoss("instance-3", "boss-3", economy.Reward{}); err != nil {
		t.Fatalf("complete boss: %v", err)
	}

	progress, err := svc.Close("instance-3")
	if err != nil {
		t.Fatalf("close encounter: %v", err)
	}
	if progress.Status != instances.StatusClosed {
		t.Fatalf("expected closed status after room close, got %+v", progress)
	}
}

func TestServiceCloseTransitionsThroughClosingState(t *testing.T) {
	svc := instances.New()

	if _, err := svc.Start("instance-3-1", instances.Config{
		TotalWaves:    1,
		BossID:        "boss-3-1",
		CombatContext: "boss_close_flow",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}
	if _, err := svc.CompleteBoss("instance-3-1", "boss-3-1", economy.Reward{}); err != nil {
		t.Fatalf("complete boss: %v", err)
	}

	progress, err := svc.BeginClose("instance-3-1", instances.CloseResult{
		Reason:        instances.CloseReasonCompleted,
		ReturnZoneID:  "zone-1",
		ReturnSceneID: "lobby-1",
		PlayerIDs:     []string{"player-a", "player-b"},
	})
	if err != nil {
		t.Fatalf("begin close: %v", err)
	}
	if progress.Status != instances.StatusClosing {
		t.Fatalf("expected closing status after begin close, got %+v", progress)
	}
	if progress.CloseResult == nil {
		t.Fatalf("expected close result to be stored")
	}
	if progress.CloseResult.Reason != instances.CloseReasonCompleted || progress.CloseResult.ReturnZoneID != "zone-1" || progress.CloseResult.ReturnSceneID != "lobby-1" {
		t.Fatalf("expected stored close destination and reason, got %+v", progress.CloseResult)
	}
	if progress.CloseResult.CombatContext != "boss_close_flow" {
		t.Fatalf("expected close result to inherit combat context, got %+v", progress.CloseResult)
	}
	if len(progress.CloseResult.PlayerIDs) != 2 {
		t.Fatalf("expected close result player ids, got %+v", progress.CloseResult)
	}

	progress, err = svc.FinishClose("instance-3-1")
	if err != nil {
		t.Fatalf("finish close: %v", err)
	}
	if progress.Status != instances.StatusClosed {
		t.Fatalf("expected closed status after finish close, got %+v", progress)
	}
	if progress.CloseResult == nil || progress.CloseResult.ClosedAt.IsZero() {
		t.Fatalf("expected close result and close time after finish close, got %+v", progress.CloseResult)
	}
}

func TestServiceCompleteBossStoresResultTags(t *testing.T) {
	svc := instances.New()

	if _, err := svc.Start("instance-4", instances.Config{
		TotalWaves: 1,
		BossID:     "boss-4",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}

	progress, err := svc.CompleteBossWithTags("instance-4", "boss-4", economy.Reward{}, []string{"executed", "critical"})
	if err != nil {
		t.Fatalf("complete boss with tags: %v", err)
	}
	if len(progress.BossResultTags) != 2 || progress.BossResultTags[0] != "executed" || progress.BossResultTags[1] != "critical" {
		t.Fatalf("expected stored boss result tags, got %+v", progress.BossResultTags)
	}
}

func TestServiceCompleteBossStoresStructuredResult(t *testing.T) {
	svc := instances.New()

	if _, err := svc.Start("instance-5", instances.Config{
		TotalWaves: 1,
		BossID:     "boss-5",
	}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}

	progress, err := svc.CompleteBossWithResult("instance-5", instances.BossResult{
		BossID:      "boss-5",
		FinisherID:  "hero-1",
		SkillID:     "meteor",
		Tags:        []string{"executed", "critical"},
		CompletedAt: time.Now(),
	}, economy.Reward{})
	if err != nil {
		t.Fatalf("complete boss with result: %v", err)
	}
	if progress.BossResult == nil {
		t.Fatalf("expected boss result to be stored")
	}
	if progress.BossResult.FinisherID != "hero-1" || progress.BossResult.SkillID != "meteor" {
		t.Fatalf("expected finisher hero-1 with meteor, got %+v", progress.BossResult)
	}
	if len(progress.BossResult.Tags) != 2 {
		t.Fatalf("expected result tags copied, got %+v", progress.BossResult)
	}
	if progress.BossResult.CompletedAt.IsZero() {
		t.Fatalf("expected completed time to be stored")
	}
}
