package godot

import (
	"errors"
	"testing"
	"time"

	"github.com/QTTQ/nano-master/game"
	"github.com/QTTQ/nano-master/world"
)

func TestApplyInputRejectsDuplicateSequence(t *testing.T) {
	scene := world.NewScene("field", time.Millisecond)
	scene.Enter(world.PlayerEntity("hero"))
	command := InputCommand{PlayerID: "hero", Sequence: 1, MoveX: 1}
	if err := ApplyInput(scene, command); err != nil {
		t.Fatal(err)
	}
	if err := ApplyInput(scene, command); !errors.Is(err, world.ErrCommandSequenceNotIncreasing) {
		t.Fatalf("duplicate input error = %v", err)
	}
}

func TestApplyInputQueuesAuthoritativeWorldMove(t *testing.T) {
	scene := world.NewScene("field", time.Millisecond)
	scene.Enter(world.PlayerEntity("hero"))
	if err := ApplyInput(scene, InputCommand{PlayerID: "hero", Sequence: 1, MoveX: 1}); err != nil {
		t.Fatalf("apply input: %v", err)
	}
	if scene.PendingCommandCount() != 1 {
		t.Fatal("expected one queued world command")
	}
}

func TestApplySkillQueuesConfiguredAuthoritativeAttack(t *testing.T) {
	scene := world.NewScene("field", time.Millisecond)
	scene.Enter(world.PlayerEntity("hero"))
	scene.Enter(world.NewMonster("slime", 1, 0, 5))
	content := game.Content{Skills: []game.Skill{{ID: "slash", Damage: 3}}}
	if err := ApplySkill(scene, content, SkillCommand{PlayerID: "hero", Sequence: 1, TargetID: "slime", SkillID: "slash"}); err != nil {
		t.Fatal(err)
	}
	if scene.PendingCommandCount() != 1 {
		t.Fatal("expected queued attack")
	}
}

func TestBuildStateSnapshotUsesAuthoritativeWorldActor(t *testing.T) {
	scene := world.NewScene("field", time.Millisecond)
	scene.Enter(world.PlayerEntity("hero"))
	scene.Enter(world.NewMonster("slime", 2, 0, 5))
	if err := ApplyInput(scene, InputCommand{PlayerID: "hero", Sequence: 7, MoveX: 1}); err != nil {
		t.Fatalf("apply input: %v", err)
	}

	snapshot, err := BuildStateSnapshot(scene, "hero", 7)
	if err != nil {
		t.Fatalf("build snapshot: %v", err)
	}
	if snapshot.AcknowledgedSequence != 7 {
		t.Fatalf("ack = %d, want 7", snapshot.AcknowledgedSequence)
	}
	if snapshot.Player != (Position{}) {
		t.Fatalf("snapshot used unprocessed input: %#v", snapshot.Player)
	}
	if len(snapshot.Actors) != 2 {
		t.Fatalf("actors = %#v", snapshot.Actors)
	}
}

func TestBuildStateSnapshotFiltersActorsBySceneAOI(t *testing.T) {
	scene := world.NewScene("field", time.Millisecond)
	scene.SetAOIRadius(3)
	scene.Enter(world.PlayerEntity("hero"))
	scene.Enter(world.NewMonster("near", 2, 0, 5))
	scene.Enter(world.NewMonster("far", 10, 0, 5))
	snapshot, err := BuildStateSnapshot(scene, "hero", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Actors) != 2 {
		t.Fatalf("actors = %#v", snapshot.Actors)
	}
}

func TestBuildStateSnapshotIncludesAuthoritativeResource(t *testing.T) {
	scene := world.NewScene("field", time.Millisecond)
	scene.Enter(world.PlayerEntity("hero"))
	skill := game.Skill{ID: "slash", Damage: 1, ResourceCost: 2}
	if err := scene.ConfigureActorSkills("hero", []game.Skill{skill}, 7); err != nil {
		t.Fatal(err)
	}
	snapshot, err := BuildStateSnapshot(scene, "hero", 0)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Resource != 7 {
		t.Fatalf("resource = %d, want 7", snapshot.Resource)
	}
}
