package runtime

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/QTTQ/nano-master/connection"
	"github.com/QTTQ/nano-master/instances"
	"github.com/QTTQ/nano-master/player"
	"github.com/QTTQ/nano-master/world"
	"github.com/QTTQ/nano-master/world/navigation"
	"github.com/QTTQ/nano-master/world/swarm"
)

func TestApplyInstanceSceneBlueprintReturnsErrorOnInvalidSwarmSnapshot(t *testing.T) {
	scene := world.NewScene("blueprint-invalid-swarm", 10*time.Millisecond)
	seed, err := swarm.NewGroup(swarm.Config{
		GroupID:      "existing-swarm",
		UnitCount:    1,
		UnitMaxHP:    10,
		AttackDamage: 5,
		TargetMode:   swarm.TargetModeNearestPlayer,
		SpawnPoints:  []swarm.Point{{X: 1, Y: 1}},
	})
	if err != nil {
		t.Fatalf("new seed swarm: %v", err)
	}
	if actor := scene.Enter(world.NewMonster("existing-monster", 3, 4, 20)); actor == nil {
		t.Fatalf("expected seed monster")
	}
	if err := scene.RegisterSwarm(seed); err != nil {
		t.Fatalf("register seed swarm: %v", err)
	}
	before := scene.Snapshot()

	blueprint := instanceSceneBlueprint{
		swarms: []swarm.GroupSnapshot{
			{
				GroupID:      "broken-swarm",
				UnitMaxHP:    10,
				AttackDamage: 5,
				TargetMode:   swarm.TargetModeNearestPlayer,
				SpawnPoints:  []swarm.Point{{X: 1, Y: 1}},
				AliveCount:   1,
				TotalCount:   1,
				Units: []swarm.UnitSnapshot{
					{HP: 11, Alive: true, SpawnPoint: swarm.Point{X: 1, Y: 1}},
				},
			},
		},
	}

	if err := applyInstanceSceneBlueprint(scene, blueprint); err == nil {
		t.Fatalf("expected invalid swarm blueprint to return error")
	}
	after := scene.Snapshot()
	if !reflect.DeepEqual(after, before) {
		t.Fatalf("expected invalid blueprint apply to keep scene unchanged, before=%+v after=%+v", before, after)
	}
}

func TestAttachInstanceSceneBlueprintRemovesSceneOnFailure(t *testing.T) {
	zone := world.NewZone("blueprint-attach-zone")
	scene := world.NewScene("blueprint-attach-scene", 10*time.Millisecond)
	blueprint := instanceSceneBlueprint{
		swarms: []swarm.GroupSnapshot{
			{
				GroupID:      "broken-swarm",
				UnitMaxHP:    10,
				AttackDamage: 5,
				TargetMode:   swarm.TargetModeNearestPlayer,
				SpawnPoints:  []swarm.Point{{X: 1, Y: 1}},
				AliveCount:   1,
				TotalCount:   1,
				Units: []swarm.UnitSnapshot{
					{HP: 11, Alive: true, SpawnPoint: swarm.Point{X: 1, Y: 1}},
				},
			},
		},
	}

	if err := attachInstanceSceneBlueprint(zone, scene, blueprint); err == nil {
		t.Fatalf("expected attach instance scene blueprint to fail")
	}
	if zone.Scene(scene.ID()) != nil {
		t.Fatalf("expected failed blueprint attach to remove half-initialized scene")
	}
}

