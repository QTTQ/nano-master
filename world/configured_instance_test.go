package world_test

import (
	"testing"
	"time"

	"github.com/QTTQ/nano-master/game"
	"github.com/QTTQ/nano-master/world"
)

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
