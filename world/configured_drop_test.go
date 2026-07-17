package world_test

import (
	"context"
	"testing"
	"time"

	"github.com/QTTQ/nano-master/game"
	"github.com/QTTQ/nano-master/world"
)

func TestConfiguredDropDriverEmitsDropWhenConfiguredMonsterDies(t *testing.T) {
	content := game.Content{
		Monsters:   []game.Monster{{ID: "slime", MaxHP: 1, DropTableID: "slime-drop"}},
		DropTables: []game.DropTable{{ID: "slime-drop", Entries: []game.DropEntry{{ItemID: "coin", Weight: 1}}}},
	}
	drops := make(chan game.DropEntry, 1)
	monsterIDs := make(chan string, 1)
	scene := world.NewScene("field", time.Millisecond)
	scene.Enter(world.PlayerEntity("hero"))
	monster, err := world.NewMonsterInstanceFromContent("field:wave-1:slime:1", content.Monsters[0])
	if err != nil {
		t.Fatal(err)
	}
	scene.Enter(monster)
	scene.AddDriver(world.NewConfiguredDropDriver(content, func(int) int { return 0 }, func(death world.ActorDiedEvent, drop game.DropEntry) {
		monsterIDs <- death.ActorID
		drops <- drop
	}))
	scene.EnqueueAttack("hero", world.AttackCommand{TargetID: monster.ID(), Damage: 1})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err = scene.Start(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case drop := <-drops:
		if drop.ItemID != "coin" {
			t.Fatalf("drop = %#v", drop)
		}
		if monsterID := <-monsterIDs; monsterID != monster.ID() {
			t.Fatalf("monster id = %q, want %q", monsterID, monster.ID())
		}
	case <-time.After(200 * time.Millisecond):
		t.Fatal("configured death did not emit drop")
	}
}

func TestConfiguredDropDriverDoesNotReplayDeathsBeforeRegistration(t *testing.T) {
	content := game.Content{
		Monsters:   []game.Monster{{ID: "slime", MaxHP: 1, DropTableID: "slime-drop"}},
		DropTables: []game.DropTable{{ID: "slime-drop", Entries: []game.DropEntry{{ItemID: "coin", Weight: 1}}}},
	}
	scene := world.NewScene("field", time.Millisecond)
	scene.Enter(world.PlayerEntity("hero"))
	scene.Enter(world.NewMonster("slime", 0, 0, 1))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := scene.EnqueueAttack("hero", world.AttackCommand{TargetID: "slime", Damage: 1}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for scene.Actor("slime").Alive() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	drops := make(chan game.DropEntry, 1)
	scene.AddDriver(world.NewConfiguredDropDriver(content, func(int) int { return 0 }, func(_ world.ActorDiedEvent, drop game.DropEntry) {
		drops <- drop
	}))
	select {
	case drop := <-drops:
		t.Fatalf("driver replayed a death from before registration: %#v", drop)
	case <-time.After(20 * time.Millisecond):
	}
}