func TestRuntimeResetInstanceEncounterDoesNotAdvanceProgressWhenBlueprintInvalid(t *testing.T) {
	r := New()
	scene := world.NewScene("reset-invalid-blueprint-scene", 10*time.Millisecond)
	zone := world.NewZone("reset-invalid-blueprint-zone")
	zone.AddScene(scene)
	r.world.AddZone(zone)

	instance, err := r.matchmaking.CreateInstance("reset-invalid-blueprint-zone", "reset-template", []string{"reset-player"})
	if err != nil {
		t.Fatalf("create instance metadata: %v", err)
	}
	instance, err = r.matchmaking.ActivateInstance(instance.ID, scene.ID())
	if err != nil {
		t.Fatalf("activate instance metadata: %v", err)
	}

	if actor := scene.Enter(world.NewMonster("existing-monster", 7, 8, 50)); actor == nil {
		t.Fatalf("expected seed monster")
	}
	seed, err := swarm.NewGroup(swarm.Config{
		GroupID:      "existing-swarm",
		UnitCount:    1,
		UnitMaxHP:    10,
		AttackDamage: 5,
		TargetMode:   swarm.TargetModeNearestPlayer,
		SpawnPoints:  []swarm.Point{{X: 2, Y: 2}},
	})
	if err != nil {
		t.Fatalf("new seed swarm: %v", err)
	}
	if err := scene.RegisterSwarm(seed); err != nil {
		t.Fatalf("register seed swarm: %v", err)
	}
	sceneBefore := scene.Snapshot()

	if _, err := r.instances.Start(instance.ID, instances.Config{TotalWaves: 3, BossID: "boss-1", CombatContext: "ctx"}); err != nil {
		t.Fatalf("start instance progress: %v", err)
	}
	if _, err := r.instances.AdvanceWave(instance.ID); err != nil {
		t.Fatalf("advance instance wave: %v", err)
	}
	progressBefore, ok := r.instances.Snapshot(instance.ID)
	if !ok {
		t.Fatalf("expected instance progress snapshot")
	}

	r.instanceSceneBlueprints.set(instance.ID, instanceSceneBlueprint{
		swarms: []swarm.GroupSnapshot{
			{
				GroupID:      "broken-swarm",
				UnitMaxHP:    10,
				AttackDamage: 5,
				TargetMode:   swarm.TargetModeNearestPlayer,
				SpawnPoints:  []swarm.Point{{X: 1, Y: 1}},
				AliveCount:   1,
				TotalCount:   1,
				Units: []swarm.UnitSnapshot{
					{HP: 11, Alive: true, SpawnPoint: swarm.Point{X: 1, Y: 1}},
				},
			},
		},
	})

	if _, err := r.ResetInstanceEncounter(instance.ID); err == nil {
		t.Fatalf("expected reset instance encounter to fail on invalid blueprint")
	}

	progressAfter, ok := r.instances.Snapshot(instance.ID)
	if !ok {
		t.Fatalf("expected instance progress snapshot after failed reset")
	}
	if !reflect.DeepEqual(progressAfter, progressBefore) {
		t.Fatalf("expected failed reset to keep progress unchanged, before=%+v after=%+v", progressBefore, progressAfter)
	}
	sceneAfter := scene.Snapshot()
	if !reflect.DeepEqual(sceneAfter, sceneBefore) {
		t.Fatalf("expected failed reset to keep scene unchanged, before=%+v after=%+v", sceneBefore, sceneAfter)
	}
}

func TestApplyPreparedInstanceSceneBlueprintRestoresFullMonsterState(t *testing.T) {
	template := world.NewScene("blueprint-full-state-template", 10*time.Millisecond)
	templateActor := template.Enter(world.NewMonster("blueprint-full-state-boss", 4, 5, 200))
	if templateActor == nil {
		t.Fatalf("expected template actor")
	}
	templateActor.SetHealth(0)
	templateActor.SetShield(17)
	templateActor.SetBarrier(9)

	scene := world.NewScene("blueprint-full-state-instance", 10*time.Millisecond)
	if actor := scene.Enter(world.NewMonster("blueprint-full-state-boss", 1, 1, 80)); actor == nil {
		t.Fatalf("expected instance actor")
	}

	blueprint := buildInstanceSceneBlueprint(template)
	prepared, err := prepareInstanceSceneBlueprint(blueprint)
	if err != nil {
		t.Fatalf("prepare blueprint: %v", err)
	}
	if err := applyPreparedInstanceSceneBlueprint(scene, prepared); err != nil {
		t.Fatalf("apply prepared blueprint: %v", err)
	}

	restored := scene.Actor("blueprint-full-state-boss")
	if restored == nil {
		t.Fatalf("expected restored actor")
	}
	if x, y := restored.Position(); x != 4 || y != 5 {
		t.Fatalf("expected restored position (4,5), got (%d,%d)", x, y)
	}
	if restored.MaxHealth() != 200 || restored.Health() != 0 {
		t.Fatalf("expected restored hp state max=200 hp=0, got max=%d hp=%d", restored.MaxHealth(), restored.Health())
	}
	if restored.Shield() != 17 || restored.Barrier() != 9 {
		t.Fatalf("expected restored protection state shield=17 barrier=9, got shield=%d barrier=%d", restored.Shield(), restored.Barrier())
	}
	if restored.Alive() {
		t.Fatalf("expected restored actor to stay dead")
	}
}

