package runtime

import (
	"context"
	"testing"
	"time"

	"github.com/QTTQ/nano-masterai/connection"
	"github.com/QTTQ/nano-masterai/world"
	"github.com/QTTQ/nano-masterai/world/navigation"
)

func TestRuntimeMovePlayerToFollowsGridPath(t *testing.T) {
	r, scene, _ := newNavigationTestRuntime(t)

	if _, err := r.ConnectPlayer(connection.NewMemory("nav-hero"), "nav-hero", "nav-runtime-zone", "nav-runtime-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}

	if err := r.MovePlayerTo("nav-hero", 3, 0); err != nil {
		t.Fatalf("move player to target: %v", err)
	}
	time.Sleep(220 * time.Millisecond)

	actor := scene.Actor("nav-hero")
	if actor == nil {
		t.Fatal("expected player actor")
	}
	x, y := actor.Position()
	if x != 3 || y != 0 {
		t.Fatalf("expected player to reach target (3,0), got (%d,%d)", x, y)
	}
}

func TestRuntimeMovePlayerToCanBeOverriddenAndCancelledByManualMove(t *testing.T) {
	r, scene, _ := newNavigationTestRuntime(t)

	if _, err := r.ConnectPlayer(connection.NewMemory("nav-hero"), "nav-hero", "nav-runtime-zone", "nav-runtime-scene"); err != nil {
		t.Fatalf("connect player: %v", err)
	}

	if err := r.MovePlayerTo("nav-hero", 5, 0); err != nil {
		t.Fatalf("move to first target: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if err := r.MovePlayerTo("nav-hero", 0, 4); err != nil {
		t.Fatalf("override path: %v", err)
	}
	time.Sleep(120 * time.Millisecond)

	if err := r.MovePlayer("nav-hero", 1, 0); err != nil {
		t.Fatalf("manual move: %v", err)
	}
	time.Sleep(80 * time.Millisecond)

	if _, ok := r.moveTaskForPlayer("nav-hero"); ok {
		t.Fatal("expected manual move to cancel navigation task")
	}

	actor := scene.Actor("nav-hero")
	if actor == nil {
		t.Fatal("expected player actor")
	}
	x, _ := actor.Position()
	if x <= 0 {
		t.Fatalf("expected manual move to advance position, got x=%d", x)
	}
}

func TestRuntimeTransferAndDeathClearMoveTask(t *testing.T) {
	r, scene, otherScene := newNavigationTestRuntime(t)

	if _, err := r.ConnectPlayer(connection.NewMemory("nav-hero"), "nav-hero", "nav-runtime-zone", "nav-runtime-scene"); err != nil {
		t.Fatalf("connect hero: %v", err)
	}
	if _, err := r.ConnectPlayer(connection.NewMemory("nav-attacker"), "nav-attacker", "nav-runtime-zone", "nav-runtime-scene"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}
	if attacker := scene.Actor("nav-attacker"); attacker != nil {
		attacker.SetPosition(4, 4)
		attacker.SetSpawnPosition(4, 4)
	}

	if err := r.MovePlayerTo("nav-hero", 5, 0); err != nil {
		t.Fatalf("move to target: %v", err)
	}
	if _, err := r.TransferPlayer("nav-hero", "nav-runtime-zone", "nav-other-scene"); err != nil {
		t.Fatalf("transfer player: %v", err)
	}
	if _, ok := r.moveTaskForPlayer("nav-hero"); ok {
		t.Fatal("expected transfer to clear move task")
	}

	if err := r.MovePlayerTo("nav-hero", 2, 2); err != nil {
		t.Fatalf("move after transfer: %v", err)
	}
	hero := otherScene.Actor("nav-hero")
	if hero == nil {
		t.Fatal("expected transferred hero actor")
	}
	if otherScene.Enter(world.NewMonster("nav-slime", 0, 0, 20)) == nil {
		t.Fatal("expected test monster")
	}
	hero.SetHealth(1)
	otherScene.EnqueueAttack("nav-slime", world.AttackCommand{TargetID: "nav-hero", Damage: 5})
	time.Sleep(80 * time.Millisecond)

	if _, ok := r.moveTaskForPlayer("nav-hero"); ok {
		t.Fatal("expected death to clear move task")
	}
}

func TestRuntimeMovePlayerToReroutesWhenNextTileBecomesOccupied(t *testing.T) {
	scene := world.NewScene("nav-runtime-scene", 20*time.Millisecond)
	scene.SetNavigationGrid(navigation.NewGridMap(5, 5, nil))
	otherScene := world.NewScene("nav-other-scene", 20*time.Millisecond)
	otherScene.SetNavigationGrid(navigation.NewGridMap(5, 5, nil))

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}
	if err := otherScene.Start(ctx); err != nil {
		t.Fatalf("start other scene: %v", err)
	}

	zone := world.NewZone("nav-runtime-zone")
	zone.AddScene(scene)
	zone.AddScene(otherScene)

	r := New()
	r.World().AddZone(zone)

	if _, err := r.ConnectPlayer(connection.NewMemory("nav-hero"), "nav-hero", "nav-runtime-zone", "nav-runtime-scene"); err != nil {
		t.Fatalf("connect hero: %v", err)
	}

	if err := r.MovePlayerTo("nav-hero", 3, 0); err != nil {
		t.Fatalf("move to target: %v", err)
	}
	if scene.Enter(world.NewMonster("lane-blocker", 1, 0, 20)) == nil {
		t.Fatal("expected blocker monster")
	}

	time.Sleep(320 * time.Millisecond)

	actor := scene.Actor("nav-hero")
	if actor == nil {
		t.Fatal("expected player actor")
	}
	x, y := actor.Position()
	if x != 3 || y != 0 {
		t.Fatalf("expected rerouted player to reach target (3,0), got (%d,%d)", x, y)
	}
}

func newNavigationTestRuntime(t *testing.T) (*Runtime, *world.Scene, *world.Scene) {
	t.Helper()
	return newNavigationTestRuntimeWithInterval(t, 10*time.Millisecond)
}

func newNavigationTestRuntimeWithInterval(t *testing.T, interval time.Duration) (*Runtime, *world.Scene, *world.Scene) {
	t.Helper()

	scene := world.NewScene("nav-runtime-scene", interval)
	scene.SetNavigationGrid(navigation.NewGridMap(6, 6, []navigation.Coord{
		{X: 1, Y: 0},
		{X: 1, Y: 1},
		{X: 1, Y: 2},
	}))
	otherScene := world.NewScene("nav-other-scene", interval)
	otherScene.SetNavigationGrid(navigation.NewGridMap(6, 6, nil))

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}
	if err := otherScene.Start(ctx); err != nil {
		t.Fatalf("start other scene: %v", err)
	}

	zone := world.NewZone("nav-runtime-zone")
	zone.AddScene(scene)
	zone.AddScene(otherScene)

	r := New()
	r.World().AddZone(zone)
	return r, scene, otherScene
}
