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
	scene := world.NewScene("field", time.Millisecond)
	scene.Enter(world.PlayerEntity("hero"))
	scene.Enter(world.NewMonster("slime", 0, 0, 1))
	scene.AddDriver(world.NewConfiguredDropDriver(content, func(int) int { return 0 }, func(_ string, drop game.DropEntry) { drops <- drop }))
	scene.EnqueueAttack("hero", world.AttackCommand{TargetID: "slime", Damage: 1})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case drop := <-drops:
		if drop.ItemID != "coin" {
			t.Fatalf("drop = %#v", drop)
		}
	case <-time.After(200 * time.Millisecond):
		t.Fatal("configured death did not emit drop")
	}
}
