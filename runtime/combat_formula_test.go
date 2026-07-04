package runtime_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/QTTQ/nano-masterai/connection"
	rt "github.com/QTTQ/nano-masterai/runtime"
	"github.com/QTTQ/nano-masterai/skills"
	"github.com/QTTQ/nano-masterai/social"
	"github.com/QTTQ/nano-masterai/stats"
	"github.com/QTTQ/nano-masterai/world"
)

func TestResolveCombatFormulaBucketsAppliesStablePhaseOrder(t *testing.T) {
	breakdown := rt.ResolveCombatFormulaBuckets(rt.CombatFormulaBuckets{
		Base:                   20,
		SourceFlatBonus:        10,
		TargetFlatReduction:    5,
		SourcePercentBonus:     100,
		TargetPercentReduction: 20,
		FinalPercentBonus:      25,
		TargetTakenPercent:     10,
	})

	if breakdown.AfterSourceFlat != 30 {
		t.Fatalf("expected after source flat 30, got %+v", breakdown)
	}
	if breakdown.AfterTargetFlat != 25 {
		t.Fatalf("expected after target flat 25, got %+v", breakdown)
	}
	if breakdown.AfterSourcePercent != 50 {
		t.Fatalf("expected after source percent 50, got %+v", breakdown)
	}
	if breakdown.AfterTargetPercent != 40 {
		t.Fatalf("expected after target percent 40, got %+v", breakdown)
	}
	if breakdown.AfterFinalPercent != 50 {
		t.Fatalf("expected after final percent 50, got %+v", breakdown)
	}
	if breakdown.Final != 55 {
		t.Fatalf("expected final 55, got %+v", breakdown)
	}
}

func TestBuildCombatFormulaSnapshotReturnsStructuredPhases(t *testing.T) {
	snapshot := rt.BuildCombatFormulaSnapshot("damage", rt.CombatFormulaBuckets{
		Base:                   20,
		SourceFlatBonus:        10,
		TargetFlatReduction:    5,
		SourcePercentBonus:     100,
		TargetPercentReduction: 20,
		FinalPercentBonus:      25,
		TargetTakenPercent:     10,
	})

	if snapshot.Kind != "damage" || snapshot.Base != 20 || snapshot.AfterSourceFlat != 30 || snapshot.AfterTargetFlat != 25 {
		t.Fatalf("expected structured formula phases on snapshot, got %+v", snapshot)
	}
	if snapshot.AfterSourcePercent != 50 || snapshot.AfterTargetPercent != 40 || snapshot.AfterFinalPercent != 50 || snapshot.Final != 55 {
		t.Fatalf("expected full structured snapshot chain, got %+v", snapshot)
	}
}

