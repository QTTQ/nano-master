package world_test

import (
	"testing"
	"time"

	"github.com/QTTQ/nano-master/game"
	"github.com/QTTQ/nano-master/world"
	"github.com/QTTQ/nano-master/world/navigation"
)

func TestNewSceneFromMapContentBuildsNavigationAndSpawn(t *testing.T) {
	definition := game.Map{ID: "field", Width: 8, Height: 6, Blocked: []game.Point{{X: 2, Y: 2}}, Spawn: game.Point{X: 1, Y: 1}}
	scene, err := world.NewSceneFromMapContent(definition, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if scene.NavigationGrid().Width != 8 || !scene.NavigationGrid().Blocked(navigation.Coord{X: 2, Y: 2}) {
		t.Fatal("navigation content was not applied")
	}
}

func TestConfigurePlayerSkillsFromContentAppliesLoadout(t *testing.T) {
	scene := world.NewScene("field", time.Millisecond)
	scene.Enter(world.PlayerEntity("hero"))
	content := game.Content{
		Skills: []game.Skill{{ID: "slash", Damage: 2, ResourceCost: 3}},
		Player: game.PlayerDefaults{MaxResource: 9, Skills: []string{"slash"}},
	}
	if err := world.ConfigurePlayerSkillsFromContent(scene, "hero", content); err != nil {
		t.Fatal(err)
	}
	if scene.ActorResource("hero") != 9 {
		t.Fatalf("resource = %d", scene.ActorResource("hero"))
	}
}
