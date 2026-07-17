package world_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QTTQ/nano-master/game"
	"github.com/QTTQ/nano-master/player"
	"github.com/QTTQ/nano-master/world"
	"github.com/QTTQ/nano-master/world/navigation"
	"github.com/QTTQ/nano-master/world/swarm"
)

func TestSceneRejectsInvalidAndDuplicateEntries(t *testing.T) {
	scene := world.NewScene("entry-validation", time.Millisecond)
	if actor := scene.Enter(nil); actor != nil {
		t.Fatalf("nil entity entered scene: %#v", actor)
	}
	if actor := scene.Enter(world.PlayerEntity("")); actor != nil {
		t.Fatalf("empty entity id entered scene: %#v", actor)
	}
	if actor := scene.EnterPlayer(nil); actor != nil {
		t.Fatalf("nil player context entered scene: %#v", actor)
	}

	first := scene.Enter(world.PlayerEntity("hero"))
	if first == nil {
		t.Fatal("valid player did not enter scene")
	}
	if duplicate := scene.Enter(world.NewMonster("hero", 5, 6, 10)); duplicate != nil {
		t.Fatalf("duplicate actor replaced existing player: %#v", duplicate)
	}
	if scene.Actor("hero") != first {
		t.Fatal("duplicate entry changed the existing actor")
	}

	contextPlayer := scene.EnterPlayer(player.NewContext("context-hero"))
	if contextPlayer == nil {
		t.Fatal("valid player context did not enter scene")
	}
	if duplicate := scene.EnterPlayer(player.NewContext("context-hero")); duplicate != nil {
		t.Fatalf("duplicate player context replaced existing actor: %#v", duplicate)
	}
	if scene.Actor("context-hero") != contextPlayer {
		t.Fatal("duplicate player context changed the existing actor")
	}

	transferred := scene.EnterTransferredPlayer(player.NewContext("transfer-hero"), nil)
	if transferred == nil {
		t.Fatal("valid transferred player did not enter scene")
	}
	if duplicate := scene.EnterTransferredPlayer(player.NewContext("transfer-hero"), nil); duplicate != nil {
		t.Fatalf("duplicate transferred player replaced existing actor: %#v", duplicate)
	}
	if scene.Actor("transfer-hero") != transferred {
		t.Fatal("duplicate transferred player changed the existing actor")
	}
}

func TestSceneIgnoresNilDriver(t *testing.T) {
	scene := world.NewScene("nil-driver", time.Millisecond)
	scene.AddDriver(nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	if scene.TickCount() == 0 {
		t.Fatal("nil driver stopped the scene tick")
	}
}

func TestSceneStartRejectsNilContext(t *testing.T) {
	scene := world.NewScene("nil-context", time.Millisecond)
	//lint:ignore SA1012 这里专门验证公开 API 对 nil 上下文返回错误。
	if err := scene.Start(nil); err == nil {
		t.Fatal("nil context started an unowned scene tick")
	}
}

func TestNilSceneStartReturnsError(t *testing.T) {
	var scene *world.Scene
	if err := scene.Start(context.Background()); err == nil {
		t.Fatal("nil scene start was accepted")
	}
}

func TestSceneAuthoritativeSkillConsumesResourceAndEnforcesCooldown(t *testing.T) {
	scene := world.NewScene("skill-authority", 10*time.Millisecond)
	hero := scene.Enter(world.PlayerEntity("hero"))
	target := scene.Enter(world.NewMonster("slime", 1, 0, 10))
	skill := game.Skill{ID: "slash", Damage: 3, Range: 1, CooldownMilliseconds: 20, ResourceCost: 2, Target: game.SkillTargetEnemy}
	if err := scene.ConfigureActorSkills("hero", []game.Skill{skill}, 4); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatal(err)
	}

	if err := scene.EnqueueSequencedSkill("hero", 1, "slime", skill); err != nil {
		t.Fatal(err)
	}
	waitForAcknowledgedSequence(t, scene, "hero", 1)
	if target.Health() != 7 || scene.ActorResource("hero") != 2 {
		t.Fatalf("first cast health=%d resource=%d", target.Health(), scene.ActorResource("hero"))
	}
	if err := scene.EnqueueSequencedSkill("hero", 2, "slime", skill); err != nil {
		t.Fatal(err)
	}
	waitForAcknowledgedSequence(t, scene, "hero", 2)
	if target.Health() != 7 || scene.ActorResource("hero") != 2 {
		t.Fatalf("cooldown cast health=%d resource=%d", target.Health(), scene.ActorResource("hero"))
	}
	for scene.TickCount() < 3 {
		time.Sleep(time.Millisecond)
	}
	if err := scene.EnqueueSequencedSkill("hero", 3, "slime", skill); err != nil {
		t.Fatal(err)
	}
	waitForAcknowledgedSequence(t, scene, "hero", 3)
	if target.Health() != 4 || scene.ActorResource("hero") != 0 || hero == nil {
		t.Fatalf("third cast health=%d resource=%d", target.Health(), scene.ActorResource("hero"))
	}
}

func TestSceneAuthoritativeSkillRejectsOwnershipRangeTargetAndResourceViolations(t *testing.T) {
	tests := []struct {
		name      string
		target    world.Entity
		configure bool
		resource  int
	}{
		{name: "not owned", target: world.NewMonster("target", 1, 0, 10), resource: 5},
		{name: "out of range", target: world.NewMonster("target", 3, 0, 10), configure: true, resource: 5},
		{name: "wrong target", target: world.PlayerEntity("target"), configure: true, resource: 5},
		{name: "resource short", target: world.NewMonster("target", 1, 0, 10), configure: true, resource: 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			scene := world.NewScene("skill-rejected", time.Millisecond)
			scene.Enter(world.PlayerEntity("hero"))
			target := scene.Enter(test.target)
			skill := game.Skill{ID: "slash", Damage: 3, Range: 1, ResourceCost: 2, Target: game.SkillTargetEnemy}
			if test.configure {
				if err := scene.ConfigureActorSkills("hero", []game.Skill{skill}, test.resource); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if err := scene.Start(ctx); err != nil {
				t.Fatal(err)
			}
			if err := scene.EnqueueSequencedSkill("hero", 1, "target", skill); err != nil {
				t.Fatal(err)
			}
			waitForAcknowledgedSequence(t, scene, "hero", 1)
			if target.Health() != target.MaxHealth() {
				t.Fatalf("rejected skill changed target health to %d", target.Health())
			}
		})
	}
}