func TestSceneSyncCollectorUsesNearestSwarmSpawnPointForVisibilityAndAnchor(t *testing.T) {
	scene := world.NewScene("collector-swarm-anchor-scene", 10*time.Millisecond)
	scene.SetAOIRadius(6)

	observer := scene.EnterPlayer(player.NewContext("collector-swarm-anchor-observer"))
	if observer == nil {
		t.Fatalf("expected observer actor")
	}
	observer.SetPosition(20, 0)

	group, err := swarm.NewGroup(swarm.Config{
		GroupID:      "collector-swarm-anchor",
		UnitCount:    2,
		UnitMaxHP:    10,
		AttackDamage: 1,
		TargetMode:   swarm.TargetModeNearestPlayer,
		SpawnPoints: []swarm.Point{
			{X: 0, Y: 0},
			{X: 20, Y: 0},
		},
	})
	if err != nil {
		t.Fatalf("new swarm group: %v", err)
	}
	if err := scene.RegisterSwarm(group); err != nil {
		t.Fatalf("register swarm: %v", err)
	}

	collector := newSceneSyncCollector("collector-swarm-anchor-observer", SceneSyncConfig{})
	frame, ok := collector.BuildFrame(scene, scene.SyncView())
	if !ok {
		t.Fatalf("expected swarm near second spawn point to be visible to observer")
	}
	if len(frame.Enter) != 1 || frame.Enter[0].Swarm == nil {
		t.Fatalf("expected one entered swarm object, got %+v", frame.Enter)
	}
	if frame.Enter[0].Swarm.Anchor.X != 20 || frame.Enter[0].Swarm.Anchor.Y != 0 {
		t.Fatalf("expected swarm anchor to use nearest spawn point (20,0), got %+v", frame.Enter[0].Swarm.Anchor)
	}
}

func TestRuntimeCloseInstanceRoomRemovesSceneNavigationDriverRegistration(t *testing.T) {
	r := New()
	lobby := world.NewScene("nav-driver-cleanup-lobby", 10*time.Millisecond)
	template := world.NewScene("nav-driver-cleanup-template", 10*time.Millisecond)
	template.SetNavigationGrid(navigation.NewGridMap(12, 12, nil))
	zone := world.NewZone("nav-driver-cleanup-zone")
	zone.AddScene(lobby)
	zone.AddScene(template)
	r.world.AddZone(zone)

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

	if _, err := r.ConnectPlayer(connection.NewMemory("nav-driver-cleanup-player"), "nav-driver-cleanup-player", "nav-driver-cleanup-zone", "nav-driver-cleanup-lobby"); err != nil {
		t.Fatalf("connect player: %v", err)
	}

	instance, err := r.CreateInstance("nav-driver-cleanup-zone", "nav-driver-cleanup-template", []string{"nav-driver-cleanup-player"})
	if err != nil {
		t.Fatalf("create instance: %v", err)
	}
	instanceScene := r.world.Scene("nav-driver-cleanup-zone", instance.SceneID)
	if instanceScene == nil {
		t.Fatalf("expected instance scene")
	}
	if err := r.MovePlayerTo("nav-driver-cleanup-player", 5, 0); err != nil {
		t.Fatalf("move player to attach navigation driver: %v", err)
	}
	if _, loaded := r.sceneNavigationDrivers.Load(instanceScene); !loaded {
		t.Fatalf("expected navigation driver registration for instance scene")
	}
	if _, err := r.StartInstanceEncounter(instance.ID, instances.Config{TotalWaves: 1, BossID: "nav-driver-cleanup-boss"}); err != nil {
		t.Fatalf("start encounter: %v", err)
	}
	if _, err := r.FailInstanceEncounter(instance.ID, "wipe"); err != nil {
		t.Fatalf("fail encounter: %v", err)
	}
	if _, err := r.CloseInstanceRoom(instance.ID, "nav-driver-cleanup-zone", "nav-driver-cleanup-lobby"); err != nil {
		t.Fatalf("close instance room: %v", err)
	}
	if _, loaded := r.sceneNavigationDrivers.Load(instanceScene); loaded {
		t.Fatalf("expected close instance room to clear navigation driver registration")
	}
}
