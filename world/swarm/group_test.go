package swarm

import (
	"reflect"
	"testing"
)

func TestGroupApplyDamageKillsUnitsAndKeepsRemainingCount(t *testing.T) {
	group, err := NewGroup(Config{
		GroupID:      "swarm_alpha",
		UnitCount:    3,
		UnitMaxHP:    10,
		AttackDamage: 7,
		TargetMode:   TargetModeNearestPlayer,
		SpawnPoints: []Point{
			{X: 1, Y: 2},
			{X: 3, Y: 4},
			{X: 5, Y: 6},
		},
	})
	if err != nil {
		t.Fatalf("NewGroup returned error: %v", err)
	}

	result := group.ApplyDamage(25)
	if result.Killed != 2 {
		t.Fatalf("ApplyDamage killed = %d, want 2", result.Killed)
	}
	if result.RemainingAlive != 1 {
		t.Fatalf("ApplyDamage remaining alive = %d, want 1", result.RemainingAlive)
	}

	snapshot := group.Snapshot()
	if snapshot.AliveCount != 1 {
		t.Fatalf("Snapshot alive count = %d, want 1", snapshot.AliveCount)
	}
	if snapshot.TotalCount != 3 {
		t.Fatalf("Snapshot total count = %d, want 3", snapshot.TotalCount)
	}
	if len(snapshot.Units) != 3 {
		t.Fatalf("Snapshot units = %d, want 3", len(snapshot.Units))
	}
	if snapshot.Units[0].Alive || snapshot.Units[0].HP != 0 {
		t.Fatalf("unit 0 = %+v, want dead with 0 hp", snapshot.Units[0])
	}
	if snapshot.Units[1].Alive || snapshot.Units[1].HP != 0 {
		t.Fatalf("unit 1 = %+v, want dead with 0 hp", snapshot.Units[1])
	}
	if !snapshot.Units[2].Alive || snapshot.Units[2].HP != 5 {
		t.Fatalf("unit 2 = %+v, want alive with 5 hp", snapshot.Units[2])
	}
}

func TestGroupApplyDamageClearsBehaviorStateWhenAllUnitsDie(t *testing.T) {
	group, err := NewGroup(Config{
		GroupID:      "swarm_wipe_behavior",
		UnitCount:    2,
		UnitMaxHP:    10,
		AttackDamage: 6,
		TargetMode:   TargetModeNearestPlayer,
		Behavior: BehaviorConfig{
			AcquireRadius:       8,
			AttackRadius:        2,
			AttackIntervalTicks: 5,
		},
		SpawnPoints: []Point{
			{X: 1, Y: 1},
			{X: 2, Y: 2},
		},
	})
	if err != nil {
		t.Fatalf("NewGroup returned error: %v", err)
	}

	group.UpdateBehavior(BehaviorInput{
		SceneTick: 10,
		Candidates: []TargetCandidate{
			{ActorID: "player_1", Distance: 2, Alive: true},
		},
	})

	result := group.ApplyDamage(20)
	if result.RemainingAlive != 0 {
		t.Fatalf("RemainingAlive = %d, want 0", result.RemainingAlive)
	}

	snapshot := group.Snapshot()
	if snapshot.BehaviorState != (BehaviorState{}) {
		t.Fatalf("BehaviorState after wipe = %+v, want zero state", snapshot.BehaviorState)
	}

	restored, err := RestoreGroup(snapshot)
	if err != nil {
		t.Fatalf("RestoreGroup returned error: %v", err)
	}
	if restored.Snapshot().BehaviorState != (BehaviorState{}) {
		t.Fatalf("restored BehaviorState after wipe = %+v, want zero state", restored.Snapshot().BehaviorState)
	}
}