func TestSceneSequencedMoveAcknowledgesOnlyAfterTick(t *testing.T) {
	scene := world.NewScene("sequenced-move", 20*time.Millisecond)
	scene.Enter(world.PlayerEntity("hero"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatal(err)
	}

	if err := scene.EnqueueSequencedMove("hero", 1, world.MoveCommand{DX: 1}); err != nil {
		t.Fatal(err)
	}
	if acknowledged := scene.AcknowledgedSequence("hero"); acknowledged != 0 {
		t.Fatalf("sequence acknowledged before tick: %d", acknowledged)
	}
	waitForAcknowledgedSequence(t, scene, "hero", 1)
	if x, _ := scene.Actor("hero").Position(); x != 1 {
		t.Fatalf("player x = %d, want 1", x)
	}
}

func TestSceneSequencedMoveRejectsDuplicateAndOutOfOrderInput(t *testing.T) {
	scene := world.NewScene("sequenced-dedup", time.Millisecond)
	scene.Enter(world.PlayerEntity("hero"))
	if err := scene.EnqueueSequencedMove("hero", 2, world.MoveCommand{DX: 1}); err != nil {
		t.Fatal(err)
	}
	for _, sequence := range []uint64{2, 1} {
		if err := scene.EnqueueSequencedMove("hero", sequence, world.MoveCommand{DX: 1}); !errors.Is(err, world.ErrCommandSequenceNotIncreasing) {
			t.Fatalf("sequence %d error = %v", sequence, err)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatal(err)
	}
	waitForAcknowledgedSequence(t, scene, "hero", 2)
	if x, _ := scene.Actor("hero").Position(); x != 1 {
		t.Fatalf("duplicate input moved player to %d", x)
	}
}

func TestSceneSequencedMoveAcknowledgesRejectedMovement(t *testing.T) {
	scene := world.NewScene("sequenced-collision", time.Millisecond)
	scene.SetNavigationGrid(navigation.NewGridMap(2, 1, []navigation.Coord{{X: 1, Y: 0}}))
	scene.Enter(world.PlayerEntity("hero"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := scene.EnqueueSequencedMove("hero", 1, world.MoveCommand{DX: 1}); err != nil {
		t.Fatal(err)
	}
	waitForAcknowledgedSequence(t, scene, "hero", 1)
	if x, _ := scene.Actor("hero").Position(); x != 0 {
		t.Fatalf("blocked movement changed x to %d", x)
	}
}

func TestSceneRejectsNonUnitMovementWithoutNavigationGrid(t *testing.T) {
	scene := world.NewScene("unconfigured-navigation", time.Millisecond)
	scene.Enter(world.PlayerEntity("hero"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := scene.EnqueueSequencedMove("hero", 1, world.MoveCommand{DX: 8, DY: -3}); err != nil {
		t.Fatal(err)
	}
	waitForAcknowledgedSequence(t, scene, "hero", 1)
	if x, y := scene.Actor("hero").Position(); x != 0 || y != 0 {
		t.Fatalf("unconfigured map accepted teleport movement: (%d,%d)", x, y)
	}
}

func TestSceneSequencedMoveReturnsWhenCommandQueueIsFull(t *testing.T) {
	scene := world.NewScene("sequenced-backpressure", time.Hour)
	scene.Enter(world.PlayerEntity("hero"))
	for sequence := uint64(1); sequence <= 128; sequence++ {
		if err := scene.EnqueueSequencedMove("hero", sequence, world.MoveCommand{DX: 1}); err != nil {
			t.Fatalf("fill queue at sequence %d: %v", sequence, err)
		}
	}
	result := make(chan error, 1)
	go func() {
		result <- scene.EnqueueSequencedMove("hero", 129, world.MoveCommand{DX: 1})
	}()
	select {
	case err := <-result:
		if !errors.Is(err, world.ErrCommandQueueFull) {
			t.Fatalf("full queue error = %v", err)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("enqueue blocked while holding the queue lock")
	}
}

func TestSceneAllUnsequencedCommandsReturnBackpressure(t *testing.T) {
	tests := []struct {
		name    string
		enqueue func(*world.Scene) error
	}{
		{name: "move", enqueue: func(scene *world.Scene) error { return scene.EnqueueCommand("hero", world.MoveCommand{DX: 1}) }},
		{name: "attack", enqueue: func(scene *world.Scene) error {
			return scene.EnqueueAttack("hero", world.AttackCommand{TargetID: "slime", Damage: 1})
		}},
		{name: "skill", enqueue: func(scene *world.Scene) error {
			return scene.EnqueueSkill("hero", "slime", game.Skill{ID: "slash", Damage: 1})
		}},
		{name: "heal", enqueue: func(scene *world.Scene) error {
			return scene.EnqueueHeal("hero", world.HealCommand{TargetID: "hero", Amount: 1})
		}},
		{name: "shield", enqueue: func(scene *world.Scene) error {
			return scene.EnqueueShield("hero", world.ShieldCommand{TargetID: "hero", Amount: 1})
		}},
		{name: "revive", enqueue: func(scene *world.Scene) error { return scene.EnqueueRevive("hero") }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			scene := world.NewScene("backpressure-"+test.name, time.Hour)
			for index := 0; index < 128; index++ {
				if err := scene.EnqueueCommand("filler", world.MoveCommand{DX: 1}); err != nil {
					t.Fatalf("fill queue at %d: %v", index, err)
				}
			}
			if err := test.enqueue(scene); !errors.Is(err, world.ErrCommandQueueFull) {
				t.Fatalf("queue full error = %v", err)
			}
		})
	}
}

func waitForAcknowledgedSequence(t *testing.T, scene *world.Scene, actorID string, sequence uint64) {
	t.Helper()
	deadline := time.Now().Add(300 * time.Millisecond)
	for time.Now().Before(deadline) {
		if scene.AcknowledgedSequence(actorID) >= sequence {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("sequence %d was not acknowledged", sequence)
}

func TestSceneTicksAndTracksPlayers(t *testing.T) {
	scene := world.NewScene("scene-1", 20*time.Millisecond)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	scene.Enter(world.PlayerEntity("p1"))
	time.Sleep(60 * time.Millisecond)

	if scene.TickCount() == 0 {
		t.Fatalf("expected scene tick to advance")
	}
	if scene.PlayerCount() != 1 {
		t.Fatalf("expected one player in scene")
	}
}

func TestSceneClosesEventsOnContextCancel(t *testing.T) {
	scene := world.NewScene("scene-1", 20*time.Millisecond)

	ctx, cancel := context.WithCancel(context.Background())
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	cancel()

	select {
	case _, ok := <-scene.Events():
		if ok {
			t.Fatalf("expected scene events channel to close after context cancellation")
		}
	case <-time.After(200 * time.Millisecond):
		t.Fatalf("timed out waiting for scene events channel to close")
	}
}

func TestSceneRejectsDuplicateStart(t *testing.T) {
	scene := world.NewScene("scene-dup", 20*time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}
	if err := scene.Start(ctx); err == nil {
		t.Fatalf("expected duplicate start to be rejected")
	}
}

func TestSceneStartRejectsNonPositiveInterval(t *testing.T) {
	scene := world.NewScene("invalid-interval", 0)
	if err := scene.Start(context.Background()); err == nil {
		t.Fatal("expected invalid interval error")
	}
}

func TestWorldAndZoneIgnoreNilChildren(t *testing.T) {
	w := world.NewWorld()
	w.AddZone(nil)
	if len(w.Zones()) != 0 {
		t.Fatal("nil zone was added")
	}
	zone := world.NewZone("zone")
	zone.AddScene(nil)
	if len(zone.Scenes()) != 0 {
		t.Fatal("nil scene was added")
	}
}

type tickDriver struct {
	ticks atomic.Int64
}

func (d *tickDriver) Tick(*world.Scene) {
	d.ticks.Add(1)
}

func TestSceneRunsDriversOnTick(t *testing.T) {
	scene := world.NewScene("scene-driver", 10*time.Millisecond)
	driver := &tickDriver{}
	scene.AddDriver(driver)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	time.Sleep(40 * time.Millisecond)
	if driver.ticks.Load() == 0 {
		t.Fatalf("expected scene driver to be called on tick")
	}
}

func TestSceneEnterInitializesMonsterActorAndEmitsEvent(t *testing.T) {
	scene := world.NewScene("scene-monster", 10*time.Millisecond)

	actor := scene.Enter(world.NewMonster("slime-1", 7, 9, 35))
	if actor == nil {
		t.Fatalf("expected monster actor to be created")
	}
	if actor.ID() != "slime-1" {
		t.Fatalf("expected actor id slime-1, got %s", actor.ID())
	}
	if actor.Kind() != world.ActorKindMonster {
		t.Fatalf("expected monster kind, got %s", actor.Kind())
	}
	if actor.Health() != 35 {
		t.Fatalf("expected monster health 35, got %d", actor.Health())
	}
	if !actor.Alive() {
		t.Fatalf("expected spawned monster to be alive")
	}
	x, y := actor.Position()
	if x != 7 || y != 9 {
		t.Fatalf("expected monster position (7,9), got (%d,%d)", x, y)
	}

	select {
	case update := <-scene.Events():
		event, ok := update.Event.(world.ActorEnteredEvent)
		if !ok {
			t.Fatalf("expected entered event, got %T", update.Event)
		}
		if event.ActorID != "slime-1" {
			t.Fatalf("expected entered actor id slime-1, got %s", event.ActorID)
		}
		if event.Kind != world.ActorKindMonster {
			t.Fatalf("expected entered kind monster, got %s", event.Kind)
		}
	default:
		t.Fatalf("expected monster enter event")
	}
}

type chaseSpawnDriver struct {
	spawned atomic.Bool
}

func (d *chaseSpawnDriver) Tick(scene *world.Scene) {
	if !d.spawned.Load() {
		scene.Enter(world.NewMonster("slime-ai", 0, 0, 20))
		d.spawned.Store(true)
		return
	}

	monster := scene.Actor("slime-ai")
	if monster == nil || !monster.Alive() {
		return
	}

	target := scene.FindNearestActor("slime-ai", world.ActorKindPlayer, 10)
	if target == nil {
		return
	}

	mx, my := monster.Position()
	tx, ty := target.Position()
	dx, dy := 0, 0
	if tx > mx {
		dx = 1
	} else if tx < mx {
		dx = -1
	}
	if ty > my {
		dy = 1
	} else if ty < my {
		dy = -1
	}
	if dx != 0 || dy != 0 {
		scene.EnqueueCommand("slime-ai", world.MoveCommand{DX: dx, DY: dy})
	}
}

func TestSceneDriverCanSpawnAndChaseNearbyPlayer(t *testing.T) {
	scene := world.NewScene("scene-ai", 10*time.Millisecond)
	scene.AddDriver(&chaseSpawnDriver{})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	hunter := scene.EnterPlayer(player.NewContext("hunter"))
	hunter.Move(4, 0)

	time.Sleep(80 * time.Millisecond)

	monster := scene.Actor("slime-ai")
	if monster == nil {
		t.Fatalf("expected driver to spawn monster")
	}

	x, y := monster.Position()
	if x <= 0 || y != 0 {
		t.Fatalf("expected monster to chase player on x-axis, got (%d,%d)", x, y)
	}
}

type threatChaseDriver struct {
	monsterID   string
	maxDistance int
}

func (d *threatChaseDriver) Tick(scene *world.Scene) {
	monster := scene.Actor(d.monsterID)
	if monster == nil || !monster.Alive() {
		return
	}

	target := scene.FindHighestThreatActor(d.monsterID, world.ActorKindPlayer, d.maxDistance)
	if target == nil {
		return
	}

	mx, my := monster.Position()
	tx, ty := target.Position()
	dx, dy := 0, 0
	if tx > mx {
		dx = 1
	} else if tx < mx {
		dx = -1
	}
	if ty > my {
		dy = 1
	} else if ty < my {
		dy = -1
	}
	if dx != 0 || dy != 0 {
		scene.EnqueueCommand(d.monsterID, world.MoveCommand{DX: dx, DY: dy})
	}
}

func TestSceneFindHighestThreatActorPrefersThreatOverDistance(t *testing.T) {
	scene := world.NewScene("scene-threat-pick", 10*time.Millisecond)

	monster := scene.Enter(world.NewMonster("slime-threat-pick", 0, 0, 50))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}
	near := scene.EnterPlayer(player.NewContext("near-threat-player"))
	far := scene.EnterPlayer(player.NewContext("far-threat-player"))
	near.SetPosition(-1, 0)
	far.SetPosition(4, 0)

	scene.AddThreat("slime-threat-pick", "near-threat-player", 5)
	scene.AddThreat("slime-threat-pick", "far-threat-player", 12)

	target := scene.FindHighestThreatActor("slime-threat-pick", world.ActorKindPlayer, 10)
	if target == nil || target.ID() != "far-threat-player" {
		t.Fatalf("expected highest threat target far-threat-player, got %+v", target)
	}

	snapshot := scene.ThreatSnapshot("slime-threat-pick")
	if snapshot["near-threat-player"] != 5 || snapshot["far-threat-player"] != 12 {
		t.Fatalf("expected stable threat snapshot, got %+v", snapshot)
	}
}

func TestSceneDriverCanChaseHighestThreatPlayer(t *testing.T) {
	scene := world.NewScene("scene-threat-ai", 10*time.Millisecond)
	scene.AddDriver(&threatChaseDriver{monsterID: "slime-threat-ai", maxDistance: 10})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	near := scene.EnterPlayer(player.NewContext("near-threat-ai"))
	far := scene.EnterPlayer(player.NewContext("far-threat-ai"))
	near.SetPosition(-1, 0)
	far.SetPosition(4, 0)

	monster := scene.Enter(world.NewMonster("slime-threat-ai", 0, 0, 100))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}

	scene.EnqueueAttack("near-threat-ai", world.AttackCommand{
		TargetID: "slime-threat-ai",
		Damage:   5,
	})
	scene.EnqueueAttack("far-threat-ai", world.AttackCommand{
		TargetID: "slime-threat-ai",
		Damage:   15,
	})
	time.Sleep(80 * time.Millisecond)

	x, y := monster.Position()
	if x <= 0 || y != 0 {
		t.Fatalf("expected monster to chase higher threat player on positive x-axis, got (%d,%d)", x, y)
	}
}

func TestSceneSwarmSummaryRevisionAdvancesOnRegisterAndDamage(t *testing.T) {
	scene := world.NewScene("scene-swarm-revisions", 10*time.Millisecond)

	initial := scene.SwarmSyncRevisions("swarm-sync")
	if initial.Summary != 0 {
		t.Fatalf("expected zero summary revision before register, got %+v", initial)
	}

	group, err := swarm.NewGroup(swarm.Config{
		GroupID:      "swarm-sync",
		UnitCount:    2,
		UnitMaxHP:    10,
		AttackDamage: 3,
		TargetMode:   swarm.TargetModeNearestPlayer,
		SpawnPoints: []swarm.Point{
			{X: 1, Y: 2},
		},
	})
	if err != nil {
		t.Fatalf("new swarm group: %v", err)
	}

	if err := scene.RegisterSwarm(group); err != nil {
		t.Fatalf("register swarm: %v", err)
	}
	afterRegister := scene.SwarmSyncRevisions("swarm-sync")
	if afterRegister.Summary <= initial.Summary {
		t.Fatalf("expected summary revision to advance after register, before=%+v after=%+v", initial, afterRegister)
	}

	if _, err := scene.ApplySwarmDamage("swarm-sync", 4); err != nil {
		t.Fatalf("apply swarm damage: %v", err)
	}
	afterDamage := scene.SwarmSyncRevisions("swarm-sync")
	if afterDamage.Summary <= afterRegister.Summary {
		t.Fatalf("expected summary revision to advance after damage, before=%+v after=%+v", afterRegister, afterDamage)
	}
}

func TestScenePlayerInitialSpawnDoesNotCreateSyncDeltaBaseline(t *testing.T) {
	scene := world.NewScene("scene-player-initial-sync-baseline", 10*time.Millisecond)
	scene.SetPlayerSpawnPoints([]navigation.Coord{{X: 3, Y: 4}})

	actor := scene.EnterPlayer(player.NewContext("player-initial-baseline"))
	revs := actor.SyncRevisions()
	if revs.Position != 0 || revs.Spawn != 0 || revs.Health != 0 || revs.Protection != 0 || revs.Lifecycle != 0 {
		t.Fatalf("expected initial spawn allocation to keep zero revision baseline, got %+v", revs)
	}
	x, y := actor.Position()
	if x != 3 || y != 4 {
		t.Fatalf("expected actor to use configured spawn (3,4), got (%d,%d)", x, y)
	}
}

type fixedSkillResolver struct{}

func (fixedSkillResolver) Resolve(*world.Scene, world.CombatAction) (world.CombatResult, bool) {
	return world.CombatResult{
		Damage:          33,
		RemainingHealth: 67,
		Applied:         true,
	}, true
}

func TestSceneUsesCustomCombatResolverForSkillAttack(t *testing.T) {
	scene := world.NewScene("scene-skill", 10*time.Millisecond)
	scene.SetCombatResolver(fixedSkillResolver{})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	attacker := scene.EnterPlayer(player.NewContext("mage"))
	target := scene.Enter(world.NewMonster("boss-1", 0, 0, 100))
	if attacker == nil || target == nil {
		t.Fatalf("expected attacker and target actors")
	}

	scene.EnqueueAttack(attacker.ID(), world.AttackCommand{
		TargetID: "boss-1",
		Kind:     world.CombatActionSkill,
		SkillID:  "meteor",
		Damage:   5,
	})
	time.Sleep(40 * time.Millisecond)

	if health := target.Health(); health != 67 {
		t.Fatalf("expected custom resolver to set health 67, got %d", health)
	}

	events := drainSceneEvents(scene, 4)
	joined := strings.Join(events, "\n")
	if !strings.Contains(joined, "actor_attacked") || !strings.Contains(joined, "meteor") || !strings.Contains(joined, "skill") {
		t.Fatalf("expected skill attack event, got %s", joined)
	}
}

func TestSceneDeadActorCannotMoveUntilRevived(t *testing.T) {
	scene := world.NewScene("scene-revive-move", 10*time.Millisecond)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	actor := scene.EnterPlayer(player.NewContext("dead-runner"))
	actor.SetHealth(0)

	scene.EnqueueCommand(actor.ID(), world.MoveCommand{DX: 1})
	time.Sleep(40 * time.Millisecond)

	x, y := actor.Position()
	if x != 0 || y != 0 {
		t.Fatalf("expected dead actor not to move, got (%d,%d)", x, y)
	}

	scene.EnqueueRevive(actor.ID())
	time.Sleep(40 * time.Millisecond)

	scene.EnqueueCommand(actor.ID(), world.MoveCommand{DX: 1})
	time.Sleep(40 * time.Millisecond)

	x, y = actor.Position()
	if x != 1 || y != 0 {
		t.Fatalf("expected revived actor to move, got (%d,%d)", x, y)
	}
}

func TestSceneReviveResetsHealthPositionAndEmitsEvent(t *testing.T) {
	scene := world.NewScene("scene-revive-event", 10*time.Millisecond)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	actor := scene.Enter(world.NewMonster("revive-slime", 7, 9, 35))
	actor.Move(5, 4)
	actor.SetHealth(0)

	scene.EnqueueRevive(actor.ID())
	time.Sleep(40 * time.Millisecond)

	if !actor.Alive() {
		t.Fatalf("expected revived actor to be alive")
	}
	if actor.Health() != 35 {
		t.Fatalf("expected revived actor to restore max health, got %d", actor.Health())
	}
	x, y := actor.Position()
	if x != 7 || y != 9 {
		t.Fatalf("expected revived actor back to spawn (7,9), got (%d,%d)", x, y)
	}

	events := drainSceneEvents(scene, 8)
	joined := strings.Join(events, "\n")
	if !strings.Contains(joined, "actor_revived") {
		t.Fatalf("expected revive event, got %s", joined)
	}
}

func TestSceneSnapshotIncludesVersionAndActorState(t *testing.T) {
	scene := world.NewScene("scene-snapshot", 10*time.Millisecond)
	hero := scene.EnterPlayer(player.NewContext("snapshot-hero"))
	hero.Move(4, 6)
	hero.SetHealth(23)
	scene.Enter(world.NewMonster("snapshot-slime", 7, 9, 35))

	snapshot := scene.Snapshot()
	if snapshot.SceneID != "scene-snapshot" {
		t.Fatalf("expected scene id scene-snapshot, got %s", snapshot.SceneID)
	}
	if snapshot.Version < 2 {
		t.Fatalf("expected snapshot version to include emitted events, got %d", snapshot.Version)
	}
	if len(snapshot.Actors) != 2 {
		t.Fatalf("expected 2 actors in snapshot, got %d", len(snapshot.Actors))
	}

	var heroState *world.ActorSnapshot
	for i := range snapshot.Actors {
		actor := snapshot.Actors[i]
		if actor.ActorID == "snapshot-hero" {
			heroState = &actor
			break
		}
	}
	if heroState == nil {
		t.Fatalf("expected snapshot hero state")
	}
	if heroState.Health != 23 || !heroState.Alive {
		t.Fatalf("expected hero health 23 alive=true, got health=%d alive=%v", heroState.Health, heroState.Alive)
	}
	if heroState.X != 4 || heroState.Y != 6 {
		t.Fatalf("expected hero position (4,6), got (%d,%d)", heroState.X, heroState.Y)
	}
	if snapshot.Actors[0].ActorID != "snapshot-hero" || snapshot.Actors[1].ActorID != "snapshot-slime" {
		t.Fatalf("expected sorted actor ids, got %+v", snapshot.Actors)
	}
}

func TestSceneSnapshotIncludesRegisteredSwarms(t *testing.T) {
	scene := world.NewScene("scene-swarm-snapshot", 10*time.Millisecond)
	scene.Enter(world.NewMonster("snapshot-slime", 7, 9, 35))

	group, err := swarm.NewGroup(swarm.Config{
		GroupID:      "swarm-alpha",
		UnitCount:    2,
		UnitMaxHP:    10,
		AttackDamage: 3,
		TargetMode:   swarm.TargetModeNearestPlayer,
		SpawnPoints: []swarm.Point{
			{X: 1, Y: 1},
		},
	})
	if err != nil {
		t.Fatalf("new swarm group: %v", err)
	}

	if err := scene.RegisterSwarm(group); err != nil {
		t.Fatalf("register swarm: %v", err)
	}

	snapshot := scene.Snapshot()
	if len(snapshot.Actors) != 1 {
		t.Fatalf("expected 1 actor in snapshot, got %d", len(snapshot.Actors))
	}
	if len(snapshot.Swarms) != 1 {
		t.Fatalf("expected 1 swarm in snapshot, got %d", len(snapshot.Swarms))
	}
	if snapshot.Swarms[0].GroupID != "swarm-alpha" {
		t.Fatalf("expected swarm group id swarm-alpha, got %s", snapshot.Swarms[0].GroupID)
	}
}

func TestSceneRegisterSwarmRejectsDuplicateID(t *testing.T) {
	scene := world.NewScene("scene-swarm-duplicate", 10*time.Millisecond)

	first, err := swarm.NewGroup(swarm.Config{
		GroupID:      "swarm-duplicate",
		UnitCount:    1,
		UnitMaxHP:    10,
		AttackDamage: 3,
		TargetMode:   swarm.TargetModeNearestPlayer,
		SpawnPoints: []swarm.Point{
			{X: 0, Y: 0},
		},
	})
	if err != nil {
		t.Fatalf("new first swarm group: %v", err)
	}
	second, err := swarm.NewGroup(swarm.Config{
		GroupID:      "swarm-duplicate",
		UnitCount:    2,
		UnitMaxHP:    12,
		AttackDamage: 4,
		TargetMode:   swarm.TargetModeNearestPlayer,
		SpawnPoints: []swarm.Point{
			{X: 2, Y: 2},
		},
	})
	if err != nil {
		t.Fatalf("new second swarm group: %v", err)
	}

	if err := scene.RegisterSwarm(first); err != nil {
		t.Fatalf("register first swarm: %v", err)
	}
	if err := scene.RegisterSwarm(second); err == nil {
		t.Fatalf("expected duplicate swarm id to be rejected")
	}
}

func TestSceneRemoveSwarmRemovesSnapshot(t *testing.T) {
	scene := world.NewScene("scene-swarm-remove", 10*time.Millisecond)

	group, err := swarm.NewGroup(swarm.Config{
		GroupID:      "swarm-remove",
		UnitCount:    2,
		UnitMaxHP:    10,
		AttackDamage: 3,
		TargetMode:   swarm.TargetModeNearestPlayer,
		SpawnPoints: []swarm.Point{
			{X: 5, Y: 5},
		},
	})
	if err != nil {
		t.Fatalf("new swarm group: %v", err)
	}

	if err := scene.RegisterSwarm(group); err != nil {
		t.Fatalf("register swarm: %v", err)
	}
	scene.RemoveSwarm("swarm-remove")

	if _, ok := scene.SwarmSnapshot("swarm-remove"); ok {
		t.Fatalf("expected removed swarm snapshot to be absent")
	}

	snapshot := scene.Snapshot()
	if len(snapshot.Swarms) != 0 {
		t.Fatalf("expected no swarms in snapshot after removal, got %d", len(snapshot.Swarms))
	}
}

func TestSceneSnapshotSortsSwarmsByGroupID(t *testing.T) {
	scene := world.NewScene("scene-swarm-sort", 10*time.Millisecond)

	for _, cfg := range []swarm.Config{
		{
			GroupID:      "swarm-charlie",
			UnitCount:    1,
			UnitMaxHP:    10,
			AttackDamage: 3,
			TargetMode:   swarm.TargetModeNearestPlayer,
			SpawnPoints: []swarm.Point{
				{X: 3, Y: 3},
			},
		},
		{
			GroupID:      "swarm-alpha",
			UnitCount:    1,
			UnitMaxHP:    10,
			AttackDamage: 3,
			TargetMode:   swarm.TargetModeNearestPlayer,
			SpawnPoints: []swarm.Point{
				{X: 1, Y: 1},
			},
		},
		{
			GroupID:      "swarm-bravo",
			UnitCount:    1,
			UnitMaxHP:    10,
			AttackDamage: 3,
			TargetMode:   swarm.TargetModeNearestPlayer,
			SpawnPoints: []swarm.Point{
				{X: 2, Y: 2},
			},
		},
	} {
		group, err := swarm.NewGroup(cfg)
		if err != nil {
			t.Fatalf("new swarm group %s: %v", cfg.GroupID, err)
		}
		if err := scene.RegisterSwarm(group); err != nil {
			t.Fatalf("register swarm %s: %v", cfg.GroupID, err)
		}
	}

	snapshot := scene.Snapshot()
	if len(snapshot.Swarms) != 3 {
		t.Fatalf("expected 3 swarms in snapshot, got %d", len(snapshot.Swarms))
	}

	got := []string{
		snapshot.Swarms[0].GroupID,
		snapshot.Swarms[1].GroupID,
		snapshot.Swarms[2].GroupID,
	}
	want := []string{"swarm-alpha", "swarm-bravo", "swarm-charlie"}
	if fmt.Sprintf("%v", got) != fmt.Sprintf("%v", want) {
		t.Fatalf("expected sorted swarm ids %v, got %v", want, got)
	}
}

func TestSceneRegisterSwarmClonesSceneOwnedState(t *testing.T) {
	scene := world.NewScene("scene-swarm-owned", 10*time.Millisecond)

	group, err := swarm.NewGroup(swarm.Config{
		GroupID:      "swarm-owned",
		UnitCount:    2,
		UnitMaxHP:    10,
		AttackDamage: 3,
		TargetMode:   swarm.TargetModeNearestPlayer,
		SpawnPoints: []swarm.Point{
			{X: 4, Y: 4},
		},
	})
	if err != nil {
		t.Fatalf("new swarm group: %v", err)
	}

	if err := scene.RegisterSwarm(group); err != nil {
		t.Fatalf("register swarm: %v", err)
	}

	group.ApplyDamage(10)

	snapshot, ok := scene.SwarmSnapshot("swarm-owned")
	if !ok {
		t.Fatalf("expected swarm snapshot")
	}
	if snapshot.AliveCount != 2 {
		t.Fatalf("expected scene-owned swarm alive count 2, got %d", snapshot.AliveCount)
	}
	if snapshot.Units[0].HP != 10 || !snapshot.Units[0].Alive {
		t.Fatalf("expected first scene-owned unit to remain untouched, got %+v", snapshot.Units[0])
	}
}

func TestSceneRegisterSwarmAdvancesSnapshotVersion(t *testing.T) {
	scene := world.NewScene("scene-swarm-register-version", 10*time.Millisecond)
	before := scene.Snapshot().Version

	group, err := swarm.NewGroup(swarm.Config{
		GroupID:      "swarm-register-version",
		UnitCount:    1,
		UnitMaxHP:    10,
		AttackDamage: 3,
		TargetMode:   swarm.TargetModeNearestPlayer,
		SpawnPoints: []swarm.Point{
			{X: 6, Y: 6},
		},
	})
	if err != nil {
		t.Fatalf("new swarm group: %v", err)
	}

	if err := scene.RegisterSwarm(group); err != nil {
		t.Fatalf("register swarm: %v", err)
	}

	after := scene.Snapshot().Version
	if after <= before {
		t.Fatalf("expected snapshot version to advance after register, got before=%d after=%d", before, after)
	}
}

func TestSceneRemoveSwarmAdvancesSnapshotVersion(t *testing.T) {
	scene := world.NewScene("scene-swarm-remove-version", 10*time.Millisecond)

	group, err := swarm.NewGroup(swarm.Config{
		GroupID:      "swarm-remove-version",
		UnitCount:    1,
		UnitMaxHP:    10,
		AttackDamage: 3,
		TargetMode:   swarm.TargetModeNearestPlayer,
		SpawnPoints: []swarm.Point{
			{X: 7, Y: 7},
		},
	})
	if err != nil {
		t.Fatalf("new swarm group: %v", err)
	}

	if err := scene.RegisterSwarm(group); err != nil {
		t.Fatalf("register swarm: %v", err)
	}
	before := scene.Snapshot().Version

	scene.RemoveSwarm("swarm-remove-version")

	after := scene.Snapshot().Version
	if after <= before {
		t.Fatalf("expected snapshot version to advance after remove, got before=%d after=%d", before, after)
	}
}

func TestSceneRegisterSwarmRecentEventsAfterReturnsSwarmRegisteredEvent(t *testing.T) {
	scene := world.NewScene("scene-swarm-register-event", 10*time.Millisecond)
	before := scene.Snapshot().Version

	group, err := swarm.NewGroup(swarm.Config{
		GroupID:      "swarm-register-event",
		UnitCount:    1,
		UnitMaxHP:    10,
		AttackDamage: 3,
		TargetMode:   swarm.TargetModeNearestPlayer,
		SpawnPoints: []swarm.Point{
			{X: 8, Y: 8},
		},
	})
	if err != nil {
		t.Fatalf("new swarm group: %v", err)
	}

	if err := scene.RegisterSwarm(group); err != nil {
		t.Fatalf("register swarm: %v", err)
	}

	events, ok := scene.RecentEventsAfter(before, 10)
	if !ok {
		t.Fatalf("expected recent events coverage after register")
	}
	if len(events) != 1 {
		t.Fatalf("expected 1 recent event after register, got %d", len(events))
	}

	registered, ok := events[0].Event.(world.SwarmRegisteredEvent)
	if !ok {
		t.Fatalf("expected SwarmRegisteredEvent, got %T", events[0].Event)
	}
	if registered.GroupID != "swarm-register-event" {
		t.Fatalf("expected registered group id swarm-register-event, got %s", registered.GroupID)
	}
	if events[0].Version != scene.Snapshot().Version {
		t.Fatalf("expected register event version to match snapshot version, got event=%d snapshot=%d", events[0].Version, scene.Snapshot().Version)
	}
}

func TestSceneRemoveSwarmRecentEventsAfterReturnsSwarmRemovedEvent(t *testing.T) {
	scene := world.NewScene("scene-swarm-remove-event", 10*time.Millisecond)

	group, err := swarm.NewGroup(swarm.Config{
		GroupID:      "swarm-remove-event",
		UnitCount:    1,
		UnitMaxHP:    10,
		AttackDamage: 3,
		TargetMode:   swarm.TargetModeNearestPlayer,
		SpawnPoints: []swarm.Point{
			{X: 9, Y: 9},
		},
	})
	if err != nil {
		t.Fatalf("new swarm group: %v", err)
	}

	if err := scene.RegisterSwarm(group); err != nil {
		t.Fatalf("register swarm: %v", err)
	}
	before := scene.Snapshot().Version

	scene.RemoveSwarm("swarm-remove-event")

	events, ok := scene.RecentEventsAfter(before, 10)
	if !ok {
		t.Fatalf("expected recent events coverage after remove")
	}
	if len(events) != 1 {
		t.Fatalf("expected 1 recent event after remove, got %d", len(events))
	}

	removed, ok := events[0].Event.(world.SwarmRemovedEvent)
	if !ok {
		t.Fatalf("expected SwarmRemovedEvent, got %T", events[0].Event)
	}
	if removed.GroupID != "swarm-remove-event" {
		t.Fatalf("expected removed group id swarm-remove-event, got %s", removed.GroupID)
	}
	if events[0].Version != scene.Snapshot().Version {
		t.Fatalf("expected remove event version to match snapshot version, got event=%d snapshot=%d", events[0].Version, scene.Snapshot().Version)
	}
}

func TestSceneSwarmLifecycleVersionChangeHasReplayDelta(t *testing.T) {
	scene := world.NewScene("scene-swarm-replay-delta", 10*time.Millisecond)
	before := scene.Snapshot().Version

	group, err := swarm.NewGroup(swarm.Config{
		GroupID:      "swarm-replay-delta",
		UnitCount:    1,
		UnitMaxHP:    10,
		AttackDamage: 3,
		TargetMode:   swarm.TargetModeNearestPlayer,
		SpawnPoints: []swarm.Point{
			{X: 10, Y: 10},
		},
	})
	if err != nil {
		t.Fatalf("new swarm group: %v", err)
	}

	if err := scene.RegisterSwarm(group); err != nil {
		t.Fatalf("register swarm: %v", err)
	}
	afterRegister := scene.Snapshot().Version
	if afterRegister <= before {
		t.Fatalf("expected version advance after register, got before=%d after=%d", before, afterRegister)
	}

	registerEvents, ok := scene.RecentEventsAfter(before, 10)
	if !ok || len(registerEvents) == 0 {
		t.Fatalf("expected replay delta after register, got ok=%v len=%d", ok, len(registerEvents))
	}

	scene.RemoveSwarm("swarm-replay-delta")
	afterRemove := scene.Snapshot().Version
	if afterRemove <= afterRegister {
		t.Fatalf("expected version advance after remove, got register=%d remove=%d", afterRegister, afterRemove)
	}

	removeEvents, ok := scene.RecentEventsAfter(afterRegister, 10)
	if !ok || len(removeEvents) == 0 {
		t.Fatalf("expected replay delta after remove, got ok=%v len=%d", ok, len(removeEvents))
	}
}

func TestSceneEventsCarryIncreasingVersion(t *testing.T) {
	scene := world.NewScene("scene-version", 10*time.Millisecond)

	first := scene.EnterPlayer(player.NewContext("version-a"))
	if first == nil {
		t.Fatalf("expected first actor")
	}
	second := scene.EnterPlayer(player.NewContext("version-b"))
	if second == nil {
		t.Fatalf("expected second actor")
	}

	eventA := <-scene.Events()
	eventB := <-scene.Events()
	if eventA.Version == 0 || eventB.Version == 0 {
		t.Fatalf("expected non-zero event versions, got %d and %d", eventA.Version, eventB.Version)
	}
	if eventB.Version <= eventA.Version {
		t.Fatalf("expected increasing event version, got %d then %d", eventA.Version, eventB.Version)
	}
}

func TestSceneIgnoresQueuedAttackAgainstActorThatAlreadyLeft(t *testing.T) {
	scene := world.NewScene("scene-stale-attack", 10*time.Millisecond)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	attacker := scene.Enter(world.NewMonster("stale-attack-slime", 0, 0, 40))
	target := scene.EnterPlayer(player.NewContext("stale-attack-player"))
	if attacker == nil || target == nil {
		t.Fatalf("expected attacker and target actors")
	}

	scene.EnqueueAttack(attacker.ID(), world.AttackCommand{
		TargetID: target.ID(),
		Damage:   9,
	})
	scene.LeavePlayer(target.ID())

	deadline := time.Now().Add(200 * time.Millisecond)
	for time.Now().Before(deadline) {
		if scene.TickCount() > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if scene.TickCount() == 0 {
		t.Fatalf("expected scene to keep ticking after stale queued attack")
	}

	replacement := scene.EnterPlayer(player.NewContext("stale-attack-replacement"))
	if replacement == nil {
		t.Fatalf("expected replacement player to enter scene")
	}
	if scene.Actor("stale-attack-replacement") == nil {
		t.Fatalf("expected scene to remain usable after stale queued attack")
	}
}

func TestSceneRecordsEventWindowWithoutBlockingOnSlowEventConsumer(t *testing.T) {
	scene := world.NewScene("scene-slow-consumer", 10*time.Millisecond)
	scene.SetEventWindowSize(256)

	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 200; i++ {
			scene.Enter(world.PlayerEntity(fmt.Sprintf("slow-player-%03d", i)))
		}
	}()

	select {
	case <-done:
	case <-time.After(200 * time.Millisecond):
		t.Fatalf("expected scene state updates to complete even when event consumer is slow")
	}

	if scene.ActorCount() != 200 {
		t.Fatalf("expected 200 actors after slow-consumer burst, got %d", scene.ActorCount())
	}

	window := scene.EventWindowStatus()
	if window.StoredEvents != 200 {
		t.Fatalf("expected event window to keep 200 events, got %+v", window)
	}
	if window.NewestVersion != 200 {
		t.Fatalf("expected newest version 200, got %+v", window)
	}
	if window.DroppedEvents == 0 {
		t.Fatalf("expected slow-consumer protection to record dropped realtime events, got %+v", window)
	}
}

func TestSceneCanAttachNavigationGridWithoutBreakingTicks(t *testing.T) {
	scene := world.NewScene("scene-nav", 10*time.Millisecond)
	scene.SetNavigationGrid(navigation.NewGridMap(4, 4, []navigation.Coord{
		{X: 2, Y: 2},
	}))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	time.Sleep(40 * time.Millisecond)
	if scene.TickCount() == 0 {
		t.Fatalf("expected scene ticks to continue after navigation grid attach")
	}
	grid := scene.NavigationGrid()
	if !grid.Blocked(navigation.Coord{X: 2, Y: 2}) {
		t.Fatalf("expected blocked cell to be preserved")
	}
}

func TestSceneNavigationGridBlocksWallsAndAliveOccupants(t *testing.T) {
	scene := world.NewScene("scene-nav-block", 10*time.Millisecond)
	scene.SetNavigationGrid(navigation.NewGridMap(4, 4, []navigation.Coord{
		{X: 1, Y: 0},
	}))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	runner := scene.EnterPlayer(player.NewContext("runner"))
	blocker := scene.Enter(world.NewMonster("blocker", 0, 1, 20))
	if blocker == nil {
		t.Fatal("expected blocker monster")
	}

	scene.EnqueueCommand(runner.ID(), world.MoveCommand{DX: 1, DY: 0})
	time.Sleep(40 * time.Millisecond)

	x, y := runner.Position()
	if x != 0 || y != 0 {
		t.Fatalf("expected wall move to be blocked, got (%d,%d)", x, y)
	}

	scene.EnqueueCommand(runner.ID(), world.MoveCommand{DX: 0, DY: 1})
	time.Sleep(40 * time.Millisecond)

	x, y = runner.Position()
	if x != 0 || y != 0 {
		t.Fatalf("expected occupied move to be blocked, got (%d,%d)", x, y)
	}

	blocker.SetHealth(0)
	scene.EnqueueCommand(runner.ID(), world.MoveCommand{DX: 0, DY: 1})
	time.Sleep(40 * time.Millisecond)

	x, y = runner.Position()
	if x != 0 || y != 1 {
		t.Fatalf("expected dead occupant to stop blocking tile, got (%d,%d)", x, y)
	}
}

func TestSceneNavigationGridWithOccupancyCanExcludeActors(t *testing.T) {
	scene := world.NewScene("scene-nav-occupancy", 10*time.Millisecond)
	scene.SetNavigationGrid(navigation.NewGridMap(4, 4, nil))

	runner := scene.EnterPlayer(player.NewContext("runner"))
	runner.SetPosition(1, 1)
	blocker := scene.Enter(world.NewMonster("blocker", 2, 1, 20))
	if blocker == nil {
		t.Fatal("expected blocker monster")
	}

	grid := scene.NavigationGridWithOccupancy()
	if !grid.Blocked(navigation.Coord{X: 1, Y: 1}) {
		t.Fatal("expected runner position to be marked occupied")
	}
	if !grid.Blocked(navigation.Coord{X: 2, Y: 1}) {
		t.Fatal("expected blocker position to be marked occupied")
	}

	excluded := scene.NavigationGridWithOccupancy("runner")
	if excluded.Blocked(navigation.Coord{X: 1, Y: 1}) {
		t.Fatal("expected excluded runner tile to stay walkable")
	}
	if !excluded.Blocked(navigation.Coord{X: 2, Y: 1}) {
		t.Fatal("expected non-excluded occupant to remain blocked")
	}
}

func TestSceneEnterPlayerWithNavigationGridAllocatesDistinctFreeSpawnTile(t *testing.T) {
	scene := world.NewScene("scene-enter-spawn", 10*time.Millisecond)
	scene.SetNavigationGrid(navigation.NewGridMap(4, 4, nil))

	first := scene.EnterPlayer(player.NewContext("spawn-a"))
	second := scene.EnterPlayer(player.NewContext("spawn-b"))
	if first == nil || second == nil {
		t.Fatal("expected both players to enter scene")
	}

	fx, fy := first.Position()
	sx, sy := second.Position()
	if fx != 0 || fy != 0 {
		t.Fatalf("expected first player to keep default spawn (0,0), got (%d,%d)", fx, fy)
	}
	if sx == fx && sy == fy {
		t.Fatalf("expected second player to relocate away from occupied spawn, got (%d,%d)", sx, sy)
	}
	if !scene.NavigationGrid().InBounds(navigation.Coord{X: sx, Y: sy}) {
		t.Fatalf("expected relocated spawn to stay in navigation bounds, got (%d,%d)", sx, sy)
	}
	spawnX, spawnY := second.SpawnPosition()
	if spawnX != sx || spawnY != sy {
		t.Fatalf("expected relocated player spawn anchor to follow allocated tile, got spawn=(%d,%d) pos=(%d,%d)", spawnX, spawnY, sx, sy)
	}
}

func TestSceneEnterPlayerUsesConfiguredSpawnPoints(t *testing.T) {
	scene := world.NewScene("scene-configured-spawn", 10*time.Millisecond)
	scene.SetNavigationGrid(navigation.NewGridMap(6, 6, nil))
	scene.SetPlayerSpawnPoints([]navigation.Coord{
		{X: 2, Y: 2},
		{X: 3, Y: 2},
	})

	first := scene.EnterPlayer(player.NewContext("spawn-config-a"))
	second := scene.EnterPlayer(player.NewContext("spawn-config-b"))
	if first == nil || second == nil {
		t.Fatal("expected both players to enter scene")
	}

	if x, y := first.Position(); x != 2 || y != 2 {
		t.Fatalf("expected first player to use first configured spawn point, got (%d,%d)", x, y)
	}
	if x, y := second.Position(); x != 3 || y != 2 {
		t.Fatalf("expected second player to use second configured spawn point, got (%d,%d)", x, y)
	}
	if x, y := second.SpawnPosition(); x != 3 || y != 2 {
		t.Fatalf("expected second player spawn anchor to track configured spawn point, got (%d,%d)", x, y)
	}
}

func TestNavigationChaseDriverRoutesAroundBlockedTile(t *testing.T) {
	scene := world.NewScene("scene-nav-chase", 10*time.Millisecond)
	scene.SetNavigationGrid(navigation.NewGridMap(4, 4, []navigation.Coord{
		{X: 1, Y: 0},
	}))
	scene.AddDriver(world.NewNavigationChaseDriver(world.NavigationChaseDriverConfig{
		OwnerKind:   world.ActorKindMonster,
		TargetKind:  world.ActorKindPlayer,
		MaxDistance: 10,
	}))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	monster := scene.Enter(world.NewMonster("nav-chase-slime", 0, 0, 30))
	target := scene.EnterPlayer(player.NewContext("nav-chase-target"))
	if monster == nil || target == nil {
		t.Fatal("expected monster and target")
	}
	target.SetPosition(2, 0)

	time.Sleep(140 * time.Millisecond)

	x, y := monster.Position()
	if x == 0 && y == 0 {
		t.Fatalf("expected chase driver to move monster around wall, got (%d,%d)", x, y)
	}
	if x == 1 && y == 0 {
		t.Fatalf("expected wall at (1,0) to block direct chase, got (%d,%d)", x, y)
	}
}

func TestNavigationChaseDriverDisengagesAndReturnsToSpawnAfterLeash(t *testing.T) {
	scene := world.NewScene("scene-nav-disengage", 10*time.Millisecond)
	scene.SetNavigationGrid(navigation.NewGridMap(8, 4, nil))
	scene.AddDriver(world.NewNavigationChaseDriver(world.NavigationChaseDriverConfig{
		OwnerKind:              world.ActorKindMonster,
		TargetKind:             world.ActorKindPlayer,
		MaxDistance:            12,
		LeashDistance:          2,
		ReturnToSpawn:          true,
		ClearThreatOnDisengage: true,
	}))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	monster := scene.Enter(world.NewMonster("nav-disengage-slime", 1, 1, 30))
	target := scene.EnterPlayer(player.NewContext("nav-disengage-target"))
	if monster == nil || target == nil {
		t.Fatal("expected monster and target")
	}
	target.SetPosition(2, 1)
	scene.AddThreat(monster.ID(), target.ID(), 10)

	time.Sleep(80 * time.Millisecond)
	target.SetPosition(6, 1)

	time.Sleep(220 * time.Millisecond)

	x, y := monster.Position()
	if x != 1 || y != 1 {
		t.Fatalf("expected monster to return to spawn (1,1), got (%d,%d)", x, y)
	}
	if threat := scene.ThreatSnapshot(monster.ID()); len(threat) != 0 {
		t.Fatalf("expected disengage to clear threat table, got %+v", threat)
	}
}

func TestSceneApplySwarmDamageUpdatesSceneOwnedState(t *testing.T) {
	scene := world.NewScene("scene-swarm-damage", 10*time.Millisecond)

	group, err := swarm.NewGroup(swarm.Config{
		GroupID:      "swarm-damage",
		UnitCount:    3,
		UnitMaxHP:    10,
		AttackDamage: 6,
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
	if err := scene.RegisterSwarm(group); err != nil {
		t.Fatalf("register swarm: %v", err)
	}

	result, err := scene.ApplySwarmDamage("swarm-damage", 21)
	if err != nil {
		t.Fatalf("apply swarm damage: %v", err)
	}
	if result.Killed != 2 {
		t.Fatalf("expected killed 2, got %d", result.Killed)
	}
	if result.RemainingAlive != 1 {
		t.Fatalf("expected remaining alive 1, got %d", result.RemainingAlive)
	}

	snapshot, ok := scene.SwarmSnapshot("swarm-damage")
	if !ok {
		t.Fatalf("expected swarm snapshot")
	}
	if snapshot.AliveCount != 1 {
		t.Fatalf("expected alive count 1, got %d", snapshot.AliveCount)
	}
	if len(snapshot.Units) != 3 {
		t.Fatalf("expected 3 units, got %d", len(snapshot.Units))
	}
	if snapshot.Units[0].Alive || snapshot.Units[0].HP != 0 {
		t.Fatalf("expected unit 0 dead, got %+v", snapshot.Units[0])
	}
	if snapshot.Units[1].Alive || snapshot.Units[1].HP != 0 {
		t.Fatalf("expected unit 1 dead, got %+v", snapshot.Units[1])
	}
	if !snapshot.Units[2].Alive || snapshot.Units[2].HP != 9 {
		t.Fatalf("expected unit 2 alive with 9 hp, got %+v", snapshot.Units[2])
	}
}

func TestSceneApplySwarmDamageRecentEventsAfterReturnsSwarmDamagedEvent(t *testing.T) {
	scene := world.NewScene("scene-swarm-damage-event", 10*time.Millisecond)

	group, err := swarm.NewGroup(swarm.Config{
		GroupID:      "swarm-damage-event",
		UnitCount:    3,
		UnitMaxHP:    10,
		AttackDamage: 6,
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
	if err := scene.RegisterSwarm(group); err != nil {
		t.Fatalf("register swarm: %v", err)
	}

	before := scene.Snapshot().Version
	result, err := scene.ApplySwarmDamage("swarm-damage-event", 21)
	if err != nil {
		t.Fatalf("apply swarm damage: %v", err)
	}
	if result.Killed != 2 || result.RemainingAlive != 1 {
		t.Fatalf("unexpected damage result: %+v", result)
	}

	events, ok := scene.RecentEventsAfter(before, 10)
	if !ok {
		t.Fatalf("expected recent events coverage after swarm damage")
	}
	if len(events) != 1 {
		t.Fatalf("expected 1 recent event after swarm damage, got %d", len(events))
	}

	damaged, ok := events[0].Event.(world.SwarmDamagedEvent)
	if !ok {
		t.Fatalf("expected SwarmDamagedEvent, got %T", events[0].Event)
	}
	if damaged.GroupID != "swarm-damage-event" {
		t.Fatalf("expected damaged group id swarm-damage-event, got %s", damaged.GroupID)
	}
	if damaged.State.GroupID != "swarm-damage-event" || damaged.State.AliveCount != 1 {
		t.Fatalf("expected damaged state to carry latest authoritative snapshot, got %+v", damaged.State)
	}
	if events[0].Version != scene.Snapshot().Version {
		t.Fatalf("expected damage event version to match snapshot version, got event=%d snapshot=%d", events[0].Version, scene.Snapshot().Version)
	}
}

func TestSceneCanObserveSwarmEventsUsesAOIAnchor(t *testing.T) {
	scene := world.NewScene("scene-swarm-aoi", 10*time.Millisecond)
	scene.SetAOIRadius(4)

	near := scene.EnterPlayer(player.NewContext("swarm-aoi-near"))
	far := scene.EnterPlayer(player.NewContext("swarm-aoi-far"))
	near.SetPosition(1, 0)
	far.SetPosition(20, 0)

	group, err := swarm.NewGroup(swarm.Config{
		GroupID:      "swarm-aoi-group",
		UnitCount:    1,
		UnitMaxHP:    10,
		AttackDamage: 3,
		TargetMode:   swarm.TargetModeNearestPlayer,
		Behavior: swarm.BehaviorConfig{
			AcquireRadius:       10,
			AttackRadius:        2,
			AttackIntervalTicks: 1,
		},
		SpawnPoints: []swarm.Point{{X: 0, Y: 0}},
	})
	if err != nil {
		t.Fatalf("new swarm group: %v", err)
	}
	if err := scene.RegisterSwarm(group); err != nil {
		t.Fatalf("register swarm: %v", err)
	}

	assertObservation := func(name string, event world.Event) {
		t.Helper()
		if !scene.CanObserve("swarm-aoi-near", event) {
			t.Fatalf("expected near player to observe %s", name)
		}
		if scene.CanObserve("swarm-aoi-far", event) {
			t.Fatalf("expected far player not to observe %s", name)
		}
	}

	assertObservation("swarm_registered", world.SwarmRegisteredEvent{
		GroupID: "swarm-aoi-group",
	})

	snapshot, ok := scene.SwarmSnapshot("swarm-aoi-group")
	if !ok {
		t.Fatalf("expected swarm snapshot")
	}
	assertObservation("swarm_behavior_updated", world.SwarmBehaviorUpdatedEvent{
		GroupID: "swarm-aoi-group",
		State:   snapshot.BehaviorState,
	})
	assertObservation("swarm_damaged", world.SwarmDamagedEvent{
		GroupID: "swarm-aoi-group",
		State:   snapshot,
	})

	beforeRemove := scene.SyncVersion()
	scene.RemoveSwarm("swarm-aoi-group")
	events, ok := scene.RecentEventsAfter(beforeRemove, 10)
	if !ok || len(events) != 1 {
		t.Fatalf("expected 1 remove event after swarm removal, got ok=%v len=%d", ok, len(events))
	}
	removed, ok := events[0].Event.(world.SwarmRemovedEvent)
	if !ok {
		t.Fatalf("expected SwarmRemovedEvent, got %T", events[0].Event)
	}
	assertObservation("swarm_removed", removed)
}

func drainSceneEvents(scene *world.Scene, max int) []string {
	events := make([]string, 0, max)
	for i := 0; i < max; i++ {
		select {
		case update := <-scene.Events():
			events = append(events, update.Event.EventType())
			if attacked, ok := update.Event.(world.ActorAttackedEvent); ok {
				events = append(events, attacked.SkillID)
				events = append(events, string(attacked.Kind))
			}
		default:
			return events
		}
	}
	return events
}
