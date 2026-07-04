package swarm

import "testing"

func TestGroupUpdateBehaviorChoosesNearestTarget(t *testing.T) {
	group, err := NewGroup(Config{
		GroupID:      "swarm_behavior_nearest",
		UnitCount:    2,
		UnitMaxHP:    10,
		AttackDamage: 3,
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

	state := group.UpdateBehavior(BehaviorInput{
		SceneTick: 10,
		Candidates: []TargetCandidate{
			{ActorID: "player_9", Distance: 5, Alive: true},
			{ActorID: "player_2", Distance: 2, Alive: true},
			{ActorID: "player_1", Distance: 2, Alive: true},
			{ActorID: "player_0", Distance: 1, Alive: false},
			{ActorID: "player_3", Distance: 9, Alive: true},
		},
	})

	if state.CurrentTargetID != "player_1" {
		t.Fatalf("CurrentTargetID = %q, want player_1", state.CurrentTargetID)
	}
	if !state.InCombat {
		t.Fatal("InCombat = false, want true")
	}
	if state.NextAttackTick != 15 {
		t.Fatalf("NextAttackTick = %d, want 15", state.NextAttackTick)
	}
	if state.AttackReady {
		t.Fatal("AttackReady = true, want false after target change")
	}
}

func TestGroupUpdateBehaviorClearsCombatWithoutCandidates(t *testing.T) {
	group, err := NewGroup(Config{
		GroupID:      "swarm_behavior_disengage",
		UnitCount:    1,
		UnitMaxHP:    10,
		AttackDamage: 3,
		TargetMode:   TargetModeNearestPlayer,
		Behavior: BehaviorConfig{
			AcquireRadius:       8,
			AttackRadius:        2,
			AttackIntervalTicks: 5,
		},
		SpawnPoints: []Point{{X: 1, Y: 1}},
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

	state := group.UpdateBehavior(BehaviorInput{
		SceneTick: 11,
		Candidates: []TargetCandidate{
			{ActorID: "player_2", Distance: 9, Alive: true},
			{ActorID: "player_3", Distance: 2, Alive: false},
		},
	})

	if state != (BehaviorState{}) {
		t.Fatalf("state = %+v, want zero disengaged state", state)
	}
}

func TestGroupUpdateBehaviorReportsAttackReadyAfterCooldown(t *testing.T) {
	group, err := NewGroup(Config{
		GroupID:      "swarm_behavior_cooldown",
		UnitCount:    1,
		UnitMaxHP:    10,
		AttackDamage: 3,
		TargetMode:   TargetModeNearestPlayer,
		Behavior: BehaviorConfig{
			AcquireRadius:       8,
			AttackRadius:        2,
			AttackIntervalTicks: 5,
		},
		SpawnPoints: []Point{{X: 1, Y: 1}},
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

	notReady := group.UpdateBehavior(BehaviorInput{
		SceneTick: 14,
		Candidates: []TargetCandidate{
			{ActorID: "player_1", Distance: 2, Alive: true},
		},
	})
	if notReady.AttackReady {
		t.Fatal("AttackReady at tick 14 = true, want false")
	}
	if notReady.NextAttackTick != 15 {
		t.Fatalf("NextAttackTick at tick 14 = %d, want 15", notReady.NextAttackTick)
	}

	ready := group.UpdateBehavior(BehaviorInput{
		SceneTick: 15,
		Candidates: []TargetCandidate{
			{ActorID: "player_1", Distance: 2, Alive: true},
		},
	})
	if !ready.AttackReady {
		t.Fatal("AttackReady at tick 15 = false, want true")
	}
	if ready.NextAttackTick != 15 {
		t.Fatalf("NextAttackTick at tick 15 = %d, want 15", ready.NextAttackTick)
	}
}

func TestGroupConsumeAttackMovesBackIntoCooldown(t *testing.T) {
	group, err := NewGroup(Config{
		GroupID:      "swarm_behavior_consume",
		UnitCount:    1,
		UnitMaxHP:    10,
		AttackDamage: 3,
		TargetMode:   TargetModeNearestPlayer,
		Behavior: BehaviorConfig{
			AcquireRadius:       8,
			AttackRadius:        2,
			AttackIntervalTicks: 5,
		},
		SpawnPoints: []Point{{X: 1, Y: 1}},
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
	group.UpdateBehavior(BehaviorInput{
		SceneTick: 15,
		Candidates: []TargetCandidate{
			{ActorID: "player_1", Distance: 2, Alive: true},
		},
	})

	consumed := group.ConsumeAttack(15)
	if consumed.AttackReady {
		t.Fatal("AttackReady after consume = true, want false")
	}
	if consumed.NextAttackTick != 20 {
		t.Fatalf("NextAttackTick after consume = %d, want 20", consumed.NextAttackTick)
	}
	if consumed.CurrentTargetID != "player_1" || !consumed.InCombat {
		t.Fatalf("state after consume = %+v, want target preserved in combat", consumed)
	}

	stillCooling := group.UpdateBehavior(BehaviorInput{
		SceneTick: 19,
		Candidates: []TargetCandidate{
			{ActorID: "player_1", Distance: 2, Alive: true},
		},
	})
	if stillCooling.AttackReady {
		t.Fatal("AttackReady at tick 19 = true, want false")
	}

	readyAgain := group.UpdateBehavior(BehaviorInput{
		SceneTick: 20,
		Candidates: []TargetCandidate{
			{ActorID: "player_1", Distance: 2, Alive: true},
		},
	})
	if !readyAgain.AttackReady {
		t.Fatal("AttackReady at tick 20 = false, want true")
	}
}

func TestGroupUpdateBehaviorKeepsCurrentTargetWhenStillValid(t *testing.T) {
	group, err := NewGroup(Config{
		GroupID:      "swarm_behavior_keep_target",
		UnitCount:    1,
		UnitMaxHP:    10,
		AttackDamage: 3,
		TargetMode:   TargetModeNearestPlayer,
		Behavior: BehaviorConfig{
			AcquireRadius:       8,
			AttackRadius:        2,
			AttackIntervalTicks: 5,
		},
		SpawnPoints: []Point{{X: 1, Y: 1}},
	})
	if err != nil {
		t.Fatalf("NewGroup returned error: %v", err)
	}

	first := group.UpdateBehavior(BehaviorInput{
		SceneTick: 10,
		Candidates: []TargetCandidate{
			{ActorID: "player_2", Distance: 4, Alive: true},
		},
	})
	if first.CurrentTargetID != "player_2" || first.NextAttackTick != 15 {
		t.Fatalf("first state = %+v, want target player_2 with next tick 15", first)
	}

	second := group.UpdateBehavior(BehaviorInput{
		SceneTick: 12,
		Candidates: []TargetCandidate{
			{ActorID: "player_1", Distance: 1, Alive: true},
			{ActorID: "player_2", Distance: 4, Alive: true},
		},
	})
	if second.CurrentTargetID != "player_2" {
		t.Fatalf("CurrentTargetID = %q, want player_2", second.CurrentTargetID)
	}
	if second.NextAttackTick != 15 {
		t.Fatalf("NextAttackTick = %d, want preserved 15", second.NextAttackTick)
	}
	if second.AttackReady {
		t.Fatal("AttackReady at tick 12 = true, want false")
	}
}

func TestGroupUpdateBehaviorSwitchesTargetWhenCurrentTargetInvalid(t *testing.T) {
	group, err := NewGroup(Config{
		GroupID:      "swarm_behavior_switch_target",
		UnitCount:    1,
		UnitMaxHP:    10,
		AttackDamage: 3,
		TargetMode:   TargetModeNearestPlayer,
		Behavior: BehaviorConfig{
			AcquireRadius:       8,
			AttackRadius:        2,
			AttackIntervalTicks: 5,
		},
		SpawnPoints: []Point{{X: 1, Y: 1}},
	})
	if err != nil {
		t.Fatalf("NewGroup returned error: %v", err)
	}

	group.UpdateBehavior(BehaviorInput{
		SceneTick: 10,
		Candidates: []TargetCandidate{
			{ActorID: "player_2", Distance: 2, Alive: true},
		},
	})

	switched := group.UpdateBehavior(BehaviorInput{
		SceneTick: 12,
		Candidates: []TargetCandidate{
			{ActorID: "player_1", Distance: 1, Alive: true},
			{ActorID: "player_2", Distance: 9, Alive: true},
		},
	})
	if switched.CurrentTargetID != "player_1" {
		t.Fatalf("CurrentTargetID = %q, want player_1", switched.CurrentTargetID)
	}
	if switched.NextAttackTick != 17 {
		t.Fatalf("NextAttackTick = %d, want reset to 17", switched.NextAttackTick)
	}
	if switched.AttackReady {
		t.Fatal("AttackReady after target switch = true, want false")
	}
}
