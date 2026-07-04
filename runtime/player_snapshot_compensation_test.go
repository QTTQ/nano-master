package runtime_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/QTTQ/nano-masterai/buffs"
	"github.com/QTTQ/nano-masterai/connection"
	rt "github.com/QTTQ/nano-masterai/runtime"
	"github.com/QTTQ/nano-masterai/storage/jsonrepo"
	"github.com/QTTQ/nano-masterai/world"
)

func TestRuntimeAsyncSnapshotSaveFailureCreatesCompensationTask(t *testing.T) {
	repo := &runtimePlayerSnapshotRepositoryStub{
		failSaveTimes: 2,
		shardID:       "snapshot-a",
	}
	store := rt.NewMemoryCompensationTaskStore()

	r := rt.New()
	r.SetPlayerSnapshotRepository(repo)
	r.SetCompensationTaskStore(store)
	r.EnableAsyncPlayerSnapshotSaves(rt.AsyncSnapshotSaveConfig{
		Workers:      1,
		QueueSize:    1,
		RetryDelay:   time.Millisecond,
		MaxRetry:     1,
		FlushTimeout: time.Second,
	})

	scene := world.NewScene("compensate-scene", 10*time.Millisecond)
	zone := world.NewZone("compensate-zone")
	zone.AddScene(scene)
	r.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start scene: %v", err)
	}

	actor, err := r.ConnectPlayer(connection.NewMemory("compensate-conn"), "compensate-player", "compensate-zone", "compensate-scene")
	if err != nil {
		t.Fatalf("connect player: %v", err)
	}
	actor.SetPosition(8, 13)

	if err := r.DisconnectPlayer("compensate-player"); err != nil {
		t.Fatalf("disconnect player: %v", err)
	}
	if err := r.Stop(context.Background()); err == nil {
		t.Fatalf("expected stop to report async snapshot save failure")
	}

	tasks := store.ListDueCompensationTasks(10, time.Now().Add(time.Second))
	if len(tasks) != 1 {
		t.Fatalf("expected one compensation task, got %d", len(tasks))
	}
	task := tasks[0]
	if task.Kind != rt.CompensationTaskKindPlayerSnapshotSave {
		t.Fatalf("expected player snapshot compensation task kind, got %q", task.Kind)
	}
	if task.PlayerID != "compensate-player" {
		t.Fatalf("expected compensate-player task, got %+v", task)
	}
	if task.SnapshotSave == nil || task.SnapshotSave.PlayerID != "compensate-player" {
		t.Fatalf("expected snapshot save request kept in task, got %+v", task.SnapshotSave)
	}
	if !task.SnapshotSave.TriggeredByAsync {
		t.Fatalf("expected async-triggered snapshot save request")
	}
	if task.SnapshotSave.Snapshot.X != 8 || task.SnapshotSave.Snapshot.Y != 13 {
		t.Fatalf("expected failed snapshot position kept in task, got %+v", task.SnapshotSave.Snapshot)
	}
	if len(task.Targets) != 1 {
		t.Fatalf("expected one compensation target, got %+v", task.Targets)
	}
	if task.Targets[0].Kind != "player_snapshot" || task.Targets[0].ID != "compensate-player" || task.Targets[0].ShardID != "snapshot-a" {
		t.Fatalf("expected snapshot target with shard, got %+v", task.Targets[0])
	}
	if task.Attempt != 1 {
		t.Fatalf("expected initial failed attempt recorded as 1, got %+v", task)
	}
	if !strings.Contains(task.LastError, "temporary save failure") {
		t.Fatalf("expected failure reason recorded, got %+v", task)
	}
}