func TestRuntimeCombatUsesStructuredDamageBuckets(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("bucket-damage-scene", 10*time.Millisecond)
	zone := world.NewZone("bucket-damage-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	attackerConn := connection.NewMemory("bucket-damage-attacker")
	if _, err := r.ConnectPlayer(attackerConn, "bucket-damage-attacker", "bucket-damage-zone", "bucket-damage-scene"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}
	targetConn := connection.NewMemory("bucket-damage-target")
	targetActor, err := r.ConnectPlayer(targetConn, "bucket-damage-target", "bucket-damage-zone", "bucket-damage-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	targetActor.SetHealth(100)
	r.Social().SetRelation("bucket-damage-attacker", "bucket-damage-target", social.RelationHostile)

	if err := r.Stats().Set("bucket-damage-attacker", "attack", stats.Value{Base: 10, Current: 10}); err != nil {
		t.Fatalf("set attacker attack: %v", err)
	}
	if err := r.Stats().Set("bucket-damage-attacker", "attack_rate", stats.Value{Base: 100, Current: 100}); err != nil {
		t.Fatalf("set attacker attack_rate: %v", err)
	}
	if err := r.Stats().Set("bucket-damage-attacker", "final_damage_rate", stats.Value{Base: 25, Current: 25}); err != nil {
		t.Fatalf("set attacker final_damage_rate: %v", err)
	}
	if err := r.Stats().Set("bucket-damage-target", "defense", stats.Value{Base: 5, Current: 5}); err != nil {
		t.Fatalf("set target defense: %v", err)
	}
	if err := r.Stats().Set("bucket-damage-target", "damage_reduce_rate", stats.Value{Base: 20, Current: 20}); err != nil {
		t.Fatalf("set target damage_reduce_rate: %v", err)
	}
	if err := r.Stats().Set("bucket-damage-target", "damage_taken_rate", stats.Value{Base: 10, Current: 10}); err != nil {
		t.Fatalf("set target damage_taken_rate: %v", err)
	}

	if err := r.AttackActor("bucket-damage-attacker", "bucket-damage-target", 20); err != nil {
		t.Fatalf("attack target: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if health := targetActor.Health(); health != 45 {
		t.Fatalf("expected structured buckets to leave target health 45, got %d", health)
	}
	payloads := joinPayloads(targetConn.Outbox())
	if !strings.Contains(payloads, "\"damage\":55") ||
		!strings.Contains(payloads, "\"formula\":{\"kind\":\"damage\"") ||
		!strings.Contains(payloads, "\"afterSourceFlat\":30") ||
		!strings.Contains(payloads, "\"afterTargetPercent\":40") ||
		!strings.Contains(payloads, "\"final\":55") {
		t.Fatalf("expected structured bucket damage 55, got %s", payloads)
	}
}

func TestRuntimeHealActorUsesHealingBuckets(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("bucket-heal-scene", 10*time.Millisecond)
	zone := world.NewZone("bucket-heal-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	casterConn := connection.NewMemory("bucket-heal-caster")
	if _, err := r.ConnectPlayer(casterConn, "bucket-heal-caster", "bucket-heal-zone", "bucket-heal-scene"); err != nil {
		t.Fatalf("connect caster: %v", err)
	}
	targetConn := connection.NewMemory("bucket-heal-target")
	targetActor, err := r.ConnectPlayer(targetConn, "bucket-heal-target", "bucket-heal-zone", "bucket-heal-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	targetActor.SetHealth(40)

	if err := r.Stats().Set("bucket-heal-caster", "heal_power", stats.Value{Base: 6, Current: 6}); err != nil {
		t.Fatalf("set caster heal_power: %v", err)
	}
	if err := r.Stats().Set("bucket-heal-caster", "heal_power_rate", stats.Value{Base: 50, Current: 50}); err != nil {
		t.Fatalf("set caster heal_power_rate: %v", err)
	}
	if err := r.Stats().Set("bucket-heal-target", "heal_taken_rate", stats.Value{Base: 25, Current: 25}); err != nil {
		t.Fatalf("set target heal_taken_rate: %v", err)
	}

	if err := r.HealActor("bucket-heal-caster", "bucket-heal-target", 10); err != nil {
		t.Fatalf("heal target: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if health := targetActor.Health(); health != 70 {
		t.Fatalf("expected structured heal buckets to raise target health to 70, got %d", health)
	}
	payloads := joinPayloads(targetConn.Outbox())
	if !strings.Contains(payloads, "\"amount\":30") ||
		!strings.Contains(payloads, "\"formula\":{\"kind\":\"healing\"") ||
		!strings.Contains(payloads, "\"afterSourceFlat\":16") ||
		!strings.Contains(payloads, "\"afterSourcePercent\":24") ||
		!strings.Contains(payloads, "\"final\":30") {
		t.Fatalf("expected structured heal amount 30, got %s", payloads)
	}
}

func TestRuntimeCombatFormulaModifierCanAdjustSkillDamage(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("skill-modifier-scene", 10*time.Millisecond)
	zone := world.NewZone("skill-modifier-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)
	r.SetCombatFormulaModifiers(rt.CombatFormulaModifierFuncs{
		Damage: func(_ *world.Scene, action world.CombatAction, _ *world.SceneActor, _ *world.SceneActor, buckets *rt.CombatFormulaBuckets) {
			if action.SkillID == "empowered-fireball" {
				buckets.FinalPercentBonus += 50
			}
		},
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	conn := connection.NewMemory("skill-modifier-caster")
	if _, err := r.ConnectPlayer(conn, "skill-modifier-caster", "skill-modifier-zone", "skill-modifier-scene"); err != nil {
		t.Fatalf("connect caster: %v", err)
	}
	monster := scene.Enter(world.NewMonster("skill-modifier-slime", 0, 0, 100))
	if monster == nil {
		t.Fatalf("expected monster actor")
	}

	if err := r.Skills().Learn("skill-modifier-caster", "empowered-fireball", 1); err != nil {
		t.Fatalf("learn empowered-fireball: %v", err)
	}
	r.Skills().SetDefinition("empowered-fireball", skills.Definition{SkillID: "empowered-fireball"})

	if err := r.CastSkill("skill-modifier-caster", "skill-modifier-slime", "empowered-fireball", 20); err != nil {
		t.Fatalf("cast empowered-fireball: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if health := monster.Health(); health != 70 {
		t.Fatalf("expected formula modifier to raise skill damage to 30, got health %d", health)
	}
	payloads := joinPayloads(conn.Outbox())
	if !strings.Contains(payloads, "\"skillId\":\"empowered-fireball\"") || !strings.Contains(payloads, "\"damage\":30") {
		t.Fatalf("expected skill modifier payload, got %s", payloads)
	}
}

func TestRuntimeCombatFormulaModifierCanAdjustHealingByScene(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("sanctuary-scene", 10*time.Millisecond)
	zone := world.NewZone("sanctuary-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)
	r.SetCombatFormulaModifiers(rt.CombatFormulaModifierFuncs{
		Healing: func(scene *world.Scene, _ *world.SceneActor, _ *world.SceneActor, buckets *rt.CombatFormulaBuckets) {
			if scene != nil && scene.ID() == "sanctuary-scene" {
				buckets.FinalPercentBonus += 100
			}
		},
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	casterConn := connection.NewMemory("sanctuary-caster")
	if _, err := r.ConnectPlayer(casterConn, "sanctuary-caster", "sanctuary-zone", "sanctuary-scene"); err != nil {
		t.Fatalf("connect caster: %v", err)
	}
	targetConn := connection.NewMemory("sanctuary-target")
	targetActor, err := r.ConnectPlayer(targetConn, "sanctuary-target", "sanctuary-zone", "sanctuary-scene")
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	targetActor.SetHealth(40)

	if err := r.HealActor("sanctuary-caster", "sanctuary-target", 10); err != nil {
		t.Fatalf("heal target: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if health := targetActor.Health(); health != 60 {
		t.Fatalf("expected scene modifier to double heal to 20, got health %d", health)
	}
	payloads := joinPayloads(targetConn.Outbox())
	if !strings.Contains(payloads, "\"amount\":20") {
		t.Fatalf("expected scene-modified heal payload, got %s", payloads)
	}
}

func TestRuntimeCombatFormulaProfileCanSwitchBetweenPVPAndPVE(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("profile-context-scene", 10*time.Millisecond)
	zone := world.NewZone("profile-context-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	r.SetCombatFormulaProfiles(rt.CombatFormulaProfiles{
		PVP: rt.CombatFormulaProfile{
			FinalDamageRateBonus: -50,
		},
		PVE: rt.CombatFormulaProfile{
			FinalDamageRateBonus: 50,
		},
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	attackerConn := connection.NewMemory("profile-context-attacker")
	if _, err := r.ConnectPlayer(attackerConn, "profile-context-attacker", "profile-context-zone", "profile-context-scene"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}
	playerTargetConn := connection.NewMemory("profile-context-player-target")
	playerTarget, err := r.ConnectPlayer(playerTargetConn, "profile-context-player-target", "profile-context-zone", "profile-context-scene")
	if err != nil {
		t.Fatalf("connect player target: %v", err)
	}
	playerTarget.SetHealth(60)
	monsterTarget := scene.Enter(world.NewMonster("profile-context-slime", 0, 0, 60))
	if monsterTarget == nil {
		t.Fatalf("expected monster actor")
	}
	r.Social().SetRelation("profile-context-attacker", "profile-context-player-target", social.RelationHostile)
	r.Social().SetRelation("profile-context-attacker", "profile-context-slime", social.RelationHostile)

	if err := r.AttackActor("profile-context-attacker", "profile-context-player-target", 20); err != nil {
		t.Fatalf("attack player target: %v", err)
	}
	if err := r.AttackActor("profile-context-attacker", "profile-context-slime", 20); err != nil {
		t.Fatalf("attack monster target: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if health := playerTarget.Health(); health != 50 {
		t.Fatalf("expected PVP profile to reduce damage to 10, got health %d", health)
	}
	if health := monsterTarget.Health(); health != 30 {
		t.Fatalf("expected PVE profile to raise damage to 30, got health %d", health)
	}

	playerPayloads := joinPayloads(playerTargetConn.Outbox())
	if !strings.Contains(playerPayloads, "\"damage\":10") || !strings.Contains(playerPayloads, "\"formula\":{\"kind\":\"damage\"") {
		t.Fatalf("expected pvp payload with reduced damage, got %s", playerPayloads)
	}
}

func TestRuntimeCombatFormulaProfileCanBeOverriddenByScene(t *testing.T) {
	r := rt.New()
	scene := world.NewScene("boss-profile-scene", 10*time.Millisecond)
	zone := world.NewZone("boss-profile-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	r.SetCombatFormulaProfiles(rt.CombatFormulaProfiles{
		PVE: rt.CombatFormulaProfile{
			FinalDamageRateBonus: 50,
		},
	})
	r.SetSceneCombatFormulaProfile("boss-profile-zone", "boss-profile-scene", rt.CombatFormulaProfile{
		FinalDamageRateBonus: 100,
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	attackerConn := connection.NewMemory("boss-profile-attacker")
	if _, err := r.ConnectPlayer(attackerConn, "boss-profile-attacker", "boss-profile-zone", "boss-profile-scene"); err != nil {
		t.Fatalf("connect attacker: %v", err)
	}
	monsterTarget := scene.Enter(world.NewMonster("boss-profile-target", 0, 0, 80))
	if monsterTarget == nil {
		t.Fatalf("expected monster actor")
	}
	r.Social().SetRelation("boss-profile-attacker", "boss-profile-target", social.RelationHostile)

	if err := r.AttackActor("boss-profile-attacker", "boss-profile-target", 20); err != nil {
		t.Fatalf("attack boss target: %v", err)
	}
	time.Sleep(40 * time.Millisecond)

	if health := monsterTarget.Health(); health != 40 {
		t.Fatalf("expected scene profile to override pve profile and deal 40, got health %d", health)
	}
}
