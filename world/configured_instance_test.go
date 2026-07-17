package world_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/QTTQ/nano-master/game"
	"github.com/QTTQ/nano-master/world"
)

func TestInstanceManagerSharesRunAndEnforcesCapacity(t *testing.T) {
	content := game.Content{
		Maps:      []game.Map{{ID: "cave", Width: 8, Height: 8}},
		Monsters:  []game.Monster{{ID: "slime", MaxHP: 1}},
		Instances: []game.Instance{{ID: "cave-run", MapID: "cave", MaxPlayers: 2, Waves: []game.Wave{{MonsterIDs: []string{"slime"}}}}},
	}
	manager := world.NewInstanceManager(content, time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	first, created, err := manager.Join(ctx, "party-a", "cave-run", "player-1")
	if err != nil || !created {
		t.Fatalf("create party instance: created=%v err=%v", created, err)
	}
	second, created, err := manager.Join(ctx, "party-a", "cave-run", "player-2")
	if err != nil || created || second != first {
		t.Fatalf("join shared instance: same=%v created=%v err=%v", second == first, created, err)
	}
	if _, _, err := manager.Join(ctx, "party-a", "cave-run", "player-3"); !errors.Is(err, world.ErrInstanceFull) {
		t.Fatalf("capacity error = %v", err)
	}
	other, created, err := manager.Join(ctx, "party-b", "cave-run", "player-3")
	if err != nil || !created || other == first || other.Scene().ID() == first.Scene().ID() {
		t.Fatalf("other party instance was not isolated: created=%v err=%v", created, err)
	}
	if members := manager.Members("party-a"); len(members) != 2 {
		t.Fatalf("members = %v", members)
	}
	if _, created, err := manager.Join(ctx, "party-a", "cave-run", "player-1"); err != nil || created || len(manager.Members("party-a")) != 2 {
		t.Fatal("duplicate join was not idempotent")
	}
	if !manager.Leave("party-a", "player-1") || !manager.Leave("party-a", "player-2") {
		t.Fatal("members could not leave instance")
	}
	if manager.Run("party-a") != nil {
		t.Fatal("empty instance was not removed")
	}
}

func TestInstanceManagerOwnsImmutableContentCopy(t *testing.T) {
	content := game.Content{
		Maps:      []game.Map{{ID: "cave", Width: 8, Height: 8}},
		Monsters:  []game.Monster{{ID: "slime", MaxHP: 7}},
		Instances: []game.Instance{{ID: "cave-run", MapID: "cave", MaxPlayers: 2, Waves: []game.Wave{{MonsterIDs: []string{"slime"}}}}},
	}
	manager := world.NewInstanceManager(content, time.Millisecond)
	content.Monsters[0].MaxHP = 99
	content.Instances[0].Waves[0].MonsterIDs[0] = "missing"
	run, _, err := manager.Join(context.Background(), "party", "cave-run", "hero")
	if err != nil {
		t.Fatal(err)
	}
	actor := run.Scene().Actor("cave-run:wave-1:slime:1")
	if actor == nil || actor.MaxHealth() != 7 {
		t.Fatalf("instance content was mutated after manager creation: %#v", actor)
	}
}

func TestNewInstanceSceneFromContentCreatesFirstWave(t *testing.T) {
	content := game.Content{
		Maps:      []game.Map{{ID: "cave", Width: 8, Height: 8}},
		Monsters:  []game.Monster{{ID: "slime", MaxHP: 5}},
		Instances: []game.Instance{{ID: "cave-run", MapID: "cave", MaxPlayers: 4, Waves: []game.Wave{{MonsterIDs: []string{"slime", "slime"}}}}},
	}
	scene, err := world.NewInstanceSceneFromContent(content, "cave-run", time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if scene.ID() != "cave-run" || scene.ActorCount() != 2 {
		t.Fatal("instance first wave was not created")
	}
}

func TestInstanceRunAdvancesAfterCurrentWaveDies(t *testing.T) {
	content := game.Content{
		Maps:     []game.Map{{ID: "cave", Width: 8, Height: 8}},
		Monsters: []game.Monster{{ID: "slime", MaxHP: 1}, {ID: "boss", MaxHP: 10}},
		Instances: []game.Instance{{ID: "cave-run", MapID: "cave", MaxPlayers: 4, Waves: []game.Wave{
			{MonsterIDs: []string{"slime"}}, {MonsterIDs: []string{"boss"}},
		}}},
	}
	run, err := world.NewInstanceRunFromContent(content, "cave-run", time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	run.Scene().Actor("cave-run:wave-1:slime:1").SetHealth(0)
	if err := run.AdvanceWave(); err != nil {
		t.Fatal(err)
	}
	if run.Scene().Actor("cave-run:wave-2:boss:1") == nil {
		t.Fatal("second wave was not created")
	}
}

func TestInstanceRunCompletesAfterFinalWaveDies(t *testing.T) {
	content := game.Content{
		Maps:      []game.Map{{ID: "cave", Width: 8, Height: 8}},
		Monsters:  []game.Monster{{ID: "boss", MaxHP: 1}},
		Instances: []game.Instance{{ID: "boss-run", MapID: "cave", MaxPlayers: 4, Waves: []game.Wave{{MonsterIDs: []string{"boss"}}}}},
	}
	run, err := world.NewInstanceRunFromContent(content, "boss-run", time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	run.Scene().Actor("boss-run:wave-1:boss:1").SetHealth(0)
	if err := run.AdvanceWave(); err != nil {
		t.Fatal(err)
	}
	if !run.Completed() {
		t.Fatal("expected completed instance")
	}
}
