package world

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/QTTQ/nano-masterai/player"
	"github.com/QTTQ/nano-masterai/world/swarm"
)

func TestSwarmCombatDriverSelectsNearestPlayerAndAppliesDamage(t *testing.T) {
	scene := NewScene("scene-swarm-combat-nearest", 10*time.Millisecond)
	driver := NewSwarmCombatDriver()

	near := scene.EnterPlayer(player.NewContext("swarm-near"))
	far := scene.EnterPlayer(player.NewContext("swarm-far"))
	near.SetPosition(1, 0)
	far.SetPosition(4, 0)

	group := mustNewSwarmCombatTestGroup(t, swarm.Config{
		GroupID:      "swarm-combat-nearest",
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
	if err := scene.RegisterSwarm(group); err != nil {
		t.Fatalf("register swarm: %v", err)
	}

	scene.ticks.Store(0)
	driver.Tick(scene)

	if got := near.Health(); got != 93 {
		t.Fatalf("expected nearest player health 93, got %d", got)
	}
	if got := far.Health(); got != 100 {
		t.Fatalf("expected far player health 100, got %d", got)
	}

	snapshot, ok := scene.SwarmSnapshot("swarm-combat-nearest")
	if !ok {
		t.Fatalf("expected swarm snapshot")
	}
	if snapshot.BehaviorState.CurrentTargetID != "swarm-near" {
		t.Fatalf("expected current target swarm-near, got %s", snapshot.BehaviorState.CurrentTargetID)
	}
	if !snapshot.BehaviorState.InCombat {
		t.Fatalf("expected swarm to enter combat")
	}
}

func TestSwarmCombatDriverKeepsCurrentTargetWhileStillValid(t *testing.T) {
	scene := NewScene("scene-swarm-combat-keep", 10*time.Millisecond)
	driver := NewSwarmCombatDriver()

	first := scene.EnterPlayer(player.NewContext("swarm-first"))
	second := scene.EnterPlayer(player.NewContext("swarm-second"))
	first.SetPosition(2, 0)
	second.SetPosition(9, 0)

	group := mustNewSwarmCombatTestGroup(t, swarm.Config{
		GroupID:      "swarm-combat-keep",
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
	if err := scene.RegisterSwarm(group); err != nil {
		t.Fatalf("register swarm: %v", err)
	}

	scene.ticks.Store(0)
	driver.Tick(scene)

	second.SetPosition(1, 0)

	scene.ticks.Store(1)
	driver.Tick(scene)

	snapshot, ok := scene.SwarmSnapshot("swarm-combat-keep")
	if !ok {
		t.Fatalf("expected swarm snapshot")
	}
	if snapshot.BehaviorState.CurrentTargetID != "swarm-first" {
		t.Fatalf("expected current target swarm-first, got %s", snapshot.BehaviorState.CurrentTargetID)
	}
	if got := first.Health(); got != 100 {
		t.Fatalf("expected zero-damage swarm not to hurt first target, got health %d", got)
	}
	if got := second.Health(); got != 100 {
		t.Fatalf("expected zero-damage swarm not to hurt second target, got health %d", got)
	}
}

func TestSwarmCombatDriverSwitchesTargetWhenCurrentTargetInvalid(t *testing.T) {
	scene := NewScene("scene-swarm-combat-switch", 10*time.Millisecond)
	driver := NewSwarmCombatDriver()

	first := scene.EnterPlayer(player.NewContext("swarm-first-switch"))
	second := scene.EnterPlayer(player.NewContext("swarm-second-switch"))
	first.SetPosition(2, 0)
	second.SetPosition(3, 0)

	group := mustNewSwarmCombatTestGroup(t, swarm.Config{
		GroupID:      "swarm-combat-switch",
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
	if err := scene.RegisterSwarm(group); err != nil {
		t.Fatalf("register swarm: %v", err)
	}

	scene.ticks.Store(0)
	driver.Tick(scene)

	first.SetHealth(0)

	scene.ticks.Store(1)
	driver.Tick(scene)

	snapshot, ok := scene.SwarmSnapshot("swarm-combat-switch")
	if !ok {
		t.Fatalf("expected swarm snapshot")
	}
	if snapshot.BehaviorState.CurrentTargetID != "swarm-second-switch" {
		t.Fatalf("expected current target swarm-second-switch, got %s", snapshot.BehaviorState.CurrentTargetID)
	}
}

func TestSwarmCombatDriverConsumesAttackAndWaitsForCooldown(t *testing.T) {
	scene := NewScene("scene-swarm-combat-cooldown", 10*time.Millisecond)
	driver := NewSwarmCombatDriver()

	target := scene.EnterPlayer(player.NewContext("swarm-cooldown-target"))
	target.SetPosition(1, 0)

	group := mustNewSwarmCombatTestGroup(t, swarm.Config{
		GroupID:      "swarm-combat-cooldown",
		UnitCount:    1,
		UnitMaxHP:    10,
		AttackDamage: 5,
		TargetMode:   swarm.TargetModeNearestPlayer,
		Behavior: swarm.BehaviorConfig{
			AcquireRadius:       10,
			AttackRadius:        2,
			AttackIntervalTicks: 2,
		},
		SpawnPoints: []swarm.Point{{X: 0, Y: 0}},
	})
	if err := scene.RegisterSwarm(group); err != nil {
		t.Fatalf("register swarm: %v", err)
	}

	scene.ticks.Store(0)
	driver.Tick(scene)
	if got := target.Health(); got != 100 {
		t.Fatalf("expected health 100 before cooldown expires, got %d", got)
	}

	scene.ticks.Store(1)
	driver.Tick(scene)
	if got := target.Health(); got != 100 {
		t.Fatalf("expected health 100 at tick 1, got %d", got)
	}

	scene.ticks.Store(2)
	driver.Tick(scene)
	if got := target.Health(); got != 95 {
		t.Fatalf("expected health 95 after first hit, got %d", got)
	}

	scene.ticks.Store(3)
	driver.Tick(scene)
	if got := target.Health(); got != 95 {
		t.Fatalf("expected health 95 during cooldown, got %d", got)
	}

	beforeSecondHit := scene.SyncVersion()
	scene.ticks.Store(4)
	driver.Tick(scene)
	if got := target.Health(); got != 90 {
		t.Fatalf("expected health 90 after cooldown refresh, got %d", got)
	}

	snapshot, ok := scene.SwarmSnapshot("swarm-combat-cooldown")
	if !ok {
		t.Fatalf("expected swarm snapshot")
	}
	if snapshot.BehaviorState.NextAttackTick != 6 {
		t.Fatalf("expected next attack tick 6 after second consume, got %d", snapshot.BehaviorState.NextAttackTick)
	}
	if snapshot.BehaviorState.AttackReady {
		t.Fatalf("expected attack ready to be false immediately after consume")
	}

	events, ok := scene.RecentEventsAfter(beforeSecondHit, 10)
	if !ok {
		t.Fatalf("expected recent events coverage after second hit")
	}
	var lastBehaviorEvent SwarmBehaviorUpdatedEvent
	foundBehaviorEvent := false
	for _, update := range events {
		event, cast := update.Event.(SwarmBehaviorUpdatedEvent)
		if !cast {
			continue
		}
		if event.GroupID != "swarm-combat-cooldown" {
			continue
		}
		foundBehaviorEvent = true
		lastBehaviorEvent = event
	}
	if !foundBehaviorEvent {
		t.Fatalf("expected cooldown consume to emit behavior update event")
	}
	if lastBehaviorEvent.State != snapshot.BehaviorState {
		t.Fatalf("expected cooldown behavior state %+v, got %+v", snapshot.BehaviorState, lastBehaviorEvent.State)
	}
}

func TestSwarmCombatDriverUsesSwarmAttackerContext(t *testing.T) {
	scene := NewScene("scene-swarm-combat-attacker", 10*time.Millisecond)
	driver := NewSwarmCombatDriver()

	target := scene.EnterPlayer(player.NewContext("swarm-attacker-target"))
	target.SetPosition(1, 0)

	recorder := &combatResolverRecorder{}
	scene.SetCombatResolver(recorder)

	group := mustNewSwarmCombatTestGroup(t, swarm.Config{
		GroupID:      "swarm-attacker",
		UnitCount:    1,
		UnitMaxHP:    10,
		AttackDamage: 6,
		TargetMode:   swarm.TargetModeNearestPlayer,
		Behavior: swarm.BehaviorConfig{
			AcquireRadius:       10,
			AttackRadius:        2,
			AttackIntervalTicks: 0,
		},
		SpawnPoints: []swarm.Point{{X: 0, Y: 0}},
	})
	if err := scene.RegisterSwarm(group); err != nil {
		t.Fatalf("register swarm: %v", err)
	}

	scene.ticks.Store(0)
	driver.Tick(scene)

	if len(recorder.actions) != 1 {
		t.Fatalf("expected 1 combat action, got %d", len(recorder.actions))
	}
	action := recorder.actions[0]
	if action.AttackerID != "swarm-attacker" {
		t.Fatalf("expected attacker id swarm-attacker, got %s", action.AttackerID)
	}
	if action.Attacker == nil {
		t.Fatalf("expected attacker context")
	}
	if action.Attacker.ID() != "swarm-attacker" {
		t.Fatalf("expected attacker actor id swarm-attacker, got %s", action.Attacker.ID())
	}
	if action.Attacker.Kind() != ActorKindMonster {
		t.Fatalf("expected attacker kind monster, got %s", action.Attacker.Kind())
	}

	events, ok := scene.RecentEventsAfter(0, 10)
	if !ok {
		t.Fatalf("expected recent events coverage")
	}
	var attacked ActorAttackedEvent
	found := false
	for _, update := range events {
		event, cast := update.Event.(ActorAttackedEvent)
		if !cast {
			continue
		}
		attacked = event
		found = true
		break
	}
	if !found {
		t.Fatalf("expected attacked event in recent events")
	}
	if attacked.AttackerID != "swarm-attacker" {
		t.Fatalf("expected attacked event attacker id swarm-attacker, got %s", attacked.AttackerID)
	}
	if attacked.AttackerKind != ActorKindMonster {
		t.Fatalf("expected attacked event attacker kind monster, got %s", attacked.AttackerKind)
	}
}

func TestSwarmCombatDriverBehaviorChangeAdvancesVersionWithoutDamage(t *testing.T) {
	scene := NewScene("scene-swarm-combat-behavior-version", 10*time.Millisecond)
	driver := NewSwarmCombatDriver()

	target := scene.EnterPlayer(player.NewContext("swarm-behavior-target"))
	target.SetPosition(2, 0)

	group := mustNewSwarmCombatTestGroup(t, swarm.Config{
		GroupID:      "swarm-behavior-version",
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
	if err := scene.RegisterSwarm(group); err != nil {
		t.Fatalf("register swarm: %v", err)
	}

	before := scene.SyncVersion()
	scene.ticks.Store(0)
	driver.Tick(scene)

	after := scene.SyncVersion()
	if after <= before {
		t.Fatalf("expected version to advance on behavior-only change, before=%d after=%d", before, after)
	}

	events, ok := scene.RecentEventsAfter(before, 10)
	if !ok {
		t.Fatalf("expected recent events coverage after behavior update")
	}
	if len(events) == 0 {
		t.Fatalf("expected behavior update event after version %d", before)
	}
	last := events[len(events)-1]
	behaviorEvent, ok := last.Event.(SwarmBehaviorUpdatedEvent)
	if !ok {
		t.Fatalf("expected SwarmBehaviorUpdatedEvent, got %T", last.Event)
	}
	if behaviorEvent.GroupID != "swarm-behavior-version" {
		t.Fatalf("expected behavior event group id swarm-behavior-version, got %s", behaviorEvent.GroupID)
	}
	if behaviorEvent.State.CurrentTargetID != "swarm-behavior-target" {
		t.Fatalf("expected behavior event target swarm-behavior-target, got %s", behaviorEvent.State.CurrentTargetID)
	}

	snapshot, ok := scene.SwarmSnapshot("swarm-behavior-version")
	if !ok {
		t.Fatalf("expected swarm snapshot")
	}
	if snapshot.BehaviorState != behaviorEvent.State {
		t.Fatalf("expected snapshot behavior state %+v, got %+v", behaviorEvent.State, snapshot.BehaviorState)
	}
}

func TestSwarmCombatDriverProcessesSwarmsInSortedOrder(t *testing.T) {
	scene := NewScene("scene-swarm-combat-order", 10*time.Millisecond)
	driver := NewSwarmCombatDriver()

	target := scene.EnterPlayer(player.NewContext("swarm-order-target"))
	target.SetPosition(2, 0)

	for _, cfg := range []swarm.Config{
		{
			GroupID:      "swarm-charlie",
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
		},
		{
			GroupID:      "swarm-alpha",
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
		},
		{
			GroupID:      "swarm-bravo",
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
		},
	} {
		group := mustNewSwarmCombatTestGroup(t, cfg)
		if err := scene.RegisterSwarm(group); err != nil {
			t.Fatalf("register swarm %s: %v", cfg.GroupID, err)
		}
	}

	before := scene.SyncVersion()
	scene.ticks.Store(0)
	driver.Tick(scene)

	events, ok := scene.RecentEventsAfter(before, 10)
	if !ok {
		t.Fatalf("expected recent events coverage after sorted processing")
	}

	got := make([]string, 0, 3)
	for _, update := range events {
		event, ok := update.Event.(SwarmBehaviorUpdatedEvent)
		if !ok {
			continue
		}
		got = append(got, event.GroupID)
	}
	want := []string{"swarm-alpha", "swarm-bravo", "swarm-charlie"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("expected sorted swarm behavior order %v, got %v", want, got)
	}
}

func TestSceneSwarmCombatDriverRunsOnStartTick(t *testing.T) {
	scene := NewScene("scene-swarm-combat-start", 10*time.Millisecond)
	scene.AddDriver(NewSwarmCombatDriver())

	target := scene.EnterPlayer(player.NewContext("swarm-start-target"))
	target.SetPosition(1, 0)

	group := mustNewSwarmCombatTestGroup(t, swarm.Config{
		GroupID:      "swarm-start",
		UnitCount:    1,
		UnitMaxHP:    10,
		AttackDamage: 9,
		TargetMode:   swarm.TargetModeNearestPlayer,
		Behavior: swarm.BehaviorConfig{
			AcquireRadius:       10,
			AttackRadius:        2,
			AttackIntervalTicks: 0,
		},
		SpawnPoints: []swarm.Point{{X: 0, Y: 0}},
	})
	if err := scene.RegisterSwarm(group); err != nil {
		t.Fatalf("register swarm: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	deadline := time.Now().Add(300 * time.Millisecond)
	for time.Now().Before(deadline) {
		if target.Health() < 100 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if got := target.Health(); got >= 100 {
		t.Fatalf("expected start-driven swarm attack to reduce health, got %d", got)
	}

	snapshot, ok := scene.SwarmSnapshot("swarm-start")
	if !ok {
		t.Fatalf("expected swarm snapshot")
	}
	if snapshot.BehaviorState.CurrentTargetID != "swarm-start-target" {
		t.Fatalf("expected current target swarm-start-target, got %s", snapshot.BehaviorState.CurrentTargetID)
	}
}

func mustNewSwarmCombatTestGroup(t *testing.T, cfg swarm.Config) *swarm.Group {
	t.Helper()

	group, err := swarm.NewGroup(cfg)
	if err != nil {
		t.Fatalf("new swarm group: %v", err)
	}
	return group
}

type combatResolverRecorder struct {
	actions []CombatAction
}

func (r *combatResolverRecorder) Resolve(_ *Scene, action CombatAction) (CombatResult, bool) {
	r.actions = append(r.actions, action)
	return CombatResult{
		Damage:  action.BaseDamage,
		Applied: true,
	}, true
}