func TestRestoreGroupRebuildsSnapshotState(t *testing.T) {
	group, err := NewGroup(Config{
		GroupID:      "swarm_restore",
		UnitCount:    3,
		UnitMaxHP:    10,
		AttackDamage: 9,
		TargetMode:   TargetModeNearestPlayer,
		Behavior: BehaviorConfig{
			AcquireRadius:       8,
			AttackRadius:        2,
			AttackIntervalTicks: 5,
		},
		SpawnPoints: []Point{
			{X: 10, Y: 20},
			{X: 30, Y: 40},
			{X: 50, Y: 60},
		},
	})
	if err != nil {
		t.Fatalf("NewGroup returned error: %v", err)
	}

	group.ApplyDamage(25)
	group.UpdateBehavior(BehaviorInput{
		SceneTick: 12,
		Candidates: []TargetCandidate{
			{ActorID: "player_2", Distance: 3, Alive: true},
			{ActorID: "player_1", Distance: 3, Alive: true},
		},
	})
	original := group.Snapshot()

	restored, err := RestoreGroup(original)
	if err != nil {
		t.Fatalf("RestoreGroup returned error: %v", err)
	}

	restoredSnapshot := restored.Snapshot()
	if !reflect.DeepEqual(restoredSnapshot, original) {
		t.Fatalf("restored snapshot = %+v, want %+v", restoredSnapshot, original)
	}
}

func TestSnapshotReturnsDetachedCopy(t *testing.T) {
	group, err := NewGroup(Config{
		GroupID:      "swarm_copy",
		UnitCount:    2,
		UnitMaxHP:    10,
		AttackDamage: 5,
		TargetMode:   TargetModeNearestPlayer,
		Behavior: BehaviorConfig{
			AcquireRadius:       6,
			AttackRadius:        2,
			AttackIntervalTicks: 4,
		},
		SpawnPoints: []Point{
			{X: 1, Y: 1},
			{X: 2, Y: 2},
		},
	})
	if err != nil {
		t.Fatalf("NewGroup returned error: %v", err)
	}

	group.UpdateBehavior(BehaviorInput{
		SceneTick: 9,
		Candidates: []TargetCandidate{
			{ActorID: "player_9", Distance: 2, Alive: true},
		},
	})

	snapshot := group.Snapshot()
	snapshot.SpawnPoints[0] = Point{X: 99, Y: 99}
	snapshot.Units[0].HP = 1
	snapshot.Units[0].Alive = false
	snapshot.Units[0].SpawnPoint = Point{X: 77, Y: 77}
	snapshot.AliveCount = 0
	snapshot.TotalCount = 0
	snapshot.Behavior.AcquireRadius = 99
	snapshot.Behavior.AttackRadius = 88
	snapshot.Behavior.AttackIntervalTicks = 77
	snapshot.BehaviorState.CurrentTargetID = "polluted"
	snapshot.BehaviorState.InCombat = false
	snapshot.BehaviorState.NextAttackTick = 0
	snapshot.BehaviorState.AttackReady = true

	current := group.Snapshot()
	if current.SpawnPoints[0] != (Point{X: 1, Y: 1}) {
		t.Fatalf("spawn point was polluted: %+v", current.SpawnPoints[0])
	}
	if current.Units[0].HP != 10 || !current.Units[0].Alive {
		t.Fatalf("unit 0 was polluted: %+v", current.Units[0])
	}
	if current.Units[0].SpawnPoint != (Point{X: 1, Y: 1}) {
		t.Fatalf("unit spawn point was polluted: %+v", current.Units[0].SpawnPoint)
	}
	if current.AliveCount != 2 || current.TotalCount != 2 {
		t.Fatalf("counts were polluted: alive=%d total=%d", current.AliveCount, current.TotalCount)
	}
	if current.Behavior != (BehaviorConfig{
		AcquireRadius:       6,
		AttackRadius:        2,
		AttackIntervalTicks: 4,
	}) {
		t.Fatalf("behavior config was polluted: %+v", current.Behavior)
	}
	if current.BehaviorState != (BehaviorState{
		CurrentTargetID: "player_9",
		InCombat:        true,
		NextAttackTick:  13,
		AttackReady:     false,
	}) {
		t.Fatalf("behavior state was polluted: %+v", current.BehaviorState)
	}
}

func TestRestoreGroupRejectsInvalidBehaviorState(t *testing.T) {
	snapshot := GroupSnapshot{
		GroupID:      "swarm_invalid_behavior_state",
		UnitMaxHP:    10,
		AttackDamage: 5,
		TargetMode:   TargetModeNearestPlayer,
		Behavior: BehaviorConfig{
			AcquireRadius:       6,
			AttackRadius:        2,
			AttackIntervalTicks: 4,
		},
		SpawnPoints: []Point{{X: 1, Y: 1}},
		AliveCount:  1,
		TotalCount:  1,
		Units: []UnitSnapshot{
			{HP: 10, Alive: true, SpawnPoint: Point{X: 1, Y: 1}},
		},
		BehaviorState: BehaviorState{
			CurrentTargetID: "player_1",
			InCombat:        false,
		},
	}

	if _, err := RestoreGroup(snapshot); err == nil {
		t.Fatal("RestoreGroup error = nil, want invalid snapshot error")
	}
}