func TestRuntimeReplayPendingCompensationTasksPersistsSnapshot(t *testing.T) {
	repo := &runtimePlayerSnapshotRepositoryStub{shardID: "snapshot-b"}
	store := rt.NewMemoryCompensationTaskStore()

	task, err := store.CreateCompensationTask(rt.CompensationTask{
		Kind:     rt.CompensationTaskKindPlayerSnapshotSave,
		PlayerID: "replay-player",
		Targets: []rt.CompensationTarget{
			{Kind: "player_snapshot", ID: "replay-player", ShardID: "snapshot-b"},
		},
		SnapshotSave: &rt.PlayerSnapshotSaveRequest{
			PlayerID:         "replay-player",
			ExpectedVersion:  0,
			TriggeredByAsync: true,
			Snapshot: rt.PlayerSnapshot{
				PlayerID: "replay-player",
				Version:  0,
				ZoneID:   "zone-r",
				SceneID:  "scene-r",
				X:        21,
				Y:        34,
				Health:   77,
			},
		},
		LastError: "previous failure",
	})
	if err != nil {
		t.Fatalf("create compensation task: %v", err)
	}

	r := rt.New()
	r.SetPlayerSnapshotRepository(repo)
	r.SetCompensationTaskStore(store)

	result, err := r.ReplayPendingCompensationTasks(context.Background(), 10)
	if err != nil {
		t.Fatalf("replay pending compensation tasks: %v", err)
	}
	if result.Attempted != 1 || result.Succeeded != 1 || result.Failed != 0 {
		t.Fatalf("expected one successful replay, got %+v", result)
	}

	snapshot := repo.snapshots["replay-player"]
	if snapshot.PlayerID != "replay-player" || snapshot.Version != 1 || snapshot.X != 21 || snapshot.Y != 34 {
		t.Fatalf("expected replayed snapshot persisted, got %+v", snapshot)
	}
	stored, ok := store.LoadCompensationTask(task.ID)
	if !ok {
		t.Fatalf("expected compensation task to remain queryable")
	}
	if stored.Status != rt.CompensationTaskStatusCompleted {
		t.Fatalf("expected task completed after replay, got %+v", stored)
	}
}

func TestCompensationTaskKeepsIndependentCombatSnapshotPayload(t *testing.T) {
	store := rt.NewMemoryCompensationTaskStore()
	readyAt := time.Now().Add(2 * time.Second)
	expiresAt := time.Now().Add(3 * time.Second)

	request := rt.PlayerSnapshotSaveRequest{
		PlayerID: "combat-comp-player",
		Snapshot: rt.PlayerSnapshot{
			PlayerID: "combat-comp-player",
			ZoneID:   "combat-comp-zone",
			SceneID:  "combat-comp-scene",
			Combat: rt.CombatStateSnapshot{
				Stage: rt.CombatStageControlled,
				Controls: []rt.CombatControlSnapshot{
					{
						BuffID:    "root-a",
						Control:   buffs.ControlRoot,
						ExpiresAt: expiresAt,
					},
				},
				Casting: &rt.SkillCastSnapshot{
					SkillID:  "meteor",
					TargetID: "slime-a",
				},
				SkillCooldownReadyAt: map[string]time.Time{
					"blink": readyAt,
				},
				LastTransition: &rt.CombatStateTransition{
					PlayerID:    "combat-comp-player",
					ZoneID:      "combat-comp-zone",
					SceneID:     "combat-comp-scene",
					FromStage:   rt.CombatStageCasting,
					ToStage:     rt.CombatStageControlled,
					Reason:      "disconnect",
					ReasonType:  rt.CombatTransitionReasonTypeCast,
					TriggeredAt: readyAt,
				},
			},
		},
	}

	task, err := store.CreateCompensationTask(rt.CompensationTask{
		Kind:         rt.CompensationTaskKindPlayerSnapshotSave,
		PlayerID:     request.PlayerID,
		SnapshotSave: &request,
	})
	if err != nil {
		t.Fatalf("create compensation task: %v", err)
	}

	request.Snapshot.Combat.Stage = rt.CombatStageIdle
	request.Snapshot.Combat.Controls[0].BuffID = "mutated-root"
	request.Snapshot.Combat.Casting.SkillID = "mutated-skill"
	request.Snapshot.Combat.SkillCooldownReadyAt["blink"] = time.Time{}
	request.Snapshot.Combat.LastTransition.Reason = "mutated-reason"

	stored, ok := store.LoadCompensationTask(task.ID)
	if !ok {
		t.Fatalf("expected stored compensation task")
	}
	if stored.SnapshotSave == nil {
		t.Fatalf("expected stored snapshot save payload")
	}
	combat := stored.SnapshotSave.Snapshot.Combat
	if combat.Stage != rt.CombatStageControlled {
		t.Fatalf("expected stored combat stage controlled, got %+v", combat)
	}
	if len(combat.Controls) != 1 || combat.Controls[0].BuffID != "root-a" || combat.Controls[0].Control != buffs.ControlRoot {
		t.Fatalf("expected stored combat controls to stay independent, got %+v", combat.Controls)
	}
	if combat.Casting == nil || combat.Casting.SkillID != "meteor" || combat.Casting.TargetID != "slime-a" {
		t.Fatalf("expected stored cast snapshot to stay independent, got %+v", combat.Casting)
	}
	if !combat.SkillCooldownReadyAt["blink"].Equal(readyAt) {
		t.Fatalf("expected stored cooldown snapshot to stay independent, got %+v", combat.SkillCooldownReadyAt)
	}
	if combat.LastTransition == nil || combat.LastTransition.Reason != "disconnect" {
		t.Fatalf("expected stored transition snapshot to stay independent, got %+v", combat.LastTransition)
	}
}

