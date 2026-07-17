package world_test

import (
	"context"
	"testing"
	"time"

	"github.com/QTTQ/nano-master/game"
	"github.com/QTTQ/nano-master/world"
)

func TestSceneTransferActorPreservesCombatStateAndUsesTargetSpawn(t *testing.T) {
	source, err := world.NewSceneFromMapContent(game.Map{ID: "field", Width: 8, Height: 8, Spawn: game.Point{X: 1, Y: 1}}, 10*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	target, err := world.NewSceneFromMapContent(game.Map{ID: "cave", Width: 8, Height: 8, Spawn: game.Point{X: 5, Y: 5}}, 10*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	hero := source.Enter(world.PlayerEntity("hero"))
	source.RepositionPlayerToSpawn("hero")
	hero.SetHealth(40)
	source.Enter(world.NewMonster("source-slime", 2, 1, 10))
	skill := game.Skill{ID: "slash", Damage: 1, Range: 1, CooldownMilliseconds: 200, ResourceCost: 2, Target: game.SkillTargetEnemy}
	if err := source.ConfigureActorSkills("hero", []game.Skill{skill}, 10); err != nil {
		t.Fatal(err)
	}
	target.Enter(world.NewMonster("target-slime", 6, 5, 10))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := source.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := target.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := source.EnqueueSequencedSkill("hero", 1, "source-slime", skill); err != nil {
		t.Fatal(err)
	}
	waitForAcknowledgedSequence(t, source, "hero", 1)

	transferred, err := source.TransferActorTo(target, "hero")
	if err != nil {
		t.Fatal(err)
	}
	if x, y := transferred.Position(); x != 5 || y != 5 {
		t.Fatalf("target position = (%d,%d), want target spawn (5,5)", x, y)
	}
	if transferred.Health() != 40 || !transferred.Alive() {
		t.Fatalf("transferred actor = health %d alive %v", transferred.Health(), transferred.Alive())
	}
	if resource := target.ActorResource("hero"); resource != 8 {
		t.Fatalf("resource = %d, want 8", resource)
	}
	if err := target.EnqueueSequencedSkill("hero", 2, "target-slime", skill); err != nil {
		t.Fatal(err)
	}
	waitForAcknowledgedSequence(t, target, "hero", 2)
	if resource := target.ActorResource("hero"); resource != 8 {
		t.Fatalf("cooldown was reset during transfer, resource = %d", resource)
	}
}

func TestSceneTransferActorPreservesDeathState(t *testing.T) {
	source := world.NewScene("field", time.Millisecond)
	target := world.NewScene("cave", time.Millisecond)
	hero := source.Enter(world.PlayerEntity("hero"))
	hero.SetHealth(0)

	transferred, err := source.TransferActorTo(target, "hero")
	if err != nil {
		t.Fatal(err)
	}
	if transferred.Alive() || transferred.Health() != 0 {
		t.Fatalf("death state was reset: health %d alive %v", transferred.Health(), transferred.Alive())
	}
}