func TestRestoreGroupRejectsUnitHPAboveMax(t *testing.T) {
	snapshot := GroupSnapshot{
		GroupID:      "swarm_invalid_hp",
		UnitMaxHP:    10,
		AttackDamage: 5,
		TargetMode:   TargetModeNearestPlayer,
		SpawnPoints:  []Point{{X: 1, Y: 1}},
		AliveCount:   1,
		TotalCount:   1,
		Units: []UnitSnapshot{
			{HP: 11, Alive: true, SpawnPoint: Point{X: 1, Y: 1}},
		},
	}

	if _, err := RestoreGroup(snapshot); err == nil {
		t.Fatal("RestoreGroup error = nil, want invalid snapshot error")
	}
}

func TestGroupRejectsNegativeAttackDamage(t *testing.T) {
	if _, err := NewGroup(Config{
		GroupID:      "swarm_invalid_damage",
		UnitCount:    1,
		UnitMaxHP:    10,
		AttackDamage: -1,
		TargetMode:   TargetModeNearestPlayer,
		SpawnPoints:  []Point{{X: 1, Y: 1}},
	}); err == nil {
		t.Fatal("NewGroup error = nil, want invalid attack damage error")
	}
}

func TestGroupAllowsZeroAttackDamage(t *testing.T) {
	group, err := NewGroup(Config{
		GroupID:      "swarm_zero_damage",
		UnitCount:    1,
		UnitMaxHP:    10,
		AttackDamage: 0,
		TargetMode:   TargetModeNearestPlayer,
		SpawnPoints:  []Point{{X: 1, Y: 1}},
	})
	if err != nil {
		t.Fatalf("NewGroup returned error: %v", err)
	}

	if snapshot := group.Snapshot(); snapshot.AttackDamage != 0 {
		t.Fatalf("AttackDamage = %d, want 0", snapshot.AttackDamage)
	}
}

func TestRestoreGroupRejectsNegativeAttackDamage(t *testing.T) {
	snapshot := GroupSnapshot{
		GroupID:      "swarm_invalid_restore_damage",
		UnitMaxHP:    10,
		AttackDamage: -1,
		TargetMode:   TargetModeNearestPlayer,
		SpawnPoints:  []Point{{X: 1, Y: 1}},
		AliveCount:   1,
		TotalCount:   1,
		Units: []UnitSnapshot{
			{HP: 10, Alive: true, SpawnPoint: Point{X: 1, Y: 1}},
		},
	}

	if _, err := RestoreGroup(snapshot); err == nil {
		t.Fatal("RestoreGroup error = nil, want invalid attack damage error")
	}
}

func TestGroupRejectsInvalidTargetMode(t *testing.T) {
	if _, err := NewGroup(Config{
		GroupID:      "swarm_invalid_mode",
		UnitCount:    1,
		UnitMaxHP:    10,
		AttackDamage: 1,
		TargetMode:   "",
		SpawnPoints:  []Point{{X: 1, Y: 1}},
	}); err == nil {
		t.Fatal("NewGroup error = nil, want invalid target mode error")
	}
}

func TestRestoreGroupRejectsInvalidTargetMode(t *testing.T) {
	snapshot := GroupSnapshot{
		GroupID:      "swarm_invalid_restore_mode",
		UnitMaxHP:    10,
		AttackDamage: 5,
		TargetMode:   "unknown",
		SpawnPoints:  []Point{{X: 1, Y: 1}},
		AliveCount:   1,
		TotalCount:   1,
		Units: []UnitSnapshot{
			{HP: 10, Alive: true, SpawnPoint: Point{X: 1, Y: 1}},
		},
	}

	if _, err := RestoreGroup(snapshot); err == nil {
		t.Fatal("RestoreGroup error = nil, want invalid target mode error")
	}
}