func TestRuntimeReplayPendingCompensationTasksFromJSONStorePersistsSnapshot(t *testing.T) {
	root := t.TempDir()
	storeA := jsonrepo.NewCompensationTaskStore(filepath.Join(root, "comp"))

	task, err := storeA.CreateCompensationTask(rt.CompensationTask{
		Kind:     rt.CompensationTaskKindPlayerSnapshotSave,
		PlayerID: "replay-json-player",
		Targets: []rt.CompensationTarget{
			{Kind: rt.CompensationTargetKindPlayerSnapshot, ID: "replay-json-player", ShardID: "json-shard-a"},
		},
		SnapshotSave: &rt.PlayerSnapshotSaveRequest{
			PlayerID:         "replay-json-player",
			ExpectedVersion:  0,
			TriggeredByAsync: true,
			Snapshot: rt.PlayerSnapshot{
				PlayerID: "replay-json-player",
				Version:  0,
				ZoneID:   "zone-json-r",
				SceneID:  "scene-json-r",
				X:        11,
				Y:        17,
				Health:   88,
			},
		},
		LastError: "persisted failure",
	})
	if err != nil {
		t.Fatalf("create compensation task: %v", err)
	}

	repo := jsonrepo.NewPlayerSnapshotRepository(filepath.Join(root, "snapshots"))
	storeB := jsonrepo.NewCompensationTaskStore(filepath.Join(root, "comp"))
	r := rt.New()
	r.SetPlayerSnapshotRepository(repo)
	r.SetCompensationTaskStore(storeB)

	result, err := r.ReplayPendingCompensationTasks(context.Background(), 10)
	if err != nil {
		t.Fatalf("replay pending compensation tasks from json store: %v", err)
	}
	if result.Attempted != 1 || result.Succeeded != 1 || result.Failed != 0 {
		t.Fatalf("expected one successful replay, got %+v", result)
	}

	snapshot, err := repo.Load("replay-json-player")
	if err != nil {
		t.Fatalf("load replayed snapshot: %v", err)
	}
	if snapshot.PlayerID != "replay-json-player" || snapshot.Version != 1 || snapshot.X != 11 || snapshot.Y != 17 {
		t.Fatalf("expected replayed snapshot persisted, got %+v", snapshot)
	}

	storeC := jsonrepo.NewCompensationTaskStore(filepath.Join(root, "comp"))
	stored, ok := storeC.LoadCompensationTask(task.ID)
	if !ok {
		t.Fatalf("expected completed compensation task to remain persisted")
	}
	if stored.Status != rt.CompensationTaskStatusCompleted {
		t.Fatalf("expected persisted task completed after replay, got %+v", stored)
	}
}

