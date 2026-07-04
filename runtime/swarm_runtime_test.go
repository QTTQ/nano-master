package runtime_test

import (
	"context"
	"testing"
	"time"

	"github.com/QTTQ/nano-masterai/connection"
	rt "github.com/QTTQ/nano-masterai/runtime"
	"github.com/QTTQ/nano-masterai/world"
	"github.com/QTTQ/nano-masterai/world/swarm"
)

func TestRuntimeDamageSceneSwarmUpdatesAuthoritativeSnapshot(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("swarm-runtime-scene", 10*time.Millisecond)
	zone := world.NewZone("swarm-runtime-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	group, err := swarm.NewGroup(swarm.Config{
		GroupID:      "runtime-swarm-damage",
		UnitCount:    3,
		UnitMaxHP:    10,
		AttackDamage: 5,
		TargetMode:   swarm.TargetModeNearestPlayer,
		SpawnPoints: []swarm.Point{
			{X: 1, Y: 1},
			{X: 2, Y: 2},
			{X: 3, Y: 3},
		},
	})
	if err != nil {
		t.Fatalf("new swarm group: %v", err)
	}
	if err := r.RegisterSceneSwarm("swarm-runtime-zone", "swarm-runtime-scene", group); err != nil {
		t.Fatalf("register scene swarm: %v", err)
	}

	result, err := r.DamageSceneSwarm("swarm-runtime-zone", "swarm-runtime-scene", "runtime-swarm-damage", 21)
	if err != nil {
		t.Fatalf("damage scene swarm: %v", err)
	}
	if result.Killed != 2 || result.RemainingAlive != 1 {
		t.Fatalf("unexpected damage result: %+v", result)
	}

	snapshot, err := r.SceneSnapshot("swarm-runtime-zone", "swarm-runtime-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if len(snapshot.Swarms) != 1 {
		t.Fatalf("expected 1 swarm snapshot, got %d", len(snapshot.Swarms))
	}
	if snapshot.Swarms[0].GroupID != "runtime-swarm-damage" {
		t.Fatalf("expected group id runtime-swarm-damage, got %s", snapshot.Swarms[0].GroupID)
	}
	if snapshot.Swarms[0].AliveCount != 1 {
		t.Fatalf("expected alive count 1, got %d", snapshot.Swarms[0].AliveCount)
	}
}

func TestRuntimeSceneSwarmSnapshotReturnsRegisteredState(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("swarm-runtime-snapshot-scene", 10*time.Millisecond)
	zone := world.NewZone("swarm-runtime-snapshot-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	group, err := swarm.NewGroup(swarm.Config{
		GroupID:      "runtime-swarm-snapshot",
		UnitCount:    2,
		UnitMaxHP:    15,
		AttackDamage: 8,
		TargetMode:   swarm.TargetModeNearestPlayer,
		SpawnPoints: []swarm.Point{
			{X: 4, Y: 5},
		},
	})
	if err != nil {
		t.Fatalf("new swarm group: %v", err)
	}
	if err := r.RegisterSceneSwarm("swarm-runtime-snapshot-zone", "swarm-runtime-snapshot-scene", group); err != nil {
		t.Fatalf("register scene swarm: %v", err)
	}

	snapshot, err := r.SceneSwarmSnapshot("swarm-runtime-snapshot-zone", "swarm-runtime-snapshot-scene", "runtime-swarm-snapshot")
	if err != nil {
		t.Fatalf("scene swarm snapshot: %v", err)
	}
	if snapshot.GroupID != "runtime-swarm-snapshot" {
		t.Fatalf("expected group id runtime-swarm-snapshot, got %s", snapshot.GroupID)
	}
	if snapshot.AliveCount != 2 || snapshot.TotalCount != 2 {
		t.Fatalf("unexpected snapshot counts: %+v", snapshot)
	}
}

func TestInstanceSceneBlueprintRestoresTemplateSwarms(t *testing.T) {
	r := rt.New()
	lobby := world.NewScene("instance-swarm-lobby", 10*time.Millisecond)
	template := world.NewScene("instance-swarm-template", 10*time.Millisecond)
	zone := world.NewZone("instance-swarm-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.World().AddZone(zone)

	group, err := swarm.NewGroup(swarm.Config{
		GroupID:      "instance-template-swarm",
		UnitCount:    2,
		UnitMaxHP:    12,
		AttackDamage: 4,
		TargetMode:   swarm.TargetModeNearestPlayer,
		SpawnPoints: []swarm.Point{
			{X: 8, Y: 9},
			{X: 10, Y: 11},
		},
	})
	if err != nil {
		t.Fatalf("new swarm group: %v", err)
	}
	if err := template.RegisterSwarm(group); err != nil {
		t.Fatalf("register template swarm: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := lobby.Start(ctx); err != nil {
		t.Fatalf("start lobby: %v", err)
	}
	if err := template.Start(ctx); err != nil {
		t.Fatalf("start template: %v", err)
	}

	for _, playerID := range []string{"instance-swarm-a", "instance-swarm-b"} {
		if _, err := r.ConnectPlayer(connection.NewMemory(playerID), playerID, "instance-swarm-zone", "instance-swarm-lobby"); err != nil {
			t.Fatalf("connect %s: %v", playerID, err)
		}
	}

	instance, err := r.CreateInstance("instance-swarm-zone", "instance-swarm-template", []string{"instance-swarm-a", "instance-swarm-b"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}

	instanceScene := r.World().Scene("instance-swarm-zone", instance.SceneID)
	if instanceScene == nil {
		t.Fatalf("expected instance scene")
	}

	snapshot := instanceScene.Snapshot()
	if len(snapshot.Swarms) != 1 {
		t.Fatalf("expected 1 swarm in instance scene, got %d", len(snapshot.Swarms))
	}
	if snapshot.Swarms[0].GroupID != "instance-template-swarm" {
		t.Fatalf("expected swarm group id instance-template-swarm, got %s", snapshot.Swarms[0].GroupID)
	}
}
