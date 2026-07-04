package runtime_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/QTTQ/nano-masterai/connection"
	rt "github.com/QTTQ/nano-masterai/runtime"
	"github.com/QTTQ/nano-masterai/world"
	"github.com/QTTQ/nano-masterai/world/swarm"
)

func TestRuntimeInstallSceneSwarmCombatDriverMakesSwarmAttackPlayerOnTick(t *testing.T) {
	r, scene := newSwarmDriverTestRuntime(t, "runtime-swarm-driver-attack-zone", "runtime-swarm-driver-attack-scene")

	group := mustNewRuntimeSwarmDriverGroup(t, swarm.Config{
		GroupID:      "runtime-swarm-driver-attack",
		UnitCount:    1,
		UnitMaxHP:    10,
		AttackDamage: 7,
		TargetMode:   swarm.TargetModeNearestPlayer,
		Behavior: swarm.BehaviorConfig{
			AcquireRadius:       10,
			AttackRadius:        2,
			AttackIntervalTicks: 0,
		},
		SpawnPoints: []swarm.Point{{X: 0, Y: 0}},
	})
	if err := r.RegisterSceneSwarm("runtime-swarm-driver-attack-zone", "runtime-swarm-driver-attack-scene", group); err != nil {
		t.Fatalf("register scene swarm: %v", err)
	}
	if err := r.InstallSceneSwarmCombatDriver("runtime-swarm-driver-attack-zone", "runtime-swarm-driver-attack-scene"); err != nil {
		t.Fatalf("install swarm combat driver: %v", err)
	}

	conn := connection.NewMemory("runtime-swarm-driver-attack-player-conn")
	actor, err := r.ConnectPlayer(conn, "runtime-swarm-driver-attack-player", "runtime-swarm-driver-attack-zone", "runtime-swarm-driver-attack-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	actor.SetPosition(1, 0)
	initialHealth := actor.Health()

	waitForRuntimeSwarmDriver(t, 2*time.Second, func() bool {
		latest := scene.Actor("runtime-swarm-driver-attack-player")
		return latest != nil && latest.Health() < initialHealth
	})

	latest := scene.Actor("runtime-swarm-driver-attack-player")
	if latest == nil {
		t.Fatalf("expected connected player actor")
	}
	damageTaken := initialHealth - latest.Health()
	if damageTaken < 7 || damageTaken%7 != 0 {
		t.Fatalf("expected health to drop by one or more 7-point hits from %d, got %d", initialHealth, latest.Health())
	}

	snapshot, err := r.SceneSnapshot("runtime-swarm-driver-attack-zone", "runtime-swarm-driver-attack-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if len(snapshot.Swarms) != 1 {
		t.Fatalf("expected 1 swarm snapshot, got %d", len(snapshot.Swarms))
	}
	if !snapshot.Swarms[0].BehaviorState.InCombat {
		t.Fatalf("expected swarm to enter combat")
	}
	if snapshot.Swarms[0].BehaviorState.CurrentTargetID != "runtime-swarm-driver-attack-player" {
		t.Fatalf("expected current target runtime-swarm-driver-attack-player, got %s", snapshot.Swarms[0].BehaviorState.CurrentTargetID)
	}
}

func TestRuntimeInstallSceneSwarmCombatDriverZeroDamageStillLocksTargetWithoutHealthLoss(t *testing.T) {
	r, scene := newSwarmDriverTestRuntime(t, "runtime-swarm-driver-zero-zone", "runtime-swarm-driver-zero-scene")

	group := mustNewRuntimeSwarmDriverGroup(t, swarm.Config{
		GroupID:      "runtime-swarm-driver-zero",
		UnitCount:    1,
		UnitMaxHP:    10,
		AttackDamage: 0,
		TargetMode:   swarm.TargetModeNearestPlayer,
		Behavior: swarm.BehaviorConfig{
			AcquireRadius:       10,
			AttackRadius:        2,
			AttackIntervalTicks: 0,
		},
		SpawnPoints: []swarm.Point{{X: 0, Y: 0}},
	})
	if err := r.RegisterSceneSwarm("runtime-swarm-driver-zero-zone", "runtime-swarm-driver-zero-scene", group); err != nil {
		t.Fatalf("register scene swarm: %v", err)
	}
	if err := r.InstallSceneSwarmCombatDriver("runtime-swarm-driver-zero-zone", "runtime-swarm-driver-zero-scene"); err != nil {
		t.Fatalf("install swarm combat driver: %v", err)
	}

	conn := connection.NewMemory("runtime-swarm-driver-zero-player-conn")
	actor, err := r.ConnectPlayer(conn, "runtime-swarm-driver-zero-player", "runtime-swarm-driver-zero-zone", "runtime-swarm-driver-zero-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	actor.SetPosition(1, 0)
	initialHealth := actor.Health()

	waitForRuntimeSwarmDriver(t, 2*time.Second, func() bool {
		snapshot, err := r.SceneSnapshot("runtime-swarm-driver-zero-zone", "runtime-swarm-driver-zero-scene")
		if err != nil || len(snapshot.Swarms) != 1 {
			return false
		}
		return snapshot.Swarms[0].BehaviorState.InCombat &&
			snapshot.Swarms[0].BehaviorState.CurrentTargetID == "runtime-swarm-driver-zero-player"
	})

	latest := scene.Actor("runtime-swarm-driver-zero-player")
	if latest == nil {
		t.Fatalf("expected connected player actor")
	}
	if latest.Health() != initialHealth {
		t.Fatalf("expected zero-damage swarm to keep health %d, got %d", initialHealth, latest.Health())
	}
}

func TestRuntimeInstallSceneSwarmCombatDriverPublishesBehaviorEventAndSnapshotState(t *testing.T) {
	r, _ := newSwarmDriverTestRuntime(t, "runtime-swarm-driver-observe-zone", "runtime-swarm-driver-observe-scene")

	group := mustNewRuntimeSwarmDriverGroup(t, swarm.Config{
		GroupID:      "runtime-swarm-driver-observe",
		UnitCount:    1,
		UnitMaxHP:    10,
		AttackDamage: 0,
		TargetMode:   swarm.TargetModeNearestPlayer,
		Behavior: swarm.BehaviorConfig{
			AcquireRadius:       10,
			AttackRadius:        2,
			AttackIntervalTicks: 3,
		},
		SpawnPoints: []swarm.Point{{X: 0, Y: 0}},
	})
	if err := r.RegisterSceneSwarm("runtime-swarm-driver-observe-zone", "runtime-swarm-driver-observe-scene", group); err != nil {
		t.Fatalf("register scene swarm: %v", err)
	}
	if err := r.InstallSceneSwarmCombatDriver("runtime-swarm-driver-observe-zone", "runtime-swarm-driver-observe-scene"); err != nil {
		t.Fatalf("install swarm combat driver: %v", err)
	}

	conn := connection.NewMemory("runtime-swarm-driver-observe-player-conn")
	if _, err := r.ConnectPlayer(conn, "runtime-swarm-driver-observe-player", "runtime-swarm-driver-observe-zone", "runtime-swarm-driver-observe-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}
	sceneActor := r.World().Scene("runtime-swarm-driver-observe-zone", "runtime-swarm-driver-observe-scene").Actor("runtime-swarm-driver-observe-player")
	if sceneActor == nil {
		t.Fatalf("expected connected player actor")
	}
	sceneActor.SetPosition(1, 0)

	waitForRuntimeSwarmDriver(t, 2*time.Second, func() bool {
		return runtimeSwarmBehaviorEventSeen(conn.Outbox(), "runtime-swarm-driver-observe", "runtime-swarm-driver-observe-player")
	})

	snapshot, err := r.SceneSnapshot("runtime-swarm-driver-observe-zone", "runtime-swarm-driver-observe-scene")
	if err != nil {
		t.Fatalf("scene snapshot: %v", err)
	}
	if len(snapshot.Swarms) != 1 {
		t.Fatalf("expected 1 swarm snapshot, got %d", len(snapshot.Swarms))
	}
	if snapshot.Swarms[0].BehaviorState.CurrentTargetID != "runtime-swarm-driver-observe-player" {
		t.Fatalf("expected current target runtime-swarm-driver-observe-player, got %s", snapshot.Swarms[0].BehaviorState.CurrentTargetID)
	}
	if !snapshot.Swarms[0].BehaviorState.InCombat {
		t.Fatalf("expected swarm snapshot to expose in-combat behavior state")
	}
}

func TestRuntimeInstallSceneSwarmCombatDriverIsIdempotentForRepeatedRuntimeCalls(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("runtime-swarm-driver-idempotent-scene", 50*time.Millisecond)
	zone := world.NewZone("runtime-swarm-driver-idempotent-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer r.Stop(context.Background())
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	group := mustNewRuntimeSwarmDriverGroup(t, swarm.Config{
		GroupID:      "runtime-swarm-driver-idempotent",
		UnitCount:    1,
		UnitMaxHP:    10,
		AttackDamage: 7,
		TargetMode:   swarm.TargetModeNearestPlayer,
		Behavior: swarm.BehaviorConfig{
			AcquireRadius:       10,
			AttackRadius:        2,
			AttackIntervalTicks: 0,
		},
		SpawnPoints: []swarm.Point{{X: 0, Y: 0}},
	})
	if err := r.RegisterSceneSwarm("runtime-swarm-driver-idempotent-zone", "runtime-swarm-driver-idempotent-scene", group); err != nil {
		t.Fatalf("register scene swarm: %v", err)
	}
	if err := r.InstallSceneSwarmCombatDriver("runtime-swarm-driver-idempotent-zone", "runtime-swarm-driver-idempotent-scene"); err != nil {
		t.Fatalf("first install swarm combat driver: %v", err)
	}
	if err := r.InstallSceneSwarmCombatDriver("runtime-swarm-driver-idempotent-zone", "runtime-swarm-driver-idempotent-scene"); err != nil {
		t.Fatalf("second install swarm combat driver: %v", err)
	}

	conn := connection.NewMemory("runtime-swarm-driver-idempotent-player-conn")
	actor, err := r.ConnectPlayer(conn, "runtime-swarm-driver-idempotent-player", "runtime-swarm-driver-idempotent-zone", "runtime-swarm-driver-idempotent-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	actor.SetPosition(1, 0)
	initialHealth := actor.Health()

	waitForRuntimeSwarmDriver(t, 2*time.Second, func() bool {
		latest := scene.Actor("runtime-swarm-driver-idempotent-player")
		return latest != nil && latest.Health() < initialHealth
	})

	latest := scene.Actor("runtime-swarm-driver-idempotent-player")
	if latest == nil {
		t.Fatalf("expected connected player actor")
	}
	if latest.Health() != initialHealth-7 {
		t.Fatalf("expected repeated runtime installs to apply exactly one first hit, got health %d from initial %d", latest.Health(), initialHealth)
	}
}

func newSwarmDriverTestRuntime(t *testing.T, zoneID, sceneID string) (*rt.Runtime, *world.Scene) {
	t.Helper()

	r := rt.New()
	scene := world.NewScene(sceneID, 10*time.Millisecond)
	zone := world.NewZone(zoneID)
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	t.Cleanup(func() {
		if err := r.Stop(context.Background()); err != nil {
			t.Fatalf("stop runtime: %v", err)
		}
	})
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}
	return r, scene
}

func mustNewRuntimeSwarmDriverGroup(t *testing.T, cfg swarm.Config) *swarm.Group {
	t.Helper()

	group, err := swarm.NewGroup(cfg)
	if err != nil {
		t.Fatalf("new swarm group: %v", err)
	}
	return group
}

func waitForRuntimeSwarmDriver(t *testing.T, timeout time.Duration, predicate func() bool) {
	t.Helper()

	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if predicate() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("condition not met within %s", timeout)
}

func runtimeSwarmBehaviorEventSeen(outbox [][]byte, groupID, targetID string) bool {
	for _, payload := range outbox {
		var envelope struct {
			Type    string `json:"type"`
			Payload struct {
				EventType string `json:"eventType"`
				Event     struct {
					GroupID string `json:"groupId"`
					State   struct {
						CurrentTargetID string `json:"currentTargetId"`
						InCombat        bool   `json:"inCombat"`
					} `json:"state"`
				} `json:"event"`
			} `json:"payload"`
		}
		if err := json.Unmarshal(payload, &envelope); err != nil {
			continue
		}
		if envelope.Type != "state_sync" || envelope.Payload.EventType != "swarm_behavior_updated" {
			continue
		}
		if envelope.Payload.Event.GroupID != groupID {
			continue
		}
		if envelope.Payload.Event.State.CurrentTargetID != targetID {
			continue
		}
		if !envelope.Payload.Event.State.InCombat {
			continue
		}
		return true
	}
	return false
}
