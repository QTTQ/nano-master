package world_test

import (
	"context"
	"testing"
	"time"

	"github.com/QTTQ/nano-master/game"
	"github.com/QTTQ/nano-master/world"
)

func TestConfiguredAIDriverQueuesConfiguredSkillAgainstNearestPlayer(t *testing.T) {
	scene := world.NewScene("field", time.Millisecond)
	scene.Enter(world.NewMonster("slime", 0, 0, 10))
	scene.Enter(world.PlayerEntity("hero"))
	scene.AddDriver(world.NewConfiguredAIDriver("slime", game.AI{ID: "slime-ai", AggroRange: 2, AttackSkillID: "bite"}, game.Skill{ID: "bite", Damage: 2}))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(200 * time.Millisecond)
	for time.Now().Before(deadline) {
		if scene.Actor("hero").Health() < scene.Actor("hero").MaxHealth() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("configured AI did not attack nearest player")
}

func TestNewConfiguredAIDriverFromContentResolvesMonsterAIAndSkill(t *testing.T) {
	content := game.Content{
		Monsters: []game.Monster{{ID: "slime", MaxHP: 1, AIID: "slime-ai"}},
		AIs:      []game.AI{{ID: "slime-ai", AggroRange: 2, AttackSkillID: "bite"}},
		Skills:   []game.Skill{{ID: "bite", Damage: 1}},
	}
	if _, err := world.NewConfiguredAIDriverFromContent("slime", content); err != nil {
		t.Fatal(err)
	}
}