func TestRuntimeReplayPendingCompensationTasksPersistsAndRestoresCombatSnapshotBoundary(t *testing.T) {
	repo := &runtimePlayerSnapshotRepositoryStub{shardID: "snapshot-combat"}
	store := rt.NewMemoryCompensationTaskStore()
	readyAt := time.Now().Add(2 * time.Second)
	sharedReadyAt := time.Now().Add(1500 * time.Millisecond)
	controlExpiresAt := time.Now().Add(3 * time.Second)
	transitionAt := time.Now().Add(-500 * time.Millisecond)

	if _, err := store.CreateCompensationTask(rt.CompensationTask{
		Kind:     rt.CompensationTaskKindPlayerSnapshotSave,
		PlayerID: "replay-combat-player",
		Targets: []rt.CompensationTarget{
			{Kind: rt.CompensationTargetKindPlayerSnapshot, ID: "replay-combat-player", ShardID: "snapshot-combat"},
		},
		SnapshotSave: &rt.PlayerSnapshotSaveRequest{
			PlayerID:         "replay-combat-player",
			ExpectedVersion:  0,
			TriggeredByAsync: true,
			Snapshot: rt.PlayerSnapshot{
				PlayerID: "replay-combat-player",
				Version:  0,
				ZoneID:   "replay-combat-zone",
				SceneID:  "replay-combat-scene",
				X:        7,
				Y:        9,
				Health:   61,
				Combat: rt.CombatStateSnapshot{
					Stage: rt.CombatStageControlled,
					Controls: []rt.CombatControlSnapshot{
						{
							BuffID:    "replay-combat-root",
							Control:   buffs.ControlRoot,
							ExpiresAt: controlExpiresAt,
						},
					},
					SharedCooldownReadyAt: sharedReadyAt,
					SkillCooldownReadyAt: map[string]time.Time{
						"blink": readyAt,
					},
					LastTransition: &rt.CombatStateTransition{
						PlayerID:    "replay-combat-player",
						ZoneID:      "replay-combat-zone",
						SceneID:     "replay-combat-scene",
						FromStage:   rt.CombatStageCasting,
						ToStage:     rt.CombatStageControlled,
						Reason:      "disconnect",
						ReasonType:  rt.CombatTransitionReasonTypeCast,
						TriggeredAt: transitionAt,
					},
				},
			},
		},
	}); err != nil {
		t.Fatalf("create combat compensation task: %v", err)
	}

	r := rt.New()
	r.SetPlayerSnapshotRepository(repo)
	r.SetCompensationTaskStore(store)

	result, err := r.ReplayPendingCompensationTasks(context.Background(), 10)
	if err != nil {
		t.Fatalf("replay pending compensation tasks: %v", err)
	}
	if result.Attempted != 1 || result.Succeeded != 1 || result.Failed != 0 {
		t.Fatalf("expected one successful replay, got %+v", result)
	}

	saved := repo.snapshots["replay-combat-player"]
	if saved.Combat.Stage != rt.CombatStageControlled {
		t.Fatalf("expected replayed combat stage controlled, got %+v", saved.Combat)
	}
	if len(saved.Combat.Controls) != 1 || saved.Combat.Controls[0].BuffID != "replay-combat-root" {
		t.Fatalf("expected replayed combat controls, got %+v", saved.Combat.Controls)
	}
	if !saved.Combat.SkillCooldownReadyAt["blink"].Equal(readyAt) {
		t.Fatalf("expected replayed cooldown snapshot, got %+v", saved.Combat.SkillCooldownReadyAt)
	}

	r2 := rt.New()
	r2.SetPlayerSnapshotRepository(repo)
	scene := world.NewScene("replay-combat-scene", 10*time.Millisecond)
	zone := world.NewZone("replay-combat-zone")
	zone.AddScene(scene)
	r2.World().AddZone(zone)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := scene.Start(ctx); err != nil {
		t.Fatalf("start replay combat scene: %v", err)
	}

	if _, err := r2.ConnectPlayer(connection.NewMemory("replay-combat-new"), "replay-combat-player", "replay-combat-zone", "replay-combat-scene"); err != nil {
		t.Fatalf("reload player from replayed snapshot: %v", err)
	}

	restored := r2.BuildCombatStateSnapshot("replay-combat-player")
	if restored.Casting != nil {
		t.Fatalf("expected replay-restored runtime not to resume casting, got %+v", restored.Casting)
	}
	if restored.Stage != rt.CombatStageControlled {
		t.Fatalf("expected replay-restored stage controlled, got %+v", restored)
	}
	if len(restored.Controls) != 1 || restored.Controls[0].BuffID != "replay-combat-root" {
		t.Fatalf("expected replay-restored controls, got %+v", restored.Controls)
	}
	if remaining := r2.Skills().CooldownRemaining("replay-combat-player", "blink", time.Now()); remaining <= 0 {
		t.Fatalf("expected replay-restored blink cooldown remaining, got %s", remaining)
	}
	if remaining := r2.Skills().SharedCooldownRemaining("replay-combat-player", time.Now()); remaining <= 0 {
		t.Fatalf("expected replay-restored shared cooldown remaining, got %s", remaining)
	}
	if restored.LastTransition == nil || restored.LastTransition.Reason != "disconnect" || restored.LastTransition.ReasonType != rt.CombatTransitionReasonTypeCast {
		t.Fatalf("expected replay-restored last transition kept, got %+v", restored.LastTransition)
	}
}

