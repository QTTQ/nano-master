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
	skill := game.Skill{ID: "bite", Damage: 2, Range: 1, CooldownMilliseconds: 50, Target: game.SkillTargetEnemy}
	if err := scene.ConfigureActorSkills("slime", []game.Skill{skill}, 0); err != nil {
		t.Fatal(err)
	}
	scene.AddDriver(world.NewConfiguredAIDriver("slime", game.AI{ID: "slime-ai", AggroRange: 2, AttackSkillID: "bite"}, skill))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(200 * time.Millisecond)
	for time.Now().Before(deadline) {
		if scene.Actor("hero").Health() < scene.Actor("hero").MaxHealth() {
			break
		}
		time.Sleep(time.Millisecond)
	}
	firstHealth := scene.Actor("hero").Health()
	if firstHealth == scene.Actor("hero").MaxHealth() {
		t.Fatal("configured AI did not attack nearest player")
	}
	time.Sleep(20 * time.Millisecond)
	if current := scene.Actor("hero").Health(); current != firstHealth {
		t.Fatalf("AI ignored skill cooldown: first=%d current=%d", firstHealth, current)
	}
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
