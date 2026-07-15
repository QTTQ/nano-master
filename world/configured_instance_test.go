package world_test

import (
	"testing"
	"time"

	"github.com/QTTQ/nano-master/game"
	"github.com/QTTQ/nano-master/world"
)

func TestNewInstanceSceneFromContentCreatesFirstWave(t *testing.T) {
	content := game.Content{
		Maps:      []game.Map{{ID: "cave"}},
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