func TestRuntimeQueryCompensationTasksFiltersByShardKindAndLimit(t *testing.T) {
	store := rt.NewMemoryCompensationTaskStore()
	createdA, err := store.CreateCompensationTask(rt.CompensationTask{
		Kind:     rt.CompensationTaskKindPlayerSnapshotSave,
		PlayerID: "query-a",
		Targets: []rt.CompensationTarget{
			{Kind: rt.CompensationTargetKindPlayerSnapshot, ID: "query-a", ShardID: "shard-a"},
		},
		CreatedAt:     time.Unix(100, 0),
		NextAttemptAt: time.Unix(100, 0),
	})
	if err != nil {
		t.Fatalf("create task A: %v", err)
	}
	if _, err := store.CreateCompensationTask(rt.CompensationTask{
		Kind:     "trade_close",
		PlayerID: "query-b",
		Targets: []rt.CompensationTarget{
			{Kind: "trade", ID: "query-b", ShardID: "shard-b"},
		},
		CreatedAt:     time.Unix(200, 0),
		NextAttemptAt: time.Unix(200, 0),
	}); err != nil {
		t.Fatalf("create task B: %v", err)
	}
	createdC, err := store.CreateCompensationTask(rt.CompensationTask{
		Kind:     rt.CompensationTaskKindPlayerSnapshotSave,
		PlayerID: "query-c",
		Targets: []rt.CompensationTarget{
			{Kind: rt.CompensationTargetKindPlayerSnapshot, ID: "query-c", ShardID: "shard-a"},
		},
		CreatedAt:     time.Unix(300, 0),
		NextAttemptAt: time.Unix(300, 0),
	})
	if err != nil {
		t.Fatalf("create task C: %v", err)
	}
	if err := store.MarkCompensationTaskCompleted(createdC.ID); err != nil {
		t.Fatalf("mark task C completed: %v", err)
	}

	r := rt.New()
	r.SetCompensationTaskStore(store)

	shardTasks := r.QueryCompensationTasks(rt.CompensationTaskQuery{
		ShardID: "shard-a",
		Status:  rt.CompensationTaskStatusPending,
		Limit:   1,
	})
	if len(shardTasks) != 1 || shardTasks[0].ID != createdA.ID {
		t.Fatalf("expected shard query to return first pending shard-a task, got %+v", shardTasks)
	}

	kindTasks := r.QueryCompensationTasks(rt.CompensationTaskQuery{
		Kind:   "trade_close",
		Limit:  10,
		Offset: 0,
	})
	if len(kindTasks) != 1 || kindTasks[0].PlayerID != "query-b" {
		t.Fatalf("expected kind query to return trade_close task, got %+v", kindTasks)
	}

	completedTasks := r.QueryCompensationTasks(rt.CompensationTaskQuery{
		ShardID: "shard-a",
		Status:  rt.CompensationTaskStatusCompleted,
	})
	if len(completedTasks) != 1 || completedTasks[0].ID != createdC.ID {
		t.Fatalf("expected completed shard-a query to return task C, got %+v", completedTasks)
	}
}
