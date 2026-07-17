package world_test

import (
	"context"
	"testing"
	"time"

	"github.com/QTTQ/nano-master/game"
	"github.com/QTTQ/nano-master/player"
	"github.com/QTTQ/nano-master/world"
)

func TestNewMonsterFromContentUsesConfiguredStatsAndPosition(t *testing.T) {
	monster, err := world.NewMonsterFromContent(game.Monster{ID: "slime", MaxHP: 20, SpawnX: 3, SpawnY: 4})
	if err != nil {
		t.Fatalf("new monster from content: %v", err)
	}
	if monster.ID() != "slime" || monster.MaxHealth() != 20 {
		t.Fatalf("unexpected monster: %#v", monster)
	}
}

func TestNewAttackCommandFromContentUsesSkillDamage(t *testing.T) {
	command, err := world.NewAttackCommandFromContent("target", game.Skill{ID: "slash", Damage: 12})
	if err != nil {
		t.Fatalf("new attack command: %v", err)
	}
	if command.SkillID != "slash" || command.Damage != 12 {
		t.Fatalf("unexpected command: %#v", command)
	}
}

func TestSceneTracksActorsNotRawPlayers(t *testing.T) {
	scene := world.NewScene("scene-actors", 20*time.Millisecond)
	ctx := player.NewContext("player-42")

	actor := scene.EnterPlayer(ctx)

	if actor.PlayerID() != "player-42" {
		t.Fatalf("expected actor to carry player id")
	}
	if scene.ActorCount() != 1 {
		t.Fatalf("expected one actor in scene")
	}
	if scene.PlayerCount() != 1 {
		t.Fatalf("expected scene player count to reflect actors")
	}
	if scene.TickInterval() != 20*time.Millisecond {
		t.Fatalf("expected scene tick interval to be preserved")
	}
}

func TestSceneProcessesMoveCommandsOnTick(t *testing.T) {
	scene := world.NewScene("scene-move", 10*time.Millisecond)
	playerCtx := player.NewContext("player-move")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	actor := scene.EnterPlayer(playerCtx)
	if err := scene.EnqueueCommand(actor.PlayerID(), world.MoveCommand{DX: 1}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(40 * time.Millisecond)

	x, y := actor.Position()
	if x != 1 || y != 0 {
		t.Fatalf("expected actor position to update to (1,0), got (%d,%d)", x, y)
	}
}

func TestSceneActorSyncRevisionsAdvanceOnPositionAndHealthChange(t *testing.T) {
	scene := world.NewScene("scene-actor-revisions", 10*time.Millisecond)
	actor := scene.EnterPlayer(player.NewContext("player-sync"))

	initial := actor.SyncRevisions()
	if initial.Position != 0 || initial.Health != 0 || initial.Spawn != 0 || initial.Protection != 0 || initial.Lifecycle != 0 {
		t.Fatalf("expected zero revisions on new actor, got %+v", initial)
	}

	actor.Move(2, -1)
	afterMove := actor.SyncRevisions()
	if afterMove.Position <= initial.Position {
		t.Fatalf("expected position revision to advance after move, before=%+v after=%+v", initial, afterMove)
	}
	if afterMove.Health != initial.Health {
		t.Fatalf("expected health revision unchanged after move, before=%+v after=%+v", initial, afterMove)
	}

	actor.SetHealth(42)
	afterHealth := actor.SyncRevisions()
	if afterHealth.Health <= afterMove.Health {
		t.Fatalf("expected health revision to advance after set health, before=%+v after=%+v", afterMove, afterHealth)
	}
	if afterHealth.Position != afterMove.Position {
		t.Fatalf("expected position revision unchanged after health change, before=%+v after=%+v", afterMove, afterHealth)
	}
}

func TestSceneActorApplyHealingNoopDoesNotAdvanceHealthRevision(t *testing.T) {
	scene := world.NewScene("scene-actor-heal-noop", 10*time.Millisecond)
	actor := scene.EnterPlayer(player.NewContext("player-heal-noop"))

	actor.SetHealth(actor.MaxHealth())
	before := actor.SyncRevisions()
	afterHP := actor.ApplyHealing(10)
	after := actor.SyncRevisions()

	if afterHP != actor.MaxHealth() {
		t.Fatalf("expected overheal to stay capped at max hp, got %d want %d", afterHP, actor.MaxHealth())
	}
	if after.Health != before.Health {
		t.Fatalf("expected no-op healing not to advance revision, before=%+v after=%+v", before, after)
	}
}
